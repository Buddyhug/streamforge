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
)

func TestPhase9EPGExperienceUpgrades(t *testing.T) {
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

	cipher, _ := crypto.NewCipher(bytes.Repeat([]byte{0x99}, 32))
	authSvc := auth.NewService(pool, cipher, []byte("test-jwt-secret-32-bytes-minimum!!"))
	layoutSvc := layout.NewService(pool)
	exportSvc := export.NewService(pool, cipher)

	mockTVMaze := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"name": "Championship Live",
			"genres": ["Sports"],
			"summary": "<p>Live championship broadcast with studio analysis.</p>",
			"image": {"medium": "https://static.tvmaze.com/uploads/images/medium_portrait/999.jpg"}
		}`))
	}))
	defer mockTVMaze.Close()

	srv := NewServer(pool, cipher, authSvc, nil, nil, nil, nil, layoutSvc, exportSvc, nil, nil, nil, nil, t.TempDir(), t.TempDir())
	srv.SetTVMazeBaseURL(mockTVMaze.URL)
	router := srv.Router()

	uname := "phase9_u_" + uuid.New().String()[:8]
	passHash, _ := auth.HashPassword("phase9_secret_123")
	xcEnc, _ := cipher.EncryptString("xc_pass_9")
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
	doReq := func(method, path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Authorization", "Bearer "+token)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		return rr
	}

	// 1. Test Regional EPG Presets list + 1-click install
	presetsRes := doReq(http.MethodGet, "/api/v1/epg/presets", nil)
	if presetsRes.Code != http.StatusOK {
		t.Fatalf("GET /epg/presets status=%d", presetsRes.Code)
	}
	var presetsBody struct {
		Presets []EPGPreset `json:"presets"`
	}
	_ = json.Unmarshal(presetsRes.Body.Bytes(), &presetsBody)
	if len(presetsBody.Presets) < 5 {
		t.Fatalf("expected >= 5 regional EPG presets, got %d", len(presetsBody.Presets))
	}

	instRes := doReq(http.MethodPost, "/api/v1/epg/presets/epgshare01-mx/install", nil)
	if instRes.Code != http.StatusCreated {
		t.Fatalf("POST /epg/presets/epgshare01-mx/install status=%d body=%s", instRes.Code, instRes.Body.String())
	}
	var instBody struct {
		EPGSourceID uuid.UUID `json:"epg_source_id"`
	}
	_ = json.Unmarshal(instRes.Body.Bytes(), &instBody)
	defer func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM epg_sources WHERE id = $1`, instBody.EPGSourceID)
	}()

	// 2. Seed primary EPG (has show [now, now+1h]), fallback EPG (has show [now+1h, now+2h]),
	//    and an unmapped channel whose name matches the primary EPG via pg_trgm!
	srcURLEnc, _ := cipher.EncryptString("http://p9.invalid/m3u")
	var srcID uuid.UUID
	_ = pool.QueryRow(ctx, `INSERT INTO sources (name, source_type, base_url_enc) VALUES ('Phase9 Src', 'm3u_url', $1) RETURNING id`, srcURLEnc).Scan(&srcID)
	defer func() { _, _ = pool.Exec(context.Background(), `DELETE FROM sources WHERE id = $1`, srcID) }()

	sEnc, _ := cipher.EncryptString("http://p9.invalid/live.m3u8")
	var pc1ID, pc2ID uuid.UUID
	_ = pool.QueryRow(ctx, `INSERT INTO provider_channels (source_id, external_id, raw_name, normalized_name, stream_url_enc, is_active) VALUES ($1, 'p9-1', 'Alpha Sports HD', 'alpha sports', $2, TRUE) RETURNING id`, srcID, sEnc).Scan(&pc1ID)
	_ = pool.QueryRow(ctx, `INSERT INTO provider_channels (source_id, external_id, raw_name, normalized_name, stream_url_enc, is_active) VALUES ($1, 'p9-2', 'Alpha Sports 2', 'alpha sports 2', $2, TRUE) RETURNING id`, srcID, sEnc).Scan(&pc2ID)

	epgURLEnc, _ := cipher.EncryptString("http://p9.invalid/epg.xml")
	var epgSrc1ID, epgSrc2ID, epgChPrimaryID, epgChFallbackID uuid.UUID
	_ = pool.QueryRow(ctx, `INSERT INTO epg_sources (name, epg_type, url_enc, priority) VALUES ('P9 Primary EPG', 'xmltv_url', $1, 10) RETURNING id`, epgURLEnc).Scan(&epgSrc1ID)
	_ = pool.QueryRow(ctx, `INSERT INTO epg_sources (name, epg_type, url_enc, priority) VALUES ('P9 Fallback EPG', 'xmltv_url', $1, 20) RETURNING id`, epgURLEnc).Scan(&epgSrc2ID)
	defer func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM epg_sources WHERE id = ANY($1)`, []uuid.UUID{epgSrc1ID, epgSrc2ID})
	}()

	_ = pool.QueryRow(ctx, `INSERT INTO epg_channels (epg_source_id, xmltv_id, display_name, normalized_name) VALUES ($1, $2, 'Alpha Sports', 'alpha sports') RETURNING id`, epgSrc1ID, "alphasports."+uuid.New().String()[:6]).Scan(&epgChPrimaryID)
	_ = pool.QueryRow(ctx, `INSERT INTO epg_channels (epg_source_id, xmltv_id, display_name, normalized_name) VALUES ($1, $2, 'Alpha Sports Backup', 'alpha sports') RETURNING id`, epgSrc2ID, "alphasports.fb."+uuid.New().String()[:6]).Scan(&epgChFallbackID)

	now := time.Now().UTC().Truncate(30 * time.Minute)
	// Primary has [now, now+1h] (missing description & icon so TVMaze enriches it!)
	_, _ = pool.Exec(ctx, `
		INSERT INTO epg_programmes (epg_channel_id, start_time, stop_time, title, is_live)
		VALUES ($1, $2, $3, 'Championship Live', TRUE)
	`, epgChPrimaryID, now, now.Add(1*time.Hour))
	// Fallback fills the missing [now+1h, now+2h] slot!
	_, _ = pool.Exec(ctx, `
		INSERT INTO epg_programmes (epg_channel_id, start_time, stop_time, title, description, category)
		VALUES ($1, $2, $3, 'Postgame Show (Fallback)', 'Covered by secondary EPG', 'Sports')
	`, epgChFallbackID, now.Add(1*time.Hour), now.Add(2*time.Hour))

	var layoutID, groupID, lc1ID, lc2ID uuid.UUID
	_ = pool.QueryRow(ctx, `INSERT INTO layouts (name) VALUES ('Phase9 EPG Layout') RETURNING id`).Scan(&layoutID)
	defer func() { _, _ = pool.Exec(context.Background(), `DELETE FROM layouts WHERE id = $1`, layoutID) }()
	_ = pool.QueryRow(ctx, `INSERT INTO layout_groups (layout_id, name, sort_order) VALUES ($1, 'Sports', 0) RETURNING id`, layoutID).Scan(&groupID)
	_ = pool.QueryRow(ctx, `INSERT INTO layout_channels (layout_id, layout_group_id, provider_channel_id, custom_name, sort_order, epg_channel_id) VALUES ($1, $2, $3, 'Alpha Sports HD', 0, $4) RETURNING id`, layoutID, groupID, pc1ID, epgChPrimaryID).Scan(&lc1ID)
	_ = pool.QueryRow(ctx, `INSERT INTO layout_channels (layout_id, layout_group_id, provider_channel_id, custom_name, sort_order) VALUES ($1, $2, $3, 'Alpha Sports 2', 1) RETURNING id`, layoutID, groupID, pc2ID).Scan(&lc2ID)

	// 3. Configure fallback EPG on lc1 AND enable layout gap filling
	patchLay := doReq(http.MethodPatch, "/api/v1/layouts/"+layoutID.String(), map[string]any{
		"fill_epg_gaps":    true,
		"gap_filler_title": "Stay Tuned",
	})
	if patchLay.Code != http.StatusOK {
		t.Fatalf("PATCH layout fill_epg_gaps status=%d body=%s", patchLay.Code, patchLay.Body.String())
	}
	patchCh := doReq(http.MethodPatch, "/api/v1/layouts/"+layoutID.String()+"/channels/"+lc1ID.String(), map[string]any{
		"fallback_epg_channel_id": epgChFallbackID,
	})
	if patchCh.Code != http.StatusOK {
		t.Fatalf("PATCH channel fallback_epg_channel_id status=%d body=%s", patchCh.Code, patchCh.Body.String())
	}

	// 4. Test TVMaze Poster & Metadata Enricher
	posterRes := doReq(http.MethodPost, "/api/v1/layouts/"+layoutID.String()+"/epg/enrich-posters", map[string]any{"limit": 10})
	if posterRes.Code != http.StatusOK {
		t.Fatalf("POST enrich-posters status=%d body=%s", posterRes.Code, posterRes.Body.String())
	}
	var posterBody struct {
		TitlesMatched     int `json:"titles_matched"`
		ProgrammesUpdated int `json:"programmes_updated"`
	}
	_ = json.Unmarshal(posterRes.Body.Bytes(), &posterBody)
	if posterBody.TitlesMatched < 1 || posterBody.ProgrammesUpdated < 1 {
		t.Fatalf("expected TVMaze poster match, got %+v", posterBody)
	}

	// 5. Verify Guide merges primary + fallback + gap filler AND includes TVMaze poster icon_url!
	guideRes := doReq(http.MethodGet, "/api/v1/layouts/"+layoutID.String()+"/guide?hours=6", nil)
	if guideRes.Code != http.StatusOK {
		t.Fatalf("GET guide status=%d body=%s", guideRes.Code, guideRes.Body.String())
	}
	guideText := guideRes.Body.String()
	if !strings.Contains(guideText, "Championship Live") || !strings.Contains(guideText, "Postgame Show (Fallback)") || !strings.Contains(guideText, "Stay Tuned") || !strings.Contains(guideText, "tvmaze.com") {
		t.Fatalf("expected primary + fallback + gap filler + TVMaze poster in guide, got:\n%s", guideText)
	}

	// Pagination and search must cover channels outside the first page.
	for _, tc := range []struct {
		query string
		wantID uuid.UUID
		more bool
	}{
		{"?limit=1&page=1", lc1ID, true},
		{"?limit=1&page=2", lc2ID, false},
		{"?limit=1&q=Sports%202", lc2ID, false},
		{"?limit=1&q=Championship", lc1ID, false},
	} {
		res := doReq(http.MethodGet, "/api/v1/layouts/"+layoutID.String()+"/guide"+tc.query, nil)
		var body struct {
			Channels []guideChannelDTO `json:"channels"`
			HasMore bool `json:"has_more"`
		}
		if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &body) != nil || len(body.Channels) != 1 || body.Channels[0].ID != tc.wantID || body.HasMore != tc.more {
			t.Fatalf("guide %s: status=%d body=%s", tc.query, res.Code, res.Body.String())
		}
	}

	// Also verify trimmed XMLTV export includes fallback & gap filler
	xmlRes := doReq(http.MethodGet, "/api/v1/layouts/"+layoutID.String()+"/export/xmltv", nil)
	if xmlRes.Code != http.StatusOK {
		t.Fatalf("GET export/xmltv status=%d", xmlRes.Code)
	}
	xmlText := xmlRes.Body.String()
	if !strings.Contains(xmlText, "Postgame Show (Fallback)") || !strings.Contains(xmlText, "Stay Tuned") {
		t.Fatalf("expected fallback and gap filler inside exported XMLTV")
	}

	// 6. Test EPG Health & Inline Suggestions Queue
	healthRes := doReq(http.MethodGet, "/api/v1/layouts/"+layoutID.String()+"/epg/health", nil)
	if healthRes.Code != http.StatusOK {
		t.Fatalf("GET epg/health status=%d body=%s", healthRes.Code, healthRes.Body.String())
	}
	var healthBody struct {
		Summary  map[string]int        `json:"summary"`
		Channels []epgHealthChannelDTO `json:"channels"`
	}
	_ = json.Unmarshal(healthRes.Body.Bytes(), &healthBody)
	if healthBody.Summary["unmapped"] != 1 || healthBody.Summary["expiring"] != 1 {
		t.Fatalf("expected 1 unmapped + 1 expiring (<24h), got summary=%+v", healthBody.Summary)
	}
	foundSuggestion := false
	for _, ch := range healthBody.Channels {
		if ch.LayoutChannelID == lc2ID && len(ch.Suggestions) > 0 {
			foundSuggestion = true
		}
	}
	if !foundSuggestion {
		t.Fatalf("expected inline pg_trgm suggestion for unmapped channel Alpha Sports 2")
	}

	// 7. Test Global "What's On" EPG Search
	searchRes := doReq(http.MethodGet, "/api/v1/layouts/"+layoutID.String()+"/guide/search?q=Championship&live_only=true", nil)
	if searchRes.Code != http.StatusOK {
		t.Fatalf("GET guide/search status=%d body=%s", searchRes.Code, searchRes.Body.String())
	}
	var searchBody struct {
		Total   int                 `json:"total"`
		Results []guideSearchHitDTO `json:"results"`
	}
	_ = json.Unmarshal(searchRes.Body.Bytes(), &searchBody)
	if searchBody.Total != 1 || searchBody.Results[0].Title != "Championship Live" {
		t.Fatalf("unexpected guide search results: %+v", searchBody)
	}

	// 8. Test Language Filtering (?lang=es & ?lang=en) across Presets, EPG, Sources & Guide
	langsRes := doReq(http.MethodGet, "/api/v1/languages", nil)
	if langsRes.Code != http.StatusOK || !strings.Contains(langsRes.Body.String(), `"Spanish`) {
		t.Fatalf("GET /languages failed: %d %s", langsRes.Code, langsRes.Body.String())
	}
	esPresetsRes := doReq(http.MethodGet, "/api/v1/epg/presets?lang=es", nil)
	var esPresets struct {
		Presets []EPGPreset `json:"presets"`
	}
	_ = json.Unmarshal(esPresetsRes.Body.Bytes(), &esPresets)
	if len(esPresets.Presets) < 2 {
		t.Fatalf("expected >= 2 Spanish EPG presets, got %d", len(esPresets.Presets))
	}
	for _, p := range esPresets.Presets {
		if p.Language != "es" {
			t.Fatalf("expected only language=es presets, got %+v", p)
		}
	}

	// Insert a Spanish channel & an English channel in source and verify ?lang=es vs ?lang=en
	_, _ = pool.Exec(ctx, `INSERT INTO provider_channels (source_id, external_id, raw_name, normalized_name, stream_url_enc, is_active) VALUES ($1, 'p9-es', 'ES | LaLiga TV FHD', 'laliga tv', $2, TRUE)`, srcID, sEnc)
	_, _ = pool.Exec(ctx, `INSERT INTO provider_channels (source_id, external_id, raw_name, normalized_name, stream_url_enc, is_active) VALUES ($1, 'p9-en', 'US | NBC News HD', 'nbc news', $2, TRUE)`, srcID, sEnc)

	esSrcRes := doReq(http.MethodGet, "/api/v1/sources/"+srcID.String()+"/channels?lang=es", nil)
	if esSrcRes.Code != http.StatusOK || !strings.Contains(esSrcRes.Body.String(), "LaLiga TV") || strings.Contains(esSrcRes.Body.String(), "NBC News") {
		t.Fatalf("expected ?lang=es to return LaLiga TV and exclude NBC News, got %d %s", esSrcRes.Code, esSrcRes.Body.String())
	}
	enSrcRes := doReq(http.MethodGet, "/api/v1/sources/"+srcID.String()+"/channels?lang=en", nil)
	if enSrcRes.Code != http.StatusOK || !strings.Contains(enSrcRes.Body.String(), "NBC News") || strings.Contains(enSrcRes.Body.String(), "LaLiga TV") {
		t.Fatalf("expected ?lang=en to return NBC News and exclude LaLiga TV, got %d %s", enSrcRes.Code, enSrcRes.Body.String())
	}
}
