package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/auth"
	"github.com/streamforge/backend/internal/crypto"
	"github.com/streamforge/backend/internal/db"
	"github.com/streamforge/backend/internal/export"
	"github.com/streamforge/backend/internal/layout"
	"github.com/streamforge/backend/internal/xc"
)

func TestPhase6PreviewHealthGuideDashboardAndSecurity(t *testing.T) {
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

	key := bytes.Repeat([]byte{0xab}, 32)
	cipher, err := crypto.NewCipher(key)
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	authSvc := auth.NewService(pool, cipher, []byte("test-jwt-secret-32-bytes-minimum!!"))
	layoutSvc := layout.NewService(pool)
	exportSvc := export.NewService(pool, cipher)
	xcSrv := xc.NewServer(pool, "", cipher, exportSvc, "http://localhost:8080")
	defer xcSrv.Close()

	srv := NewServer(pool, cipher, authSvc, nil, nil, nil, nil, layoutSvc, exportSvc, nil, nil, nil, xcSrv, t.TempDir(), t.TempDir())
	srv.SetAllowPrivateProxy(true)
	router := srv.Router()

	// 1. Create isolated test user
	testUsername := "phase6_u_" + uuid.New().String()[:8]
	passHash, err := auth.HashPassword("initial_pass_123")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	xcEnc, err := cipher.EncryptString("initial_xc_pass")
	if err != nil {
		t.Fatalf("EncryptString: %v", err)
	}
	var userID uuid.UUID
	if err := pool.QueryRow(ctx, `
		INSERT INTO users (username, password_hash, role, is_active, xc_username, xc_password_enc, max_connections)
		VALUES ($1, $2, 'admin', TRUE, $1, $3, 3)
		RETURNING id
	`, testUsername, passHash, xcEnc).Scan(&userID); err != nil {
		t.Fatalf("insert test user: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID)
	}()

	token, _, err := authSvc.GenerateToken(auth.UserInfo{
		ID:         userID,
		Username:   testUsername,
		Role:       "admin",
		XCUsername: testUsername,
	})
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}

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

	// 2. Test /api/v1/auth/me, change-password, and rotate-xc-password
	meRes := doReq(http.MethodGet, "/api/v1/auth/me", nil, true)
	if meRes.Code != http.StatusOK {
		t.Fatalf("GET /auth/me status=%d body=%s", meRes.Code, meRes.Body.String())
	}
	var meBody map[string]any
	_ = json.Unmarshal(meRes.Body.Bytes(), &meBody)
	if meBody["xc_password"] != "initial_xc_pass" {
		t.Fatalf("expected xc_password=initial_xc_pass, got %v", meBody["xc_password"])
	}

	rotRes := doReq(http.MethodPost, "/api/v1/auth/rotate-xc-password", nil, true)
	if rotRes.Code != http.StatusOK {
		t.Fatalf("POST /auth/rotate-xc-password status=%d body=%s", rotRes.Code, rotRes.Body.String())
	}
	var rotBody map[string]string
	_ = json.Unmarshal(rotRes.Body.Bytes(), &rotBody)
	if len(rotBody["xc_password"]) != 24 || rotBody["xc_password"] == "initial_xc_pass" {
		t.Fatalf("expected fresh 24-char hex xc_password, got %q", rotBody["xc_password"])
	}

	badPwRes := doReq(http.MethodPost, "/api/v1/auth/change-password", map[string]string{
		"current_password": "wrong_password",
		"new_password":     "updated_pass_999",
	}, true)
	if badPwRes.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong current password, got %d", badPwRes.Code)
	}

	okPwRes := doReq(http.MethodPost, "/api/v1/auth/change-password", map[string]string{
		"current_password": "initial_pass_123",
		"new_password":     "updated_pass_999",
	}, true)
	if okPwRes.Code != http.StatusOK {
		t.Fatalf("expected 200 for change-password, got %d body=%s", okPwRes.Code, okPwRes.Body.String())
	}
	if _, _, _, err := authSvc.Authenticate(ctx, testUsername, "updated_pass_999"); err != nil {
		t.Fatalf("login with new password failed: %v", err)
	}

	// 3. Mock HLS upstream server (online 1080p stream + segment) and offline 500 server
	mockUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/live/master.m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=4500000,RESOLUTION=1920x1080\nvariant.m3u8\n"))
		case "/live/variant.m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:6.0,\nseg0.ts\n"))
		case "/live/seg0.ts":
			w.Header().Set("Content-Type", "video/mp2t")
			_, _ = w.Write([]byte("MOCK_TS_PAYLOAD"))
		case "/live/dead.m3u8":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockUpstream.Close()

	// Seed source, provider channels, EPG source/channel/programme, layout, group, layout channels
	srcURLEnc, _ := cipher.EncryptString(mockUpstream.URL + "/playlist.m3u")
	var srcID uuid.UUID
	if err := pool.QueryRow(ctx, `
		INSERT INTO sources (name, source_type, base_url_enc)
		VALUES ('Phase6 Mock Src', 'm3u_url', $1)
		RETURNING id
	`, srcURLEnc).Scan(&srcID); err != nil {
		t.Fatalf("insert source: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM sources WHERE id = $1`, srcID)
	}()

	onlineURLEnc, _ := cipher.EncryptString(mockUpstream.URL + "/live/master.m3u8")
	deadURLEnc, _ := cipher.EncryptString(mockUpstream.URL + "/live/dead.m3u8")

	var pcOnlineID, pcDeadID uuid.UUID
	if err := pool.QueryRow(ctx, `
		INSERT INTO provider_channels (source_id, external_id, raw_name, normalized_name, stream_url_enc, is_active)
		VALUES ($1, 'p6-online', 'ESPN 1080p', 'espn 1080p', $2, TRUE)
		RETURNING id
	`, srcID, onlineURLEnc).Scan(&pcOnlineID); err != nil {
		t.Fatalf("insert online channel: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO provider_channels (source_id, external_id, raw_name, normalized_name, stream_url_enc, is_active)
		VALUES ($1, 'p6-dead', 'Dead Channel', 'dead channel', $2, TRUE)
		RETURNING id
	`, srcID, deadURLEnc).Scan(&pcDeadID); err != nil {
		t.Fatalf("insert dead channel: %v", err)
	}

	// EPG source + channel + programme
	epgURLEnc, _ := cipher.EncryptString("http://example.invalid/guide.xml")
	var epgSrcID, epgChanID uuid.UUID
	if err := pool.QueryRow(ctx, `
		INSERT INTO epg_sources (name, epg_type, url_enc)
		VALUES ('Phase6 EPG', 'xmltv_url', $1)
		RETURNING id
	`, epgURLEnc).Scan(&epgSrcID); err != nil {
		t.Fatalf("insert epg source: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM epg_sources WHERE id = $1`, epgSrcID)
	}()

	if err := pool.QueryRow(ctx, `
		INSERT INTO epg_channels (epg_source_id, xmltv_id, display_name, normalized_name)
		VALUES ($1, $2, 'ESPN', 'espn')
		RETURNING id
	`, epgSrcID, "espn."+uuid.New().String()[:6]).Scan(&epgChanID); err != nil {
		t.Fatalf("insert epg channel: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Minute)
	if _, err := pool.Exec(ctx, `
		INSERT INTO epg_programmes (epg_channel_id, start_time, stop_time, title, sub_title, description, episode_num, is_live, is_new)
		VALUES ($1, $2, $3, 'SportsCenter', 'NBA Finals Preview', 'Live studio coverage', 'S12E04', TRUE, FALSE)
	`, epgChanID, now.Add(-15*time.Minute), now.Add(90*time.Minute)); err != nil {
		t.Fatalf("insert epg programme: %v", err)
	}

	// Create layout with two-line title enabled
	var layoutID, groupID, lcOnlineID, lcDeadID uuid.UUID
	if err := pool.QueryRow(ctx, `
		INSERT INTO layouts (name, epg_format_config)
		VALUES ('Phase6 Layout', '{"two_line_title":true,"title_template":"{{title}}","second_line_template":"{{episode_num}} - {{sub_title}}","prepend_live_tag":true,"prepend_new_tag":false}'::jsonb)
		RETURNING id
	`).Scan(&layoutID); err != nil {
		t.Fatalf("insert layout: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM layouts WHERE id = $1`, layoutID)
	}()

	if err := pool.QueryRow(ctx, `
		INSERT INTO layout_groups (layout_id, name, sort_order)
		VALUES ($1, 'Sports', 0)
		RETURNING id
	`, layoutID).Scan(&groupID); err != nil {
		t.Fatalf("insert layout group: %v", err)
	}

	if err := pool.QueryRow(ctx, `
		INSERT INTO layout_channels (layout_id, layout_group_id, provider_channel_id, custom_name, channel_number, sort_order, epg_channel_id, epg_time_offset_min)
		VALUES ($1, $2, $3, 'ESPN HD', 201, 0, $4, 30)
		RETURNING id
	`, layoutID, groupID, pcOnlineID, epgChanID).Scan(&lcOnlineID); err != nil {
		t.Fatalf("insert online layout channel: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO layout_channels (layout_id, layout_group_id, provider_channel_id, custom_name, channel_number, sort_order)
		VALUES ($1, $2, $3, 'Dead Feed', 202, 1)
		RETURNING id
	`, layoutID, groupID, pcDeadID).Scan(&lcDeadID); err != nil {
		t.Fatalf("insert dead layout channel: %v", err)
	}

	// 4. Test Preview Signed Proxy (master.m3u8 rewrite -> variant.m3u8 -> seg0.ts)
	prevRes := doReq(http.MethodGet, "/api/v1/layouts/"+layoutID.String()+"/channels/"+lcOnlineID.String()+"/preview", nil, true)
	if prevRes.Code != http.StatusOK {
		t.Fatalf("GET preview status=%d body=%s", prevRes.Code, prevRes.Body.String())
	}
	var prevBody struct {
		ChannelName string `json:"channel_name"`
		StreamURL   string `json:"stream_url"`
		IsHLS       bool   `json:"is_hls"`
	}
	_ = json.Unmarshal(prevRes.Body.Bytes(), &prevBody)
	if !prevBody.IsHLS || !strings.HasPrefix(prevBody.StreamURL, "/api/v1/stream/proxy?sig=") {
		t.Fatalf("unexpected preview response: %+v", prevBody)
	}

	// Fetch rewritten master playlist via public signed proxy (no JWT needed)
	masterRes := doReq(http.MethodGet, prevBody.StreamURL, nil, false)
	if masterRes.Code != http.StatusOK {
		t.Fatalf("GET signed proxy master status=%d body=%s", masterRes.Code, masterRes.Body.String())
	}
	masterText := masterRes.Body.String()
	if !strings.Contains(masterText, "/api/v1/stream/proxy?sig=") {
		t.Fatalf("expected master.m3u8 variant link to be rewritten through signed proxy, got:\n%s", masterText)
	}
	// Extract rewritten variant URL and fetch it -> then fetch seg0.ts
	var variantProxyURL string
	for _, line := range strings.Split(masterText, "\n") {
		if strings.HasPrefix(line, "/api/v1/stream/proxy?sig=") {
			variantProxyURL = strings.TrimSpace(line)
			break
		}
	}
	variantRes := doReq(http.MethodGet, variantProxyURL, nil, false)
	if variantRes.Code != http.StatusOK {
		t.Fatalf("GET signed proxy variant status=%d", variantRes.Code)
	}
	var segProxyURL string
	for _, line := range strings.Split(variantRes.Body.String(), "\n") {
		if strings.HasPrefix(line, "/api/v1/stream/proxy?sig=") {
			segProxyURL = strings.TrimSpace(line)
			break
		}
	}
	segRes := doReq(http.MethodGet, segProxyURL, nil, false)
	if segRes.Code != http.StatusOK || segRes.Body.String() != "MOCK_TS_PAYLOAD" {
		t.Fatalf("GET signed proxy segment status=%d body=%q", segRes.Code, segRes.Body.String())
	}

	// 5. Test Stream Health Check + Auto-Hide Offline
	hcRes := doReq(http.MethodPost, "/api/v1/layouts/"+layoutID.String()+"/health-check", map[string]any{
		"auto_hide_offline": true,
	}, true)
	if hcRes.Code != http.StatusOK {
		t.Fatalf("POST health-check status=%d body=%s", hcRes.Code, hcRes.Body.String())
	}
	var hcBody struct {
		Checked    int               `json:"checked"`
		Online     int               `json:"online"`
		Offline    int               `json:"offline"`
		AutoHidden int               `json:"auto_hidden"`
		Results    []HealthCheckItem `json:"results"`
	}
	_ = json.Unmarshal(hcRes.Body.Bytes(), &hcBody)
	if hcBody.Checked != 2 || hcBody.Online != 1 || hcBody.Offline != 1 || hcBody.AutoHidden != 1 {
		t.Fatalf("unexpected health-check summary: %+v", hcBody)
	}
	found1080p := false
	for _, r := range hcBody.Results {
		if r.LayoutChannelID == lcOnlineID && r.Resolution == "1080p" && r.Status == "online" {
			found1080p = true
		}
	}
	if !found1080p {
		t.Fatalf("expected online channel to detect 1080p resolution, got %+v", hcBody.Results)
	}

	// Verify dead channel is now hidden in DB
	var deadHidden bool
	_ = pool.QueryRow(ctx, `SELECT is_hidden FROM layout_channels WHERE id = $1`, lcDeadID).Scan(&deadHidden)
	if !deadHidden {
		t.Fatalf("expected auto_hide_offline=true to hide dead channel")
	}

	// 6. Test TV Guide Grid API (two-line formatting + 30m time-shift + hidden channel excluded)
	guideRes := doReq(http.MethodGet, "/api/v1/layouts/"+layoutID.String()+"/guide?hours=6", nil, true)
	if guideRes.Code != http.StatusOK {
		t.Fatalf("GET guide status=%d body=%s", guideRes.Code, guideRes.Body.String())
	}
	var guideBody struct {
		Channels []guideChannelDTO `json:"channels"`
	}
	_ = json.Unmarshal(guideRes.Body.Bytes(), &guideBody)
	if len(guideBody.Channels) != 1 {
		t.Fatalf("expected 1 visible channel in guide after auto-hide, got %d", len(guideBody.Channels))
	}
	ch := guideBody.Channels[0]
	if len(ch.Programmes) != 1 {
		t.Fatalf("expected 1 programme in guide window, got %d", len(ch.Programmes))
	}
	prog := ch.Programmes[0]
	if prog.DisplayTitle != "[LIVE] SportsCenter" {
		t.Fatalf("expected DisplayTitle='[LIVE] SportsCenter', got %q", prog.DisplayTitle)
	}
	if prog.SecondLine != "S12E04 - NBA Finals Preview" {
		t.Fatalf("expected SecondLine='S12E04 - NBA Finals Preview', got %q", prog.SecondLine)
	}
	expectedStart := now.Add(-15*time.Minute + 30*time.Minute)
	if !prog.StartTime.Equal(expectedStart) {
		t.Fatalf("expected +30m shifted start time %v, got %v", expectedStart, prog.StartTime)
	}

	// 7. Test Live Dashboard Metrics API
	dashRes := doReq(http.MethodGet, "/api/v1/dashboard", nil, true)
	if dashRes.Code != http.StatusOK {
		t.Fatalf("GET dashboard status=%d body=%s", dashRes.Code, dashRes.Body.String())
	}
	var dashBody map[string]any
	_ = json.Unmarshal(dashRes.Body.Bytes(), &dashBody)
	metrics, ok := dashBody["metrics"].(map[string]any)
	if !ok || metrics["layouts"] == nil || metrics["active_users"] == nil {
		t.Fatalf("unexpected dashboard payload: %s", dashRes.Body.String())
	}

	// 8. Test One-Click XC XMLTV Auto-Import on create + idempotent /sources/{id}/import-epg
	xcName := "AutoEPG_XC_" + uuid.New().String()[:6]
	createXCRes := doReq(http.MethodPost, "/api/v1/sources", map[string]any{
		"name":            xcName,
		"source_type":     "xc_api",
		"base_url":        "http://xc.mock.local:8080/player_api.php",
		"username":        "demo_user",
		"password":        "demo_pass",
		"auto_import_epg": true,
	}, true)
	if createXCRes.Code != http.StatusCreated {
		t.Fatalf("POST /sources (xc_api + auto_import_epg) status=%d body=%s", createXCRes.Code, createXCRes.Body.String())
	}
	var createXCBody struct {
		ID          uuid.UUID `json:"id"`
		EPGSourceID uuid.UUID `json:"epg_source_id"`
		EPGCreated  bool      `json:"epg_created"`
	}
	_ = json.Unmarshal(createXCRes.Body.Bytes(), &createXCBody)
	defer func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM sources WHERE id = $1`, createXCBody.ID)
		if createXCBody.EPGSourceID != uuid.Nil {
			_, _ = pool.Exec(context.Background(), `DELETE FROM epg_sources WHERE id = $1`, createXCBody.EPGSourceID)
		}
	}()
	if createXCBody.EPGSourceID == uuid.Nil || !createXCBody.EPGCreated {
		t.Fatalf("expected auto_import_epg to create epg_source_id, got %+v", createXCBody)
	}

	var storedEnc []byte
	if err := pool.QueryRow(ctx, `SELECT url_enc FROM epg_sources WHERE id = $1`, createXCBody.EPGSourceID).Scan(&storedEnc); err != nil {
		t.Fatalf("query auto-created epg source: %v", err)
	}
	decryptedURL, err := cipher.DecryptString(storedEnc)
	if err != nil {
		t.Fatalf("decrypt epg url: %v", err)
	}
	if decryptedURL != "http://xc.mock.local:8080/xmltv.php?password=demo_pass&username=demo_user" {
		t.Fatalf("unexpected auto-generated xmltv URL: %q", decryptedURL)
	}

	// Idempotent re-import on existing source should reuse same EPG source ID
	reimportRes := doReq(http.MethodPost, "/api/v1/sources/"+createXCBody.ID.String()+"/import-epg", nil, true)
	if reimportRes.Code != http.StatusOK {
		t.Fatalf("POST /sources/{id}/import-epg status=%d body=%s", reimportRes.Code, reimportRes.Body.String())
	}
	var reimportBody struct {
		EPGSourceID uuid.UUID `json:"epg_source_id"`
		Created     bool      `json:"created"`
	}
	_ = json.Unmarshal(reimportRes.Body.Bytes(), &reimportBody)
	if reimportBody.EPGSourceID != createXCBody.EPGSourceID || reimportBody.Created {
		t.Fatalf("expected idempotent reuse of epg_source_id=%s, got %+v", createXCBody.EPGSourceID, reimportBody)
	}
}
