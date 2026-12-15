package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/auth"
	"github.com/streamforge/backend/internal/crypto"
	"github.com/streamforge/backend/internal/db"
	"github.com/streamforge/backend/internal/export"
	"github.com/streamforge/backend/internal/layout"
)

func TestPhase11QualityProbeAndBestQualityDeduplicate(t *testing.T) {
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

	cipher, _ := crypto.NewCipher(bytes.Repeat([]byte{0x55}, 32))
	authSvc := auth.NewService(pool, cipher, []byte("test-jwt-secret-32-bytes-minimum!!"))
	layoutSvc := layout.NewService(pool)
	exportSvc := export.NewService(pool, cipher)

	mockHLS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/espn-4k-dead.m3u8":
			w.WriteHeader(http.StatusInternalServerError)
		case "/espn-sd.m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1200000,RESOLUTION=854x480,FRAME-RATE=30.000\nsd.m3u8\n"))
		case "/espn-hd.m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=3200000,RESOLUTION=1280x720,FRAME-RATE=30.000\nhd.m3u8\n"))
		case "/espn-fhd60.m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=6800000,RESOLUTION=1920x1080,FRAME-RATE=60.000\nfhd.m3u8\n"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockHLS.Close()

	srv := NewServer(pool, cipher, authSvc, nil, nil, nil, nil, layoutSvc, exportSvc, nil, nil, nil, nil, t.TempDir(), t.TempDir())
	router := srv.Router()

	uname := "phase11_u_" + uuid.New().String()[:8]
	passHash, _ := auth.HashPassword("phase11_secret_123")
	xcEnc, _ := cipher.EncryptString("xc_pass_11")
	var userID uuid.UUID
	_ = pool.QueryRow(ctx, `
		INSERT INTO users (username, password_hash, role, is_active, xc_username, xc_password_enc, max_connections)
		VALUES ($1, $2, 'admin', TRUE, $1, $3, 2)
		RETURNING id
	`, uname, passHash, xcEnc).Scan(&userID)
	defer func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID) }()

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

	srcEnc, _ := cipher.EncryptString(mockHLS.URL + "/m3u")
	var srcID uuid.UUID
	_ = pool.QueryRow(ctx, `INSERT INTO sources (name, source_type, base_url_enc) VALUES ('Phase11 Src', 'm3u_url', $1) RETURNING id`, srcEnc).Scan(&srcID)
	defer func() { _, _ = pool.Exec(context.Background(), `DELETE FROM sources WHERE id = $1`, srcID) }()

	insertPC := func(extID, rawName, path string) uuid.UUID {
		enc, _ := cipher.EncryptString(mockHLS.URL + path)
		var id uuid.UUID
		_ = pool.QueryRow(ctx, `
			INSERT INTO provider_channels (source_id, external_id, raw_name, normalized_name, stream_url_enc, is_active)
			VALUES ($1, $2, $3, 'espn', $4, TRUE)
			RETURNING id
		`, srcID, extID, rawName, enc).Scan(&id)
		return id
	}
	pcDead4K := insertPC("p11-4k", "US | ESPN 4K UHD", "/espn-4k-dead.m3u8")
	pcSD := insertPC("p11-sd", "US | ESPN SD", "/espn-sd.m3u8")
	pcHD := insertPC("p11-hd", "US | ESPN HD", "/espn-hd.m3u8")
	pcFHD60 := insertPC("p11-fhd", "US | ESPN FHD 60FPS", "/espn-fhd60.m3u8")

	var layoutID, groupID uuid.UUID
	_ = pool.QueryRow(ctx, `INSERT INTO layouts (name) VALUES ('Phase11 Quality Layout') RETURNING id`).Scan(&layoutID)
	defer func() { _, _ = pool.Exec(context.Background(), `DELETE FROM layouts WHERE id = $1`, layoutID) }()
	_ = pool.QueryRow(ctx, `INSERT INTO layout_groups (layout_id, name, sort_order) VALUES ($1, 'Sports', 0) RETURNING id`, layoutID).Scan(&groupID)

	insertLC := func(pcID uuid.UUID, name string, order int) uuid.UUID {
		var id uuid.UUID
		_ = pool.QueryRow(ctx, `
			INSERT INTO layout_channels (layout_id, layout_group_id, provider_channel_id, custom_name, sort_order)
			VALUES ($1, $2, $3, $4, $5)
			RETURNING id
		`, layoutID, groupID, pcID, name, order).Scan(&id)
		return id
	}
	lcDead4K := insertLC(pcDead4K, "US | ESPN 4K UHD", 0)
	lcSD := insertLC(pcSD, "US | ESPN SD", 1)
	lcHD := insertLC(pcHD, "US | ESPN HD", 2)
	lcFHD60 := insertLC(pcFHD60, "US | ESPN FHD 60FPS", 3)

	// 1. Dry-run with live probing
	dryRes := doReq(http.MethodPost, "/api/v1/layouts/"+layoutID.String()+"/quality/deduplicate", map[string]any{
		"dry_run":           true,
		"probe_streams":     true,
		"action":            "hide",
		"demote_to_backups": true,
	})
	if dryRes.Code != http.StatusOK {
		t.Fatalf("dry-run quality deduplicate status=%d body=%s", dryRes.Code, dryRes.Body.String())
	}
	var dryBody struct {
		ProbedStreams      int                 `json:"probed_streams"`
		DuplicateClusters  int                 `json:"duplicate_clusters"`
		DuplicatesAffected int                 `json:"duplicates_affected"`
		BackupsDemoted     int                 `json:"backups_demoted"`
		Clusters           []qualityClusterDTO `json:"clusters"`
	}
	_ = json.Unmarshal(dryRes.Body.Bytes(), &dryBody)
	if dryBody.ProbedStreams != 4 || dryBody.DuplicateClusters != 1 || dryBody.DuplicatesAffected != 3 || dryBody.BackupsDemoted != 2 {
		t.Fatalf("unexpected dry-run summary: %+v", dryBody)
	}
	win := dryBody.Clusters[0].Winner
	if win.LayoutChannelID != lcFHD60 || win.Resolution != "1080p" || win.BitrateKbps != 6800 || win.FPS != 60 {
		t.Fatalf("expected US | ESPN FHD 60FPS (1080p, 6800kbps, 60fps) to win, got %+v", win)
	}

	// 1b. Test SD-Only-When-HD-Exists mode (dry-run): should ONLY target lcSD (480p), leaving 720p HD & 1080p FHD untouched!
	sdOnlyRes := doReq(http.MethodPost, "/api/v1/layouts/"+layoutID.String()+"/quality/deduplicate", map[string]any{
		"dry_run":                true,
		"probe_streams":          false,
		"action":                 "hide",
		"sd_only_when_hd_exists": true,
	})
	if sdOnlyRes.Code != http.StatusOK {
		t.Fatalf("sd_only_when_hd_exists dry-run status=%d body=%s", sdOnlyRes.Code, sdOnlyRes.Body.String())
	}
	var sdOnlyBody struct {
		DuplicatesAffected int                 `json:"duplicates_affected"`
		Clusters           []qualityClusterDTO `json:"clusters"`
	}
	_ = json.Unmarshal(sdOnlyRes.Body.Bytes(), &sdOnlyBody)
	if sdOnlyBody.DuplicatesAffected != 1 || len(sdOnlyBody.Clusters) != 1 || sdOnlyBody.Clusters[0].Demoted[0].LayoutChannelID != lcSD {
		t.Fatalf("expected sd_only_when_hd_exists to target ONLY lcSD (480p), got %+v", sdOnlyBody)
	}

	// 2. Apply best-quality deduplication (no need to re-probe since DB telemetry is now fresh)
	applyRes := doReq(http.MethodPost, "/api/v1/layouts/"+layoutID.String()+"/quality/deduplicate", map[string]any{
		"dry_run":           false,
		"probe_streams":     false,
		"action":            "hide",
		"demote_to_backups": true,
	})
	if applyRes.Code != http.StatusOK {
		t.Fatalf("apply quality deduplicate status=%d body=%s", applyRes.Code, applyRes.Body.String())
	}

	// Verify only lcFHD60 is visible, lcDead4K/lcSD/lcHD are hidden, and lcFHD60 has [pcHD, pcSD] as failover backups!
	var visibleCount int
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM layout_channels WHERE layout_id = $1 AND is_hidden = FALSE`, layoutID).Scan(&visibleCount)
	if visibleCount != 1 {
		t.Fatalf("expected exactly 1 visible winning channel, got %d", visibleCount)
	}
	var winnerHidden bool
	var winnerBackups []uuid.UUID
	_ = pool.QueryRow(ctx, `SELECT is_hidden, backup_channel_ids FROM layout_channels WHERE id = $1`, lcFHD60).Scan(&winnerHidden, &winnerBackups)
	if winnerHidden || len(winnerBackups) != 2 || winnerBackups[0] != pcHD || winnerBackups[1] != pcSD {
		t.Fatalf("expected winner visible with backups [pcHD, pcSD], got hidden=%v backups=%v", winnerHidden, winnerBackups)
	}
	_ = lcDead4K
	_ = lcSD
	_ = lcHD
}
