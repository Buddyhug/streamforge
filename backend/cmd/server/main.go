package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/streamforge/backend/internal/aed"
	"github.com/streamforge/backend/internal/ai"
	"github.com/streamforge/backend/internal/api"
	"github.com/streamforge/backend/internal/auth"
	"github.com/streamforge/backend/internal/clientip"
	"github.com/streamforge/backend/internal/cloud"
	"github.com/streamforge/backend/internal/config"
	"github.com/streamforge/backend/internal/crypto"
	"github.com/streamforge/backend/internal/db"
	"github.com/streamforge/backend/internal/epg"
	"github.com/streamforge/backend/internal/export"
	"github.com/streamforge/backend/internal/ingest"
	"github.com/streamforge/backend/internal/layout"
	"github.com/streamforge/backend/internal/metadata"
	"github.com/streamforge/backend/internal/notify"
	"github.com/streamforge/backend/internal/subtitles"
	"github.com/streamforge/backend/internal/sundayroom"
	"github.com/streamforge/backend/internal/users"
	"github.com/streamforge/backend/internal/worker"
	"github.com/streamforge/backend/internal/xc"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))

	cfg, err := config.Load()
	if err != nil {
		slog.Error("invalid configuration", "error", err)
		os.Exit(1)
	}
	trustedProxyResolver, err := clientip.NewResolver(cfg.TrustedProxyCIDRs)
	if err != nil {
		slog.Error("invalid trusted proxy configuration", "error", err)
		os.Exit(1)
	}
	redisOptions, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		slog.Error("invalid Redis configuration", "error", err)
		os.Exit(1)
	}
	readinessRedis := redis.NewClient(redisOptions)
	defer readinessRedis.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		slog.Error("failed to connect to PostgreSQL", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool); err != nil {
		slog.Error("failed to apply database migrations", "error", err)
		os.Exit(1)
	}

	cipher, err := crypto.NewCipher(cfg.MasterEncryptionKey)
	if err != nil {
		slog.Error("failed to initialize encryption cipher", "error", err)
		os.Exit(1)
	}

	authSvc := auth.NewService(pool, cipher, cfg.JWTSecret)
	if err := authSvc.SeedAdmin(ctx, cfg.AdminUsername, cfg.AdminPassword); err != nil {
		slog.Error("failed to seed initial admin user", "error", err)
		os.Exit(1)
	}

	ingestSvc := ingest.NewService(pool, cipher)
	epgSvc := epg.NewService(pool, ingestSvc)
	sportsProvider := aed.NewTheSportsDBProvider(cfg.TheSportsDBAPIKey, cfg.RedisURL)
	defer sportsProvider.Close()
	aedSvc := aed.NewService(pool, cipher, sportsProvider)
	aiSvc := ai.NewService(pool, cfg.RedisURL, cipher, cfg)
	defer aiSvc.Close()
	aedSvc.SetAIParser(aiSvc)
	layoutSvc := layout.NewService(pool)
	exportSvc := export.NewService(pool, cipher)
	usersSvc := users.NewService(pool, cipher)
	cloudSvc := cloud.NewService(pool, cipher, exportSvc, cfg)
	notifySvc := notify.NewService(pool, cipher)
	metadataSvc := metadata.NewService(pool, cipher)
	subtitlesSvc := subtitles.NewService(pool, cipher, cfg.ExportsDir, aiSvc)
	subtitlesSvc.SetMediaIDResolver(metadataSvc)
	sundayroomSvc := sundayroom.NewService(pool, cipher)

	xcSrv := xc.NewServer(pool, cfg.RedisURL, cipher, exportSvc, cfg.PublicBaseURL)
	xcSrv.SetClientIPResolver(trustedProxyResolver)
	xcSrv.SetMetadataService(metadataSvc)
	// Apply saved runtime PUBLIC_BASE_URL override from TV Setup Helper if configured
	var savedPublicURL string
	if err := pool.QueryRow(ctx, `SELECT COALESCE(public_base_url, '') FROM studio_settings WHERE id = 1`).Scan(&savedPublicURL); err == nil && savedPublicURL != "" {
		xcSrv.SetPublicBaseURL(savedPublicURL)
	}
	defer xcSrv.Close()

	workerEng, err := worker.NewEngine(
		cfg.RedisURL, pool, cipher, ingestSvc, epgSvc, aedSvc, layoutSvc, cloudSvc,
		cfg.EPGSyncIntervalMins, cfg.AEDSyncIntervalMins,
	)
	if err != nil {
		slog.Error("failed to initialize background worker", "error", err)
		os.Exit(1)
	}
	workerEng.SetNotifier(notifySvc)
	if err := workerEng.Start(ctx); err != nil {
		slog.Error("failed to start background worker", "error", err)
		os.Exit(1)
	}
	defer workerEng.Shutdown()

	apiServer := api.NewServer(
		pool, cipher, authSvc, ingestSvc, epgSvc, aedSvc, aiSvc, layoutSvc, exportSvc,
		usersSvc, cloudSvc, workerEng, xcSrv, cfg.ExportsDir, cfg.LogosDir,
	)
	apiServer.SetNotifier(notifySvc)
	apiServer.SetSubtitlesService(subtitlesSvc)
	apiServer.SetMetadataService(metadataSvc)
	apiServer.SetSundayRoomService(sundayroomSvc)
	apiServer.SetRedisClient(readinessRedis)
	apiServer.SetClientIPResolver(trustedProxyResolver)

	httpSrv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           apiServer.Router(),
		ReadHeaderTimeout: 15 * time.Second,
	}

	go func() {
		slog.Info("StreamForge backend + XC server listening", "port", cfg.Port, "env", cfg.AppEnv)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("http server error", "error", err)
			os.Exit(1)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	slog.Info("shutting down StreamForge server")
	cancel()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutdownCancel()
	_ = httpSrv.Shutdown(shutdownCtx)
}
