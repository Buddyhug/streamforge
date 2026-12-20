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
)

func TestPhase8LogoPacksAutoFailoverAndStudioBackups(t *testing.T) {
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

	cipher, _ := crypto.NewCipher(bytes.Repeat([]byte{0xef}, 32))
	authSvc := auth.NewService(pool, cipher, []byte("test-jwt-secret-32-bytes-minimum!!"))
	layoutSvc := layout.NewService(pool)
	exportSvc := export.NewService(pool, cipher)

	srv := NewServer(pool, cipher, authSvc, nil, nil, nil, nil, layoutSvc, exportSvc, nil, nil, nil, nil, t.TempDir(), t.TempDir())
	srv.SetAllowPrivateProxy(true)
	router := srv.Router()

	uname := "phase8_u_" + uuid.New().String()[:8]
	passHash, _ := auth.HashPassword("phase8_secret_123")
	xcEnc, _ := cipher.EncryptString("xc_pass_8")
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

	// 1. Test Custom Logo Pack URL Importer
	mockPackSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
			{"name": "Custom Sports Prime", "url": "https://cdn.example.com/custom-sports-prime.png", "category": "Sports", "country": "US", "aliases": ["sports prime"]}
		]`))
	}))
	defer mockPackSrv.Close()

	packName := "Phase8 Custom Pack " + uuid.New().String()[:6]
	impRes := doReq(http.MethodPost, "/api/v1/logos/packs/import", map[string]any{
		"name":       packName,
		"source_url": mockPackSrv.URL + "/pack.json",
	})
	if impRes.Code != http.StatusCreated {
		t.Fatalf("POST /logos/packs/import status=%d body=%s", impRes.Code, impRes.Body.String())
	}
	var packDTO customLogoPackDTO
	_ = json.Unmarshal(impRes.Body.Bytes(), &packDTO)
	defer func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM custom_logo_packs WHERE name = $1`, packName)
	}()
	if packDTO.LogoCount != 1 {
		t.Fatalf("expected logo_count=1, got %+v", packDTO)
	}

	libRes := doReq(http.MethodGet, "/api/v1/logos/library?q=sports+prime", nil)
	if libRes.Code != http.StatusOK || !strings.Contains(libRes.Body.String(), "custom-sports-prime.png") {
		t.Fatalf("expected imported custom logo in library, got %d %s", libRes.Code, libRes.Body.String())
	}

	// 2. Test Multi-Provider Auto-Failover Rules Engine
	srcAEnc, _ := cipher.EncryptString("http://provider-a.invalid/m3u")
	srcBEnc, _ := cipher.EncryptString("http://provider-b.invalid/m3u")
	srcCEnc, _ := cipher.EncryptString("http://provider-c.invalid/m3u")
	var srcAID, srcBID, srcCID uuid.UUID
	srcAName := "Provider A " + uuid.New().String()[:5]
	srcBName := "Provider B " + uuid.New().String()[:5]
	srcCName := "Provider C " + uuid.New().String()[:5]
	_ = pool.QueryRow(ctx, `INSERT INTO sources (name, source_type, base_url_enc) VALUES ($1, 'm3u_url', $2) RETURNING id`, srcAName, srcAEnc).Scan(&srcAID)
	_ = pool.QueryRow(ctx, `INSERT INTO sources (name, source_type, base_url_enc) VALUES ($1, 'm3u_url', $2) RETURNING id`, srcBName, srcBEnc).Scan(&srcBID)
	_ = pool.QueryRow(ctx, `INSERT INTO sources (name, source_type, base_url_enc) VALUES ($1, 'm3u_url', $2) RETURNING id`, srcCName, srcCEnc).Scan(&srcCID)
	defer func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM sources WHERE id = ANY($1)`, []uuid.UUID{srcAID, srcBID, srcCID})
	}()

	sEnc, _ := cipher.EncryptString("http://stream.invalid/live.m3u8")
	var pcPrimaryID, pcBackupOnlineID, pcBackupOfflineID uuid.UUID
	_ = pool.QueryRow(ctx, `
		INSERT INTO provider_channels (source_id, external_id, raw_name, normalized_name, tvg_id, stream_url_enc, is_active, health_status)
		VALUES ($1, 'p8-a1', 'US | Sports Prime FHD', 'sports prime', 'sportsprime.us', $2, TRUE, 'online')
		RETURNING id
	`, srcAID, sEnc).Scan(&pcPrimaryID)
	_ = pool.QueryRow(ctx, `
		INSERT INTO provider_channels (source_id, external_id, raw_name, normalized_name, tvg_id, stream_url_enc, is_active, health_status, health_latency_ms)
		VALUES ($1, 'p8-b1', 'Sports Prime HD [US]', 'sports prime', 'sportsprime.us', $2, TRUE, 'online', 120)
		RETURNING id
	`, srcBID, sEnc).Scan(&pcBackupOnlineID)
	_ = pool.QueryRow(ctx, `
		INSERT INTO provider_channels (source_id, external_id, raw_name, normalized_name, tvg_id, stream_url_enc, is_active, health_status)
		VALUES ($1, 'p8-c1', 'Sports Prime Backup', 'sports prime', 'sportsprime.us', $2, TRUE, 'offline')
		RETURNING id
	`, srcCID, sEnc).Scan(&pcBackupOfflineID)

	layoutName := "Phase8 Failover Layout " + uuid.New().String()[:6]
	var layoutID, groupID, lcID uuid.UUID
	_ = pool.QueryRow(ctx, `INSERT INTO layouts (name) VALUES ($1) RETURNING id`, layoutName).Scan(&layoutID)
	defer func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM layouts WHERE name LIKE $1`, layoutName+"%")
	}()
	_ = pool.QueryRow(ctx, `INSERT INTO layout_groups (layout_id, name, sort_order) VALUES ($1, 'Sports', 0) RETURNING id`, layoutID).Scan(&groupID)
	_ = pool.QueryRow(ctx, `
		INSERT INTO layout_channels (layout_id, layout_group_id, provider_channel_id, custom_name, sort_order)
		VALUES ($1, $2, $3, 'US | Sports Prime FHD', 0)
		RETURNING id
	`, layoutID, groupID, pcPrimaryID).Scan(&lcID)

	// Auto-match logo should pick our custom imported pack logo!
	lmRes := doReq(http.MethodPost, "/api/v1/layouts/"+layoutID.String()+"/logos/auto-match", map[string]any{"overwrite_existing": false})
	if lmRes.Code != http.StatusOK {
		t.Fatalf("auto-match logos failed: %d %s", lmRes.Code, lmRes.Body.String())
	}
	var savedLogo string
	_ = pool.QueryRow(ctx, `SELECT COALESCE(custom_logo_url, '') FROM layout_channels WHERE id = $1`, lcID).Scan(&savedLogo)
	if savedLogo != "https://cdn.example.com/custom-sports-prime.png" {
		t.Fatalf("expected custom pack logo, got %q", savedLogo)
	}

	// Dry-run auto-failover with prefer_online=true should pick ONLY pcBackupOnlineID (skipping offline Provider C)
	dryRes := doReq(http.MethodPost, "/api/v1/layouts/"+layoutID.String()+"/failover/auto-link", map[string]any{
		"dry_run":                 true,
		"max_backups_per_channel": 2,
		"prefer_online":           true,
	})
	if dryRes.Code != http.StatusOK {
		t.Fatalf("dry-run failover status=%d body=%s", dryRes.Code, dryRes.Body.String())
	}
	var dryBody struct {
		Linked  int                `json:"linked"`
		Matches []failoverMatchDTO `json:"matches"`
	}
	_ = json.Unmarshal(dryRes.Body.Bytes(), &dryBody)
	if dryBody.Linked != 1 || len(dryBody.Matches) != 1 || len(dryBody.Matches[0].Backups) != 1 || dryBody.Matches[0].Backups[0].ProviderChannelID != pcBackupOnlineID {
		t.Fatalf("expected dry-run to link only online Provider B backup, got %+v", dryBody)
	}

	// Commit auto-failover
	applyRes := doReq(http.MethodPost, "/api/v1/layouts/"+layoutID.String()+"/failover/auto-link", map[string]any{
		"dry_run":                 false,
		"max_backups_per_channel": 2,
		"prefer_online":           true,
	})
	if applyRes.Code != http.StatusOK {
		t.Fatalf("apply failover status=%d body=%s", applyRes.Code, applyRes.Body.String())
	}
	var storedBackups []uuid.UUID
	_ = pool.QueryRow(ctx, `SELECT backup_channel_ids FROM layout_channels WHERE id = $1`, lcID).Scan(&storedBackups)
	if len(storedBackups) != 1 || storedBackups[0] != pcBackupOnlineID {
		t.Fatalf("expected persisted backup [%s], got %v", pcBackupOnlineID, storedBackups)
	}

	// 3. Test Full Studio Backup Snapshot -> Delete -> One-Click Restore
	bkCreateRes := doReq(http.MethodPost, "/api/v1/backups", nil)
	if bkCreateRes.Code != http.StatusCreated {
		t.Fatalf("POST /backups status=%d body=%s", bkCreateRes.Code, bkCreateRes.Body.String())
	}
	var bkCreated struct {
		Filename string              `json:"filename"`
		Summary  studioBackupSummary `json:"summary"`
	}
	_ = json.Unmarshal(bkCreateRes.Body.Bytes(), &bkCreated)
	if !strings.HasSuffix(bkCreated.Filename, ".json.gz") || bkCreated.Summary.LogoPacksCount < 1 || bkCreated.Summary.LayoutsCount < 1 {
		t.Fatalf("unexpected backup summary: %+v", bkCreated)
	}

	// Verify download endpoint
	dlRes := doReq(http.MethodGet, "/api/v1/backups/"+bkCreated.Filename+"/download", nil)
	if dlRes.Code != http.StatusOK || dlRes.Body.Len() == 0 {
		t.Fatalf("GET backup download status=%d len=%d", dlRes.Code, dlRes.Body.Len())
	}

	// Delete the custom logo pack, then restore from server snapshot and verify it comes back!
	_, _ = pool.Exec(ctx, `DELETE FROM custom_logo_packs WHERE name = $1`, packName)

	restRes := doReq(http.MethodPost, "/api/v1/backups/restore", map[string]any{
		"filename": bkCreated.Filename,
	})
	if restRes.Code != http.StatusOK {
		t.Fatalf("POST /backups/restore status=%d body=%s", restRes.Code, restRes.Body.String())
	}
	var restBody struct {
		LogoPacksRestored int `json:"logo_packs_restored"`
		LayoutsRestored   int `json:"layouts_restored"`
	}
	_ = json.Unmarshal(restRes.Body.Bytes(), &restBody)
	if restBody.LogoPacksRestored < 1 || restBody.LayoutsRestored < 1 {
		t.Fatalf("expected logo pack and layout restored, got %+v", restBody)
	}

	// Clean up restored layout copies created by restore
	_, _ = pool.Exec(ctx, `DELETE FROM layouts WHERE name LIKE '% (Restored)'`)
}
