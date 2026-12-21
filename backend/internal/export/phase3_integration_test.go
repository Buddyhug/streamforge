package export_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/cloud"
	"github.com/streamforge/backend/internal/config"
	"github.com/streamforge/backend/internal/crypto"
	"github.com/streamforge/backend/internal/db"
	"github.com/streamforge/backend/internal/epg"
	"github.com/streamforge/backend/internal/export"
	"github.com/streamforge/backend/internal/ingest"
	"github.com/streamforge/backend/internal/layout"
	"github.com/streamforge/backend/internal/users"
	"github.com/streamforge/backend/internal/worker"
)

func TestPhase3EndToEnd(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	redisURL := os.Getenv("TEST_REDIS_URL")
	if dbURL == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL integration test")
	}
	if redisURL == "" {
		redisURL = "redis://redis:6379/1"
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	pool, err := db.Connect(ctx, dbURL)
	if err != nil {
		t.Fatalf("db.Connect failed: %v", err)
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("db.Migrate failed: %v", err)
	}

	key := make([]byte, 32)
	_, _ = rand.Read(key)
	cipher, _ := crypto.NewCipher(key)

	ingestSvc := ingest.NewService(pool, cipher)
	epgSvc := epg.NewService(pool, ingestSvc)
	layoutSvc := layout.NewService(pool)
	exportSvc := export.NewService(pool, cipher)
	usersSvc := users.NewService(pool, cipher)

	// 1. Ingest a provider source with XC-style stream URLs.
	sourceID := uuid.New()
	srcURLEnc, _ := cipher.EncryptString("http://shared-provider.local/playlist.m3u8")
	if _, err := pool.Exec(ctx, `
		INSERT INTO sources (id, name, source_type, base_url_enc)
		VALUES ($1, 'Shared Provider', 'm3u_url', $2)
	`, sourceID, srcURLEnc); err != nil {
		t.Fatalf("inserting source: %v", err)
	}
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM sources WHERE id = $1`, sourceID) }()

	m3u := `#EXTM3U
#EXTINF:-1 tvg-id="espn.us" group-title="Sports",ESPN HD
http://shared-provider.local:8080/live/master_u/master_p/1001.ts
#EXTINF:-1 tvg-id="cnn.us" group-title="News",CNN HD
http://shared-provider.local:8080/live/master_u/master_p/1002.ts
`
	if _, err := ingestSvc.SyncM3UReader(ctx, sourceID, strings.NewReader(m3u)); err != nil {
		t.Fatalf("SyncM3UReader failed: %v", err)
	}

	// 2. Create 1 curated layout containing both channels.
	lay, err := layoutSvc.CreateLayout(ctx, "Shared Family Layout", nil, 1, 7)
	if err != nil {
		t.Fatalf("CreateLayout failed: %v", err)
	}
	defer func() { _ = layoutSvc.DeleteLayout(ctx, lay.ID) }()

	grp, _ := layoutSvc.CreateGroup(ctx, lay.ID, "Live TV", nil)
	chIDs := queryChannelIDs(t, ctx, pool, `SELECT id FROM provider_channels WHERE source_id = $1 ORDER BY raw_name ASC`, sourceID)
	if _, err := layoutSvc.BulkAddChannels(ctx, lay.ID, grp.ID, chIDs); err != nil {
		t.Fatalf("BulkAddChannels failed: %v", err)
	}

	// 3. Create User A & User B sharing the same layout with DISTINCT upstream credentials.
	suffix := uuid.New().String()[:6]
	userA, err := usersSvc.CreateUser(ctx, users.CreateUserInput{
		Username:   "alice_" + suffix,
		Password:   "passA123",
		Role:       "user",
		XCUsername: "xc_alice_" + suffix,
	})
	if err != nil {
		t.Fatalf("CreateUser A failed: %v", err)
	}
	defer func() { _ = usersSvc.DeleteUser(ctx, userA.ID) }()

	userB, err := usersSvc.CreateUser(ctx, users.CreateUserInput{
		Username:   "bob_" + suffix,
		Password:   "passB123",
		Role:       "user",
		XCUsername: "xc_bob_" + suffix,
	})
	if err != nil {
		t.Fatalf("CreateUser B failed: %v", err)
	}
	defer func() { _ = usersSvc.DeleteUser(ctx, userB.ID) }()

	_ = usersSvc.AssignLayout(ctx, userA.ID, users.AssignLayoutInput{LayoutID: lay.ID, IsPrimaryXC: true})
	_ = usersSvc.AssignLayout(ctx, userB.ID, users.AssignLayoutInput{LayoutID: lay.ID, IsPrimaryXC: true})
	_ = usersSvc.UpsertSourceCredential(ctx, userA.ID, sourceID, "alice_prov", "alice_secret")
	_ = usersSvc.UpsertSourceCredential(ctx, userB.ID, sourceID, "bob_prov", "bob_secret")

	// Verify User A and User B export identical curated channel lists with swapped upstream credentials!
	var bufA, bufB bytes.Buffer
	nA, err := exportSvc.StreamLayoutM3UForUser(ctx, lay.ID, &userA.ID, &bufA)
	if err != nil || nA != 2 {
		t.Fatalf("StreamLayoutM3UForUser A failed: n=%d err=%v", nA, err)
	}
	nB, err := exportSvc.StreamLayoutM3UForUser(ctx, lay.ID, &userB.ID, &bufB)
	if err != nil || nB != 2 {
		t.Fatalf("StreamLayoutM3UForUser B failed: n=%d err=%v", nB, err)
	}

	outA, outB := bufA.String(), bufB.String()
	if !strings.Contains(outA, "/live/alice_prov/alice_secret/1001.ts") || strings.Contains(outA, "master_u") {
		t.Fatalf("User A M3U credential swap failed:\n%s", outA)
	}
	if !strings.Contains(outB, "/live/bob_prov/bob_secret/1001.ts") || strings.Contains(outB, "alice_prov") {
		t.Fatalf("User B M3U credential swap failed:\n%s", outB)
	}

	// 4. Test Asynq Redis Worker executing a scheduled/queued Cloud Sync job for User B with token refresh!
	var mu sync.Mutex
	uploadedFiles := map[string]string{}
	refreshed := false

	mockDropbox := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/oauth2/token":
			refreshed = true
			_, _ = w.Write([]byte(`{"access_token":"refreshed-tok-xyz","expires_in":14400}`))
		case "/2/files/upload":
			b, _ := io.ReadAll(r.Body)
			arg := r.Header.Get("Dropbox-API-Arg")
			if strings.Contains(arg, "bob.m3u8") {
				uploadedFiles["m3u"] = string(b)
			} else {
				uploadedFiles["epg"] = string(b)
			}
			_, _ = w.Write([]byte(`{"id":"id:file1"}`))
		case "/2/sharing/create_shared_link_with_settings":
			_, _ = w.Write([]byte(`{"url":"https://www.dropbox.com/s/test/file?dl=0"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockDropbox.Close()

	cloudSvc := cloud.NewService(pool, cipher, exportSvc, &config.Config{
		DropboxClientID:     "dbx-cid",
		DropboxClientSecret: "dbx-sec",
	})
	cloudSvc.DropboxAPIBaseURL = mockDropbox.URL
	cloudSvc.DropboxContentBaseURL = mockDropbox.URL
	cloudSvc.SetHTTPClientForTests(mockDropbox.Client())

	expired := time.Now().UTC().Add(-10 * time.Minute)
	targetID, err := cloudSvc.CreateTarget(ctx, cloud.CreateTargetInput{
		LayoutID:         lay.ID,
		UserID:           &userB.ID,
		Provider:         "dropbox",
		AccessToken:      "expired-token",
		RefreshToken:     "valid-refresh-token",
		TokenExpiresAt:   &expired,
		RemoteFolderPath: "/IPTV",
		M3UFilename:      "bob.m3u8",
		EPGFilename:      "bob.xml.gz",
		CronSchedule:     "0 4 * * *",
	})
	if err != nil {
		t.Fatalf("CreateTarget failed: %v", err)
	}
	defer func() { _ = cloudSvc.DeleteTarget(ctx, targetID) }()

	eng, err := worker.NewEngine(redisURL, pool, cipher, ingestSvc, epgSvc, nil, layoutSvc, cloudSvc, 720, 180)
	if err != nil {
		t.Fatalf("worker.NewEngine failed: %v", err)
	}
	if err := eng.Start(ctx); err != nil {
		t.Fatalf("worker.Start failed: %v", err)
	}
	defer eng.Shutdown()

	jobID, err := eng.EnqueueCloudPush(ctx, targetID)
	if err != nil {
		t.Fatalf("EnqueueCloudPush failed: %v", err)
	}

	// Poll sync_jobs until completed (up to 10 seconds).
	deadline := time.Now().Add(10 * time.Second)
	var finalStatus string
	for time.Now().Before(deadline) {
		_ = pool.QueryRow(ctx, `SELECT status FROM sync_jobs WHERE id = $1`, jobID).Scan(&finalStatus)
		if finalStatus == "completed" || finalStatus == "failed" {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if finalStatus != "completed" {
		t.Fatalf("expected cloud_push worker job to complete, got status=%q", finalStatus)
	}

	mu.Lock()
	defer mu.Unlock()
	if !refreshed {
		t.Fatalf("expected expired OAuth token to be refreshed automatically")
	}
	if !strings.Contains(uploadedFiles["m3u"], "/live/bob_prov/bob_secret/1001.ts") {
		t.Fatalf("expected uploaded M3U in Dropbox to contain User B swapped credentials, got:\n%s", uploadedFiles["m3u"])
	}
	t.Log("Phase 3 E2E verified: multi-user credential swapping, OAuth token auto-refresh, Dropbox upload, and Asynq Redis worker audit logging")
}
