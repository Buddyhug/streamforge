package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"mime/multipart"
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

func TestPhase13AuditSecurityAndReliabilityFixes(t *testing.T) {
	ctx := context.Background()
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://streamforge:changeme_db_password@postgres:5432/streamforge?sslmode=disable"
	}
	pool, err := db.Connect(ctx, dbURL)
	if err != nil {
		t.Skipf("PostgreSQL unavailable: %v", err)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("db.Migrate failed: %v", err)
	}

	cipher, err := crypto.NewCipher([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatalf("crypto.NewCipher: %v", err)
	}
	authSvc := auth.NewService(pool, cipher, []byte("audit-test-jwt-secret"))
	layoutSvc := layout.NewService(pool)
	exportSvc := export.NewService(pool, cipher)
	xcSrv := xc.NewServer(pool, "", cipher, exportSvc, "http://localhost:8080")
	defer xcSrv.Close()

	srv := NewServer(pool, cipher, authSvc, nil, nil, nil, nil, layoutSvc, exportSvc, nil, nil, nil, xcSrv, t.TempDir(), t.TempDir())
	router := srv.Router()

	adminToken, _, err := authSvc.GenerateToken(auth.UserInfo{
		ID: uuid.New(), Username: "audit_admin", Role: "admin", XCUsername: "audit_admin",
	})
	if err != nil {
		t.Fatalf("GenerateToken admin: %v", err)
	}

	// Create a real non-admin user in DB for RBAC & export isolation tests
	var regularUID uuid.UUID
	xcPassEnc, _ := cipher.EncryptString("audit_xc_pass")
	if err := pool.QueryRow(ctx, `
		INSERT INTO users (username, password_hash, role, xc_username, xc_password_enc)
		VALUES ('p13_regular_user', 'notused', 'user', 'p13_xc_user', $1)
		RETURNING id
	`, xcPassEnc).Scan(&regularUID); err != nil {
		t.Fatalf("insert regular user: %v", err)
	}
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, regularUID) }()

	userToken, _, err := authSvc.GenerateToken(auth.UserInfo{
		ID: regularUID, Username: "p13_regular_user", Role: "user", XCUsername: "p13_xc_user",
	})
	if err != nil {
		t.Fatalf("GenerateToken user: %v", err)
	}

	// 1. P0-1: RBAC Lockdown — non-admin 'user' MUST get 403 Forbidden on admin routes
	adminOnlyChecks := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/sources"},
		{http.MethodPost, "/api/v1/layouts"},
		{http.MethodGet, "/api/v1/backups"},
		{http.MethodGet, "/api/v1/metadata/settings"},
		{http.MethodGet, "/api/v1/alerts/webhooks"},
		{http.MethodGet, "/api/v1/users"},
	}
	for _, tc := range adminOnlyChecks {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set("Authorization", "Bearer "+userToken)
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden for non-admin on %s %s, got %d", tc.method, tc.path, rec.Code)
		}
	}

	// 2. P0-2: SSRF & Open-Proxy blocking on /api/v1/logos/proxy
	for _, badURL := range []string{
		"http://127.0.0.1:8080/healthz",
		"http://postgres:5432/",
		"http://169.254.169.254/latest/meta-data/",
		"https://example.com/unregistered-logo.png",
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/logos/proxy?url="+badURL, nil)
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden for logo proxy url %q, got %d (%s)", badURL, rec.Code, rec.Body.String())
		}
	}

	// 3. P1-1: SVG upload served with strict sandbox CSP + nosniff
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, _ := mw.CreateFormFile("file", "test.svg")
	_, _ = fw.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`))
	_ = mw.Close()

	upRec := httptest.NewRecorder()
	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/logos/upload", &mpBuf)
	upReq.Header.Set("Authorization", "Bearer "+adminToken)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	router.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on SVG upload, got %d: %s", upRec.Code, upRec.Body.String())
	}
	var upResp struct {
		URL string `json:"url"`
	}
	_ = json.Unmarshal(upRec.Body.Bytes(), &upResp)

	getRec := httptest.NewRecorder()
	router.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, upResp.URL, nil))
	if !strings.Contains(getRec.Header().Get("Content-Security-Policy"), "sandbox") ||
		getRec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("expected sandbox CSP & nosniff on served SVG, got CSP=%q XCTO=%q",
			getRec.Header().Get("Content-Security-Policy"), getRec.Header().Get("X-Content-Type-Options"))
	}

	// 4. P1-5: ?token= query auth rejected on non-download endpoints, plus login brute-force rate limit
	qRec := httptest.NewRecorder()
	router.ServeHTTP(qRec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/me?token="+adminToken, nil))
	if qRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when passing ?token= to /api/v1/auth/me, got %d", qRec.Code)
	}

	// Trigger 15 failed logins from a dedicated test IP -> 16th MUST return 429
	for i := 0; i < 16; i++ {
		lRec := httptest.NewRecorder()
		lReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"username":"nonexistent_p13","password":"wrong"}`))
		lReq.Header.Set("Content-Type", "application/json")
		lReq.RemoteAddr = "198.51.100.42:12345"
		router.ServeHTTP(lRec, lReq)
		if i == 15 && lRec.Code != http.StatusTooManyRequests {
			t.Fatalf("expected 429 Too Many Requests on 16th failed login, got %d", lRec.Code)
		}
	}

	// 5. P2-4: Expired OAuth state MUST be rejected
	expiredStateRaw, _ := json.Marshal(oauthState{
		LayoutID:  uuid.New(),
		Nonce:     "expired-nonce",
		ExpiresAt: time.Now().UTC().Add(-5 * time.Minute).Unix(),
	})
	encExpired, _ := cipher.Encrypt(expiredStateRaw)
	oRec := httptest.NewRecorder()
	router.ServeHTTP(oRec, httptest.NewRequest(http.MethodGet,
		"/api/v1/cloud/oauth/dropbox/callback?code=abc&state="+base64.RawURLEncoding.EncodeToString(encExpired), nil))
	if oRec.Code != http.StatusBadRequest || !strings.Contains(oRec.Body.String(), "expired_state") {
		t.Fatalf("expected 400 expired_state on expired OAuth callback, got %d: %s", oRec.Code, oRec.Body.String())
	}

	// 6. P2-6: Health-aware 302 failover — when primary is 'offline', 302 redirects to healthy backup!
	var srcID, lid, gid, primaryChID, backupChID uuid.UUID
	var xcStreamID int
	baseEnc, _ := cipher.EncryptString("http://example.com/p13")
	primEnc, _ := cipher.EncryptString("http://primary.invalid/live/dead.ts")
	backEnc, _ := cipher.EncryptString("http://backup.example.com/live/healthy.ts")
	_ = pool.QueryRow(ctx, `INSERT INTO sources (name, source_type, base_url_enc) VALUES ('P13 Src', 'm3u_url', $1) RETURNING id`, baseEnc).Scan(&srcID)
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM sources WHERE id = $1`, srcID) }()

	_ = pool.QueryRow(ctx, `INSERT INTO layouts (name) VALUES ('P13 Failover Layout') RETURNING id`).Scan(&lid)
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM layouts WHERE id = $1`, lid) }()

	_ = pool.QueryRow(ctx, `INSERT INTO layout_groups (layout_id, name) VALUES ($1, 'Live') RETURNING id`, lid).Scan(&gid)
	_ = pool.QueryRow(ctx, `
		INSERT INTO provider_channels (source_id, external_id, raw_name, normalized_name, stream_url_enc, health_status)
		VALUES ($1, 'p13-dead', 'ESPN Primary', 'espn', $2, 'offline') RETURNING id
	`, srcID, primEnc).Scan(&primaryChID)
	_ = pool.QueryRow(ctx, `
		INSERT INTO provider_channels (source_id, external_id, raw_name, normalized_name, stream_url_enc, health_status)
		VALUES ($1, 'p13-ok', 'ESPN Backup', 'espn', $2, 'online') RETURNING id
	`, srcID, backEnc).Scan(&backupChID)

	_ = pool.QueryRow(ctx, `
		INSERT INTO layout_channels (layout_id, layout_group_id, provider_channel_id, custom_name, backup_channel_ids)
		VALUES ($1, $2, $3, 'ESPN', ARRAY[$4]::uuid[]) RETURNING xc_stream_id
	`, lid, gid, primaryChID, backupChID).Scan(&xcStreamID)

	// Unassigned user MUST get 403 on M3U export before assignment
	unRec := httptest.NewRecorder()
	unReq := httptest.NewRequest(http.MethodGet, "/api/v1/layouts/"+lid.String()+"/export/m3u", nil)
	unReq.Header.Set("Authorization", "Bearer "+userToken)
	router.ServeHTTP(unRec, unReq)
	if unRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unassigned user M3U export, got %d", unRec.Code)
	}

	// Assign layout to regular user (proxy_streams = FALSE -> HTTP 302 mode)
	_, _ = pool.Exec(ctx, `INSERT INTO user_layouts (user_id, layout_id, is_primary_xc, proxy_streams) VALUES ($1, $2, TRUE, FALSE)`, regularUID, lid)

	playRec := httptest.NewRecorder()
	router.ServeHTTP(playRec, httptest.NewRequest(http.MethodGet, "/live/p13_xc_user/audit_xc_pass/"+strings.TrimSpace(json.Number(string(rune('0'))).String())+".ts", nil))
	// Use actual xcStreamID
	playRec2 := httptest.NewRecorder()
	router.ServeHTTP(playRec2, httptest.NewRequest(http.MethodGet, "/live/p13_xc_user/audit_xc_pass/"+intToStr(xcStreamID)+".ts", nil))
	if playRec2.Code != http.StatusFound || playRec2.Header().Get("Location") != "http://backup.example.com/live/healthy.ts" {
		t.Fatalf("expected 302 failover to healthy backup, got %d Location=%q", playRec2.Code, playRec2.Header().Get("Location"))
	}
}

func intToStr(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
