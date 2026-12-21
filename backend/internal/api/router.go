package api

import (
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/streamforge/backend/internal/aed"
	"github.com/streamforge/backend/internal/ai"
	"github.com/streamforge/backend/internal/auth"
	"github.com/streamforge/backend/internal/clientip"
	"github.com/streamforge/backend/internal/cloud"
	"github.com/streamforge/backend/internal/crypto"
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

// Server wires all HTTP routes (Editor REST API + Self-Hosted Xtream Codes API) and services.
type Server struct {
	pool              *pgxpool.Pool
	cipher            *crypto.Cipher
	authSvc           *auth.Service
	ingestSvc         *ingest.Service
	epgSvc            *epg.Service
	aedSvc            *aed.Service
	aiSvc             *ai.Service
	layoutSvc         *layout.Service
	exportSvc         *export.Service
	usersSvc          *users.Service
	cloudSvc          *cloud.Service
	notifySvc         *notify.Service
	subtitlesSvc      *subtitles.Service
	metadataSvc       *metadata.Service
	sundayroomSvc     *sundayroom.Service
	workerEng         *worker.Engine
	xcSrv             *xc.Server
	redisClient       *redis.Client
	exportsDir        string
	logosDir          string
	tvmazeBaseURL     string
	allowPrivateProxy bool
	logoProxyClient   *http.Client
	streamProxyClient *http.Client
	loginLimiter      *slidingRateLimiter
	oauthNonces       *nonceStore
	clientIPResolver  *clientip.Resolver
}

// SetAllowPrivateProxy permits proxying to loopback/private hosts (used only in local automated tests).
func (s *Server) SetAllowPrivateProxy(allow bool) {
	s.allowPrivateProxy = allow
	s.logoProxyClient = newSSRFSafeHTTPClient(15*time.Second, allow)
	s.streamProxyClient = newSSRFSafeHTTPClient(0, allow)
}

// SetNotifier attaches the optional alert/webhook notification service.
func (s *Server) SetNotifier(n *notify.Service) {
	s.notifySvc = n
}

// SetSubtitlesService attaches the Subtitle Finder, HLS injector & AI translator service.
func (s *Server) SetSubtitlesService(sub *subtitles.Service) {
	s.subtitlesSvc = sub
}

// SetMetadataService attaches the Content Metadata Hub (TMDB, IMDb Dataset, OMDb, TVMaze, iTunes).
func (s *Server) SetMetadataService(m *metadata.Service) {
	s.metadataSvc = m
}

// SetSundayRoomService attaches the optional SundayRoom publishing service.
func (s *Server) SetSundayRoomService(sr *sundayroom.Service) {
	s.sundayroomSvc = sr
}

// SetRedisClient attaches the shared Redis health client used by /readyz.
func (s *Server) SetRedisClient(client *redis.Client) {
	s.redisClient = client
}

// SetTVMazeBaseURL overrides the TVMaze metadata API host (used in automated tests).
func (s *Server) SetTVMazeBaseURL(u string) {
	s.tvmazeBaseURL = u
}

// NewServer creates a configured HTTP API Server.
func NewServer(
	pool *pgxpool.Pool,
	cipher *crypto.Cipher,
	authSvc *auth.Service,
	ingestSvc *ingest.Service,
	epgSvc *epg.Service,
	aedSvc *aed.Service,
	aiSvc *ai.Service,
	layoutSvc *layout.Service,
	exportSvc *export.Service,
	usersSvc *users.Service,
	cloudSvc *cloud.Service,
	workerEng *worker.Engine,
	xcSrv *xc.Server,
	exportsDir string,
	logosDir string,
) *Server {
	return &Server{
		pool:              pool,
		cipher:            cipher,
		authSvc:           authSvc,
		ingestSvc:         ingestSvc,
		epgSvc:            epgSvc,
		aedSvc:            aedSvc,
		aiSvc:             aiSvc,
		layoutSvc:         layoutSvc,
		exportSvc:         exportSvc,
		usersSvc:          usersSvc,
		cloudSvc:          cloudSvc,
		workerEng:         workerEng,
		xcSrv:             xcSrv,
		exportsDir:        exportsDir,
		logosDir:          logosDir,
		logoProxyClient:   newSSRFSafeHTTPClient(15*time.Second, false),
		streamProxyClient: newSSRFSafeHTTPClient(0, false),
		loginLimiter:      newSlidingRateLimiter(15, 5*time.Minute),
		oauthNonces:       newNonceStore(),
		clientIPResolver:  clientip.NewDefaultResolver(),
	}
}

// SetClientIPResolver configures which reverse proxies may provide forwarding
// headers used for login rate limiting.
func (s *Server) SetClientIPResolver(resolver *clientip.Resolver) {
	if resolver != nil {
		s.clientIPResolver = resolver
	}
}

// Router returns the complete HTTP handler tree.
func (s *Server) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(securityHeaders)
	r.Use(requestLogger)
	r.Use(middleware.Recoverer)
	allowedOrigins := configuredCORSOrigins(os.Getenv("CORS_ALLOWED_ORIGINS"))
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   allowedOrigins,
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type"},
		ExposedHeaders:   []string{"Content-Disposition"},
		AllowCredentials: false,
		MaxAge:           300,
	}))

	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := s.pool.Ping(r.Context()); err != nil {
			writeError(w, http.StatusServiceUnavailable, "db_unavailable", "database connection unhealthy")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"status": "ok",
			"time":   time.Now().UTC(),
		})
	})
	r.Get("/readyz", s.handleReadiness)

	r.Route("/api/v1", func(r chi.Router) {
		// Public endpoints: auth login, OAuth2 callback, served/proxied logos, and signed stream preview proxy
		r.Post("/auth/login", s.handleLogin)
		r.Get("/cloud/oauth/{provider}/callback", s.handleCloudOAuthCallback)
		r.Get("/logos/uploads/{filename}", s.handleServeUploadedLogo)
		r.Get("/logos/proxy", s.handleProxyLogo)
		r.Get("/stream/proxy", s.handleSignedStreamProxy)
		r.Get("/subtitles/{id}/file.vtt", s.handleServeSubtitleVTT)
		r.Get("/subtitles/{id}/file.srt", s.handleServeSubtitleSRT)
		r.Get("/subtitles/{id}/hls.m3u8", s.handleServeSubtitleHLS)

		// Protected Editor REST API
		r.Group(func(r chi.Router) {
			r.Use(authMiddleware(s.authSvc))

			// Self-service & read-only viewer endpoints (available to both 'user' and 'admin' roles)
			r.Get("/auth/me", s.handleMe)
			r.Post("/auth/change-password", s.handleChangePassword)
			r.Post("/auth/rotate-xc-password", s.handleRotateXCPassword)
			r.Get("/dashboard", s.handleDashboard)
			r.Get("/tv-setup", s.handleGetTVSetup)
			r.Get("/watch/catalog", s.handleWatchCatalog)
			r.Get("/watch/sources/{sourceId}/categories", s.handleWatchCategories)
			r.Get("/watch/sources/{sourceId}/movies", s.handleWatchListMovies)
			r.Get("/watch/sources/{sourceId}/series", s.handleWatchListSeries)
			r.Get("/watch/sources/{sourceId}/series/{seriesId}", s.handleWatchSeriesInfo)
			r.Get("/watch/sources/{sourceId}/play/{mediaType}/{itemId}", s.handleWatchPlayVOD)
			r.Get("/watch/catalog-threads/{threadId}/items", s.handleWatchCatalogThreadItems)
			r.Get("/languages", s.handleListLanguages)
			r.Get("/regions", s.handleListRegions)
			r.Get("/layouts", s.handleListLayouts)
			r.Get("/layouts/{id}/groups", s.handleListLayoutGroups)
			r.Get("/layouts/{id}/channels", s.handleListLayoutChannels)
			r.Get("/layouts/{id}/guide", s.handleLayoutGuide)
			r.Get("/layouts/{id}/guide/search", s.handleSearchLayoutGuide)
			r.Get("/layouts/{id}/channels/{channelId}/preview", s.handlePreviewLayoutChannel)
			r.Get("/layouts/{id}/channels/{channelId}/catchup", s.handleCatchupLayoutChannel)
			r.Get("/layouts/{id}/export/m3u", s.handleExportLayoutM3U)
			r.Get("/layouts/{id}/export/xmltv.gz", s.handleExportLayoutXMLTV(true))
			r.Get("/layouts/{id}/export/xmltv", s.handleExportLayoutXMLTV(false))
			r.Get("/subtitles", s.handleListSubtitles)

			// Administrative & Studio Management Routes (Admin Role Required)
			r.Group(func(r chi.Router) {
				r.Use(requireAdmin)

				r.Put("/tv-setup/base-url", s.handleUpdatePublicBaseURL)
				r.Get("/sundayroom/destinations", s.handleListSundayRoomDestinations)
				r.Post("/sundayroom/destinations", s.handleCreateSundayRoomDestination)
				r.Get("/sundayroom/destinations/{id}/history", s.handleListSundayRoomHistory)
				r.Delete("/sundayroom/destinations/{id}", s.handleDeleteSundayRoomDestination)
				r.Post("/sundayroom/destinations/{id}/publish", s.handlePublishSundayRoomDestination)
				r.Post("/sundayroom/destinations/{id}/publish-guide", s.handlePublishSundayRoomGuide)
				r.Post("/sundayroom/destinations/{id}/publish-layout", s.handlePublishSundayRoomLayout)

				// Logos, Built-in Logo Pack Library & Custom Logo Pack Importer
				r.Post("/logos/upload", s.handleUploadLogo)
				r.Get("/logos/library", s.handleLogoLibrary)
				r.Get("/logos/packs", s.handleListLogoPacks)
				r.Post("/logos/packs/import", s.handleImportLogoPack)
				r.Delete("/logos/packs/{id}", s.handleDeleteLogoPack)

				// IPTV Sources (M3U URL, M3U File, Xtream Codes API)
				r.Get("/sources", s.handleListSources)
				r.Post("/sources", s.handleCreateSource)
				r.Post("/sources/upload", s.handleUploadM3USource)
				r.Delete("/sources/{id}", s.handleDeleteSource)
				r.Post("/sources/{id}/sync", s.handleSyncSource)
				r.Post("/sources/{id}/import-epg", s.handleImportSourceXCEPG)
				r.Get("/sources/{id}/categories", s.handleListSourceCategories)
				r.Get("/sources/{id}/xc-vod-categories", s.handleListXCVODSeriesCategories)
				r.Get("/sources/{id}/vod", s.handleListSourceVOD)
				r.Get("/sources/{id}/vod/{vodId}/preview", s.handlePreviewSourceVOD)
				r.Get("/sources/{id}/channels", s.handleListSourceChannels)

				// EPG Sources (XMLTV URL / File / Curated API)
				r.Get("/epg/sources", s.handleListEPGSources)
				r.Post("/epg/sources", s.handleCreateEPGSource)
				r.Post("/epg/sources/upload", s.handleUploadEPGSource)
				r.Delete("/epg/sources/{id}", s.handleDeleteEPGSource)
				r.Post("/epg/sources/{id}/sync", s.handleSyncEPGSource)
				r.Get("/epg/channels", s.handleSearchEPGChannels)
				r.Get("/epg/countries", s.handleListEPGCountries)
				r.Get("/epg/presets", s.handleListEPGPresets)
				r.Post("/epg/presets/{presetId}/install", s.handleInstallEPGPreset)

				// Advanced EPG Dummies (AED)
				r.Get("/aed/profiles", s.handleListAEDProfiles)
				r.Post("/aed/profiles", s.handleCreateAEDProfile)
				r.Delete("/aed/profiles/{id}", s.handleDeleteAEDProfile)
				r.Post("/aed/test", s.handleTestAED)

				// AI EPG Settings, Smart Auto-Mapper & Guide Enricher/Translator
				r.Get("/ai/settings", s.handleGetAISettings)
				r.Put("/ai/settings", s.handleUpdateAISettings)
				r.Post("/ai/test", s.handleTestAIConnection)
				r.Post("/layouts/{id}/epg/ai-map", s.handleAISmartMapEPG)
				r.Post("/layouts/{id}/epg/ai-map/apply", s.handleApplyAIMapEPG)
				r.Post("/layouts/{id}/epg/ai-enrich", s.handleAIEnrichEPG)
				r.Post("/layouts/{id}/epg/ai-enrich/apply", s.handleApplyAIEnrichEPG)

				// Layout, Group & Channel Mutations
				r.Post("/layouts", s.handleCreateLayout)
				r.Post("/layouts/restore", s.handleRestoreLayoutBackup)
				r.Patch("/layouts/{id}", s.handleUpdateLayout)
				r.Delete("/layouts/{id}", s.handleDeleteLayout)
				r.Post("/layouts/{id}/clone", s.handleCloneLayout)
				r.Get("/layouts/{id}/backup", s.handleExportLayoutBackup)
				r.Post("/layouts/{id}/auto-sync", s.handleRunLayoutAutoSync)
				r.Post("/layouts/{id}/epg/auto-map", s.handleAutoMapLayoutEPG)
				r.Get("/layouts/{id}/epg/health", s.handleLayoutEPGHealth)
				r.Post("/layouts/{id}/epg/enrich-posters", s.handleEnrichLayoutPosters)
				r.Post("/layouts/{id}/aed/run", s.handleRunLayoutAEDs)
				r.Post("/layouts/{id}/logos/auto-match", s.handleAutoMatchLayoutLogos)
				r.Post("/layouts/{id}/failover/auto-link", s.handleAutoLinkFailover)
				r.Post("/layouts/{id}/quality/deduplicate", s.handleQualityDeduplicate)
				r.Post("/layouts/{id}/health-check", s.handleLayoutHealthCheck)

				r.Post("/layouts/{id}/groups", s.handleCreateLayoutGroup)
				r.Post("/layouts/{id}/groups/regional", s.handleCreateRegionalGroup)
				r.Patch("/layouts/{id}/groups/reorder", s.handleReorderLayoutGroups)
				r.Post("/layouts/{id}/groups/merge", s.handleMergeLayoutGroups)
				r.Patch("/layouts/{id}/groups/{groupId}", s.handleUpdateLayoutGroup)
				r.Delete("/layouts/{id}/groups/{groupId}", s.handleDeleteLayoutGroup)
				r.Delete("/layouts/{id}/groups/{groupId}/exclusions", s.handleClearGroupExclusions)

				r.Post("/layouts/{id}/channels/bulk-add", s.handleBulkAddLayoutChannels)
				r.Post("/layouts/{id}/channels/duplicate", s.handleDuplicateLayoutChannels)
				r.Patch("/layouts/{id}/channels/bulk-edit", s.handleBulkEditLayoutChannels)
				r.Patch("/layouts/{id}/channels/reorder", s.handleReorderLayoutChannels)
				r.Patch("/layouts/{id}/channels/{channelId}", s.handleUpdateLayoutChannel)
				r.Delete("/layouts/{id}/channels/{channelId}", s.handleDeleteLayoutChannel)

				// Cloud Sync (Dropbox & Google Drive) & Job Audit History
				r.Get("/cloud/oauth/{provider}/start", s.handleCloudOAuthStart)
				r.Get("/cloud/targets", s.handleListCloudTargets)
				r.Post("/cloud/targets", s.handleCreateCloudTarget)
				r.Delete("/cloud/targets/{id}", s.handleDeleteCloudTarget)
				r.Post("/cloud/targets/{id}/run", s.handleRunCloudTarget)
				r.Get("/jobs", s.handleListJobs)

				// Discord / Telegram / Webhook Alerts
				r.Get("/alerts/webhooks", s.handleListAlertWebhooks)
				r.Post("/alerts/webhooks", s.handleCreateAlertWebhook)
				r.Patch("/alerts/webhooks/{id}", s.handleUpdateAlertWebhook)
				r.Delete("/alerts/webhooks/{id}", s.handleDeleteAlertWebhook)
				r.Post("/alerts/webhooks/{id}/test", s.handleTestAlertWebhook)

				// Full Studio Backups & Restore
				r.Get("/backups", s.handleListBackups)
				r.Post("/backups", s.handleCreateBackup)
				r.Get("/backups/{filename}/download", s.handleDownloadBackup)
				r.Post("/backups/restore", s.handleRestoreStudioBackup)
				r.Delete("/backups/{filename}", s.handleDeleteBackup)

				// Subtitles & VOD Studio Management
				r.Get("/subtitles/settings", s.handleGetSubtitleSettings)
				r.Put("/subtitles/settings", s.handleUpdateSubtitleSettings)
				r.Post("/subtitles/search", s.handleSearchSubtitles)
				r.Post("/subtitles/attach", s.handleAttachSubtitle)
				r.Post("/subtitles/upload", s.handleUploadSubtitle)
				r.Post("/subtitles/{id}/translate", s.handleTranslateSubtitle)
				r.Delete("/subtitles/{id}", s.handleDeleteSubtitle)

				// Content & IMDb Metadata Hub
				r.Get("/metadata/settings", s.handleGetMetadataSettings)
				r.Put("/metadata/settings", s.handleUpdateMetadataSettings)
				r.Post("/metadata/imdb/sync", s.handleSyncIMDbDataset)
				r.Post("/metadata/lookup", s.handleLookupMetadata)
				r.Get("/metadata/library", s.handleListMetadataLibrary)
				r.Delete("/metadata/library/{id}", s.handleDeleteMetadataItem)
				r.Post("/metadata/enrich-vod/{sourceId}", s.handleEnrichSourceVODMetadata)
				r.Get("/metadata/catalog/settings", s.handleGetCatalogSettings)
				r.Put("/metadata/catalog/settings", s.handleUpdateCatalogSettings)
				r.Get("/metadata/catalog/threads", s.handleListCatalogThreads)
				r.Post("/metadata/catalog/threads", s.handleCreateCatalogThread)
				r.Delete("/metadata/catalog/threads/{id}", s.handleDeleteCatalogThread)
				r.Post("/metadata/catalog/threads/{id}/sync", s.handleSyncCatalogThread)
				r.Get("/metadata/catalog/threads/{id}/items", s.handleListCatalogThreadItems)
				r.Post("/metadata/catalog/threads/{id}/match", s.handleMatchCatalogThread)
				r.Get("/metadata/catalog/threads/{id}/matches", s.handleListCatalogMatches)
				r.Patch("/metadata/catalog/matches/{matchId}", s.handleSetCatalogMatchApproval)

				// Multi-User Management
				r.Get("/users", s.handleListUsers)
				r.Post("/users", s.handleCreateUser)
				r.Patch("/users/{id}", s.handleUpdateUser)
				r.Delete("/users/{id}", s.handleDeleteUser)
				r.Put("/users/{id}/layouts", s.handleAssignUserLayout)
				r.Delete("/users/{id}/layouts/{layoutId}", s.handleUnassignUserLayout)
				r.Put("/users/{id}/credentials", s.handleUpsertUserCredential)
				r.Delete("/users/{id}/credentials/{sourceId}", s.handleDeleteUserCredential)
			})
		})
	})

	// Mount Self-Hosted Xtream Codes (XC) API Server at root (player_api.php, get.php, xmltv.php, /live/..., /movie/..., /series/...)
	if s.xcSrv != nil {
		s.xcSrv.Mount(r)
	}

	return r
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	clientIP := clientIPFromRequest(r, s.clientIPResolver)
	if s.loginLimiter != nil && !s.loginLimiter.Allow(clientIP) {
		w.Header().Set("Retry-After", "300")
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many failed login attempts; please wait 5 minutes")
		return
	}

	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "username and password are required")
		return
	}

	user, token, expiresAt, err := s.authSvc.Authenticate(r.Context(), req.Username, req.Password)
	if err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			if s.loginLimiter != nil {
				s.loginLimiter.Record(clientIP)
			}
			writeError(w, http.StatusUnauthorized, "invalid_credentials", "invalid username or password")
			return
		}
		writeError(w, http.StatusInternalServerError, "auth_error", "authentication failed")
		return
	}
	if s.loginLimiter != nil {
		s.loginLimiter.Reset(clientIP)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"token":      token,
		"expires_at": expiresAt,
		"user":       user,
	})
}
