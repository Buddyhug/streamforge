package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/auth"
	"github.com/streamforge/backend/internal/crypto"
	"github.com/streamforge/backend/internal/db"
	"github.com/streamforge/backend/internal/export"
	"github.com/streamforge/backend/internal/layout"
	"github.com/streamforge/backend/internal/notify"
)

func TestPhase7AlertsLogoLibraryAndCatchup(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}

	ctx := context.Background()
	pool, err := db.Connect(ctx, dbURL)
	if err != nil {
		t.Fatalf("db.Connect: %v", err)
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("db.Migrate: %v", err)
	}

	cipher, err := crypto.NewCipher(bytes.Repeat([]byte{0xcd}, 32))
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	authSvc := auth.NewService(pool, cipher, []byte("test-jwt-secret-32-bytes-minimum!!"))
	layoutSvc := layout.NewService(pool)
	exportSvc := export.NewService(pool, cipher)
	notifySvc := notify.NewService(pool, cipher)

	srv := NewServer(pool, cipher, authSvc, nil, nil, nil, nil, layoutSvc, exportSvc, nil, nil, nil, nil, t.TempDir(), t.TempDir())
	srv.SetAllowPrivateProxy(true)
	srv.SetNotifier(notifySvc)
	router := srv.Router()

	// Isolated temp admin user
	uname := "phase7_u_" + uuid.New().String()[:8]
	passHash, _ := auth.HashPassword("phase7_secret_123")
	xcEnc, _ := cipher.EncryptString("xc_pass_7")
	var userID uuid.UUID
	if err := pool.QueryRow(ctx, `
		INSERT INTO users (username, password_hash, role, is_active, xc_username, xc_password_enc, max_connections)
		VALUES ($1, $2, 'admin', TRUE, $1, $3, 2)
		RETURNING id
	`, uname, passHash, xcEnc).Scan(&userID); err != nil {
		t.Fatalf("insert test user: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID)
	}()

	token, _, _ := authSvc.GenerateToken(auth.UserInfo{ID: userID, Username: uname, Role: "admin", XCUsername: uname})

	doReq := func(method, path string, body any, withAuth bool) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if withAuth {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		return rr
	}

	// 1. Test Discord & Telegram Webhook Alerts
	var mu sync.Mutex
	var discordReceived map[string]any
	var telegramReceived map[string]any

	mockWebhookSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if strings.HasPrefix(r.URL.Path, "/discord") {
			discordReceived = payload
		} else if strings.Contains(r.URL.Path, "/sendMessage") {
			telegramReceived = payload
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer mockWebhookSrv.Close()
	notifySvc.SetTelegramBaseURL(mockWebhookSrv.URL)
	notifySvc.SetHTTPClientForTests(mockWebhookSrv.Client())

	// Create Discord webhook
	discRes := doReq(http.MethodPost, "/api/v1/alerts/webhooks", map[string]any{
		"name":        "Ops Discord",
		"provider":    "discord",
		"webhook_url": mockWebhookSrv.URL + "/discord/hook",
		"events":      []string{notify.EventHealthOffline, notify.EventSyncFailed},
	}, true)
	if discRes.Code != http.StatusCreated {
		t.Fatalf("create discord webhook status=%d body=%s", discRes.Code, discRes.Body.String())
	}
	var discDTO notify.WebhookDTO
	_ = json.Unmarshal(discRes.Body.Bytes(), &discDTO)
	defer func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM notification_webhooks WHERE id = $1`, discDTO.ID)
	}()

	// Create Telegram webhook
	tgRes := doReq(http.MethodPost, "/api/v1/alerts/webhooks", map[string]any{
		"name":             "Ops Telegram",
		"provider":         "telegram",
		"webhook_url":      "123456:FAKE_BOT_TOKEN",
		"telegram_chat_id": "-100999888",
		"events":           []string{notify.EventCloudPushed},
	}, true)
	if tgRes.Code != http.StatusCreated {
		t.Fatalf("create telegram webhook status=%d body=%s", tgRes.Code, tgRes.Body.String())
	}
	var tgDTO notify.WebhookDTO
	_ = json.Unmarshal(tgRes.Body.Bytes(), &tgDTO)
	defer func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM notification_webhooks WHERE id = $1`, tgDTO.ID)
	}()

	// Send Test to Discord + Telegram
	if rr := doReq(http.MethodPost, "/api/v1/alerts/webhooks/"+discDTO.ID.String()+"/test", nil, true); rr.Code != http.StatusOK {
		t.Fatalf("test discord webhook failed: %d %s", rr.Code, rr.Body.String())
	}
	if rr := doReq(http.MethodPost, "/api/v1/alerts/webhooks/"+tgDTO.ID.String()+"/test", nil, true); rr.Code != http.StatusOK {
		t.Fatalf("test telegram webhook failed: %d %s", rr.Code, rr.Body.String())
	}

	mu.Lock()
	if discordReceived == nil || discordReceived["embeds"] == nil {
		t.Fatalf("expected Discord embed payload, got %v", discordReceived)
	}
	if telegramReceived == nil || telegramReceived["chat_id"] != "-100999888" {
		t.Fatalf("expected Telegram message payload for chat -100999888, got %v", telegramReceived)
	}
	mu.Unlock()

	// 2. Test Built-in Logo Library & Auto-Match Layout Logos
	libRes := doReq(http.MethodGet, "/api/v1/logos/library?q=espn&category=Sports", nil, true)
	if libRes.Code != http.StatusOK {
		t.Fatalf("GET /logos/library status=%d body=%s", libRes.Code, libRes.Body.String())
	}
	var libBody struct {
		Logos      []LogoCatalogEntry `json:"logos"`
		Categories []string           `json:"categories"`
	}
	_ = json.Unmarshal(libRes.Body.Bytes(), &libBody)
	if len(libBody.Logos) == 0 || libBody.Logos[0].Name != "ESPN" {
		t.Fatalf("expected ESPN in logo library search, got %+v", libBody.Logos)
	}

	// Mock catch-up archive server
	var seenCatchupPath string
	mockArchiveSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenCatchupPath = r.URL.RequestURI()
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:10.0,\narchive0.ts\n"))
	}))
	defer mockArchiveSrv.Close()

	// Seed an XC source + channel with catchup-days=3 + layout
	srcBaseEnc, _ := cipher.EncryptString(mockArchiveSrv.URL)
	srcUserEnc, _ := cipher.EncryptString("xc_u")
	srcPassEnc, _ := cipher.EncryptString("xc_p")
	var srcID uuid.UUID
	if err := pool.QueryRow(ctx, `
		INSERT INTO sources (name, source_type, base_url_enc, username_enc, password_enc)
		VALUES ('Phase7 XC', 'xc_api', $1, $2, $3)
		RETURNING id
	`, srcBaseEnc, srcUserEnc, srcPassEnc).Scan(&srcID); err != nil {
		t.Fatalf("insert source: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM sources WHERE id = $1`, srcID)
	}()

	liveURLEnc, _ := cipher.EncryptString(mockArchiveSrv.URL + "/live/xc_u/xc_p/4242.m3u8")
	var pcID uuid.UUID
	if err := pool.QueryRow(ctx, `
		INSERT INTO provider_channels (source_id, external_id, raw_name, normalized_name, stream_url_enc, catchup_attrs, is_active)
		VALUES ($1, '4242', 'US | ESPN FHD 60FPS', 'espn', $2, '{"catchup":"default","catchup-days":"3"}'::jsonb, TRUE)
		RETURNING id
	`, srcID, liveURLEnc).Scan(&pcID); err != nil {
		t.Fatalf("insert provider channel: %v", err)
	}

	var layoutID, groupID, lcID uuid.UUID
	_ = pool.QueryRow(ctx, `INSERT INTO layouts (name) VALUES ('Phase7 Layout') RETURNING id`).Scan(&layoutID)
	defer func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM layouts WHERE id = $1`, layoutID)
	}()
	_ = pool.QueryRow(ctx, `INSERT INTO layout_groups (layout_id, name, sort_order) VALUES ($1, 'Sports', 0) RETURNING id`, layoutID).Scan(&groupID)
	_ = pool.QueryRow(ctx, `
		INSERT INTO layout_channels (layout_id, layout_group_id, provider_channel_id, custom_name, sort_order)
		VALUES ($1, $2, $3, 'US | ESPN FHD 60FPS', 0)
		RETURNING id
	`, layoutID, groupID, pcID).Scan(&lcID)

	// Run Auto-Match Logos
	autoLogoRes := doReq(http.MethodPost, "/api/v1/layouts/"+layoutID.String()+"/logos/auto-match", map[string]any{
		"overwrite_existing": false,
	}, true)
	if autoLogoRes.Code != http.StatusOK {
		t.Fatalf("POST logos/auto-match status=%d body=%s", autoLogoRes.Code, autoLogoRes.Body.String())
	}
	var autoLogoBody struct {
		Matched int `json:"matched"`
	}
	_ = json.Unmarshal(autoLogoRes.Body.Bytes(), &autoLogoBody)
	if autoLogoBody.Matched != 1 {
		t.Fatalf("expected 1 logo matched, got %+v", autoLogoBody)
	}
	var savedLogo string
	_ = pool.QueryRow(ctx, `SELECT COALESCE(custom_logo_url, '') FROM layout_channels WHERE id = $1`, lcID).Scan(&savedLogo)
	if !strings.Contains(savedLogo, "espn-us.png") {
		t.Fatalf("expected ESPN logo URL, got %q", savedLogo)
	}

	// 3. Test Catch-Up TV Timeline Offset & Signed Archive Playback Proxy
	guideRes := doReq(http.MethodGet, "/api/v1/layouts/"+layoutID.String()+"/guide?hours=6&offset_hours=-6", nil, true)
	if guideRes.Code != http.StatusOK {
		t.Fatalf("GET guide offset=-6 status=%d body=%s", guideRes.Code, guideRes.Body.String())
	}
	var guideBody struct {
		OffsetHours int               `json:"offset_hours"`
		Channels    []guideChannelDTO `json:"channels"`
	}
	_ = json.Unmarshal(guideRes.Body.Bytes(), &guideBody)
	if guideBody.OffsetHours != -6 || len(guideBody.Channels) != 1 || !guideBody.Channels[0].CatchupEnabled || guideBody.Channels[0].CatchupDays != 3 {
		t.Fatalf("unexpected catch-up guide metadata: %+v", guideBody)
	}

	startUTC := time.Date(2026, 12, 14, 18, 30, 0, 0, time.UTC)
	cuRes := doReq(http.MethodGet, "/api/v1/layouts/"+layoutID.String()+"/channels/"+lcID.String()+"/catchup?start="+startUTC.Format(time.RFC3339)+"&duration_min=90", nil, true)
	if cuRes.Code != http.StatusOK {
		t.Fatalf("GET catchup status=%d body=%s", cuRes.Code, cuRes.Body.String())
	}
	var cuBody struct {
		StreamURL string `json:"stream_url"`
		IsCatchup bool   `json:"is_catchup"`
		IsHLS     bool   `json:"is_hls"`
	}
	_ = json.Unmarshal(cuRes.Body.Bytes(), &cuBody)
	if !cuBody.IsCatchup || !cuBody.IsHLS || !strings.HasPrefix(cuBody.StreamURL, "/api/v1/stream/proxy?sig=") {
		t.Fatalf("unexpected catchup response: %+v", cuBody)
	}

	// Fetch signed catch-up stream through public proxy and confirm XC /timeshift/ URL was requested
	proxyRes := doReq(http.MethodGet, cuBody.StreamURL, nil, false)
	if proxyRes.Code != http.StatusOK {
		t.Fatalf("GET signed catchup proxy status=%d body=%s", proxyRes.Code, proxyRes.Body.String())
	}
	expectedPath := "/timeshift/xc_u/xc_p/90/2026-12-14:18-30/4242.m3u8"
	if seenCatchupPath != expectedPath {
		t.Fatalf("expected upstream XC timeshift path %q, got %q", expectedPath, seenCatchupPath)
	}
}
