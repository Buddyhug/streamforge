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

	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/auth"
	"github.com/streamforge/backend/internal/crypto"
	"github.com/streamforge/backend/internal/db"
	"github.com/streamforge/backend/internal/export"
	"github.com/streamforge/backend/internal/layout"
	"github.com/streamforge/backend/internal/subtitles"
)

type mockSubtitleTranslator struct{}

func (m mockSubtitleTranslator) TranslateTexts(ctx context.Context, lines []string, targetLanguage string) ([]string, error) {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = "[" + targetLanguage + "] " + l
	}
	return out, nil
}

func TestPhase10SubtitlesFinderHLSInjectionAndAITranslate(t *testing.T) {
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

	cipher, _ := crypto.NewCipher(bytes.Repeat([]byte{0x77}, 32))
	authSvc := auth.NewService(pool, cipher, []byte("test-jwt-secret-32-bytes-minimum!!"))
	layoutSvc := layout.NewService(pool)
	exportSvc := export.NewService(pool, cipher)
	exportsDir := t.TempDir()
	subSvc := subtitles.NewService(pool, cipher, exportsDir, mockSubtitleTranslator{})

	// Mock OpenSubtitles REST API v1 + mock HLS VOD server
	var mockOSSrv *httptest.Server
	mockOSSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/subtitles":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"data": [{
					"attributes": {
						"language": "en",
						"download_count": 4200,
						"ratings": 9.4,
						"release": "Inception.2010.1080p.BluRay",
						"files": [{"file_id": 888123, "file_name": "inception.srt"}]
					}
				}]
			}`))
		case r.URL.Path == "/download":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"link": "` + mockOSSrv.URL + `/dl/inception.srt"}`))
		case r.URL.Path == "/dl/inception.srt":
			_, _ = w.Write([]byte("1\n00:00:02,000 --> 00:00:05,000\nYou mustn't be afraid to dream a little bigger, darling.\n"))
		case r.URL.Path == "/player_api.php":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"stream_id": 555, "name": "EN - Inception (2010) [4K]", "category_id": "10", "container_extension": "m3u8"}]`))
		case r.URL.Path == "/movie/u1/p1/555.m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=6000000,RESOLUTION=1920x1080\nvideo.m3u8\n"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockOSSrv.Close()
	subSvc.SetProviderBaseURLs(mockOSSrv.URL, mockOSSrv.URL)
	subSvc.SetHTTPClientForTests(mockOSSrv.Client())

	srv := NewServer(pool, cipher, authSvc, nil, nil, nil, nil, layoutSvc, exportSvc, nil, nil, nil, nil, exportsDir, t.TempDir())
	srv.SetAllowPrivateProxy(true)
	srv.SetSubtitlesService(subSvc)
	router := srv.Router()

	uname := "phase10_u_" + uuid.New().String()[:8]
	passHash, _ := auth.HashPassword("phase10_secret_123")
	xcEnc, _ := cipher.EncryptString("xc_pass_10")
	var userID uuid.UUID
	_ = pool.QueryRow(ctx, `
		INSERT INTO users (username, password_hash, role, is_active, xc_username, xc_password_enc, max_connections)
		VALUES ($1, $2, 'admin', TRUE, $1, $3, 2)
		RETURNING id
	`, uname, passHash, xcEnc).Scan(&userID)
	defer func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID) }()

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

	// 1. Configure OpenSubtitles key (save & clean up afterward)
	defer func() {
		_, _ = pool.Exec(context.Background(), `UPDATE subtitle_settings SET api_key_enc = NULL WHERE id = 1`)
	}()
	setRes := doReq(http.MethodPut, "/api/v1/subtitles/settings", map[string]any{
		"provider":          "opensubtitles",
		"api_key":           "test_os_key_123",
		"default_languages": []string{"en", "es"},
		"auto_inject_hls":   true,
	}, true)
	if setRes.Code != http.StatusOK {
		t.Fatalf("PUT /subtitles/settings status=%d body=%s", setRes.Code, setRes.Body.String())
	}

	// 2. Search OpenSubtitles for Inception
	searchRes := doReq(http.MethodPost, "/api/v1/subtitles/search", map[string]any{
		"query":     "EN - Inception (2010) [4K]",
		"languages": []string{"en"},
	}, true)
	if searchRes.Code != http.StatusOK || !strings.Contains(searchRes.Body.String(), "888123") {
		t.Fatalf("POST /subtitles/search status=%d body=%s", searchRes.Code, searchRes.Body.String())
	}

	// 3. Download & attach subtitle to movie external_media_id="555"
	attRes := doReq(http.MethodPost, "/api/v1/subtitles/attach", map[string]any{
		"media_type":        "movie",
		"external_media_id": "555",
		"media_title":       "Inception (2010)",
		"language":          "en",
		"language_name":     "English",
		"provider":          "opensubtitles",
		"file_id":           "888123",
	}, true)
	if attRes.Code != http.StatusCreated {
		t.Fatalf("POST /subtitles/attach status=%d body=%s", attRes.Code, attRes.Body.String())
	}
	var enSub subtitles.SubtitleDTO
	_ = json.Unmarshal(attRes.Body.Bytes(), &enSub)
	defer func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM subtitles WHERE external_media_id = '555'`)
	}()
	if enSub.CueCount != 1 {
		t.Fatalf("expected 1 cue, got %+v", enSub)
	}

	// Verify public .vtt, .srt, and HLS .m3u8 subtitle playlist serving
	vttRes := doReq(http.MethodGet, enSub.VTTURL, nil, false)
	if vttRes.Code != http.StatusOK || !strings.Contains(vttRes.Body.String(), "WEBVTT") {
		t.Fatalf("GET VTT failed: %d %s", vttRes.Code, vttRes.Body.String())
	}
	hlsSubRes := doReq(http.MethodGet, enSub.HLSURL, nil, false)
	if hlsSubRes.Code != http.StatusOK || !strings.Contains(hlsSubRes.Body.String(), enSub.VTTURL) {
		t.Fatalf("GET HLS subtitle playlist failed: %d %s", hlsSubRes.Code, hlsSubRes.Body.String())
	}

	// 4. AI-Translate attached English subtitle to Spanish
	trRes := doReq(http.MethodPost, "/api/v1/subtitles/"+enSub.ID.String()+"/translate", map[string]any{
		"target_language":      "es",
		"target_language_name": "Spanish",
	}, true)
	if trRes.Code != http.StatusCreated {
		t.Fatalf("POST /subtitles/{id}/translate status=%d body=%s", trRes.Code, trRes.Body.String())
	}
	var esSub subtitles.SubtitleDTO
	_ = json.Unmarshal(trRes.Body.Bytes(), &esSub)
	esVTT := doReq(http.MethodGet, esSub.VTTURL, nil, false)
	if !strings.Contains(esVTT.Body.String(), "[Spanish] You mustn't be afraid") {
		t.Fatalf("expected translated Spanish cue in VTT, got:\n%s", esVTT.Body.String())
	}

	// 5. Verify XC VOD Browser + Signed Proxy HLS Subtitle Track Injection!
	srcBaseEnc, _ := cipher.EncryptString(mockOSSrv.URL)
	srcUserEnc, _ := cipher.EncryptString("u1")
	srcPassEnc, _ := cipher.EncryptString("p1")
	var srcID uuid.UUID
	_ = pool.QueryRow(ctx, `
		INSERT INTO sources (name, source_type, base_url_enc, username_enc, password_enc)
		VALUES ('Phase10 XC VOD', 'xc_api', $1, $2, $3)
		RETURNING id
	`, srcBaseEnc, srcUserEnc, srcPassEnc).Scan(&srcID)
	defer func() { _, _ = pool.Exec(context.Background(), `DELETE FROM sources WHERE id = $1`, srcID) }()

	vodRes := doReq(http.MethodGet, "/api/v1/sources/"+srcID.String()+"/vod", nil, true)
	if vodRes.Code != http.StatusOK || !strings.Contains(vodRes.Body.String(), "Inception") {
		t.Fatalf("GET /sources/{id}/vod status=%d body=%s", vodRes.Code, vodRes.Body.String())
	}

	prevRes := doReq(http.MethodGet, "/api/v1/sources/"+srcID.String()+"/vod/555/preview?ext=m3u8", nil, true)
	if prevRes.Code != http.StatusOK {
		t.Fatalf("GET vod preview status=%d body=%s", prevRes.Code, prevRes.Body.String())
	}
	var prevBody struct {
		StreamURL string                  `json:"stream_url"`
		Subtitles []subtitles.SubtitleDTO `json:"subtitles"`
	}
	_ = json.Unmarshal(prevRes.Body.Bytes(), &prevBody)
	if len(prevBody.Subtitles) != 2 {
		t.Fatalf("expected 2 attached subtitles (en + es), got %d", len(prevBody.Subtitles))
	}

	// Fetch signed HLS master playlist and confirm #EXT-X-MEDIA:TYPE=SUBTITLES was auto-injected!
	manifestRes := doReq(http.MethodGet, prevBody.StreamURL, nil, false)
	manifest := manifestRes.Body.String()
	if !strings.Contains(manifest, `#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID="sf-subs"`) || !strings.Contains(manifest, `SUBTITLES="sf-subs"`) {
		t.Fatalf("expected auto-injected HLS subtitle tracks in master playlist, got:\n%s", manifest)
	}
}
