package worker_test

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/aed"
	"github.com/streamforge/backend/internal/crypto"
	"github.com/streamforge/backend/internal/db"
	"github.com/streamforge/backend/internal/epg"
	"github.com/streamforge/backend/internal/ingest"
	"github.com/streamforge/backend/internal/layout"
	"github.com/streamforge/backend/internal/worker"
)

func TestAutoUpdateSchedulerEPGAndAED(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	redisURL := os.Getenv("TEST_WORKER_REDIS_URL")
	if dbURL == "" {
		t.Skip("set TEST_DATABASE_URL to run worker scheduler test")
	}
	if redisURL == "" {
		redisURL = "redis://redis:6379/2"
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	pool, err := db.Connect(ctx, dbURL)
	if err != nil {
		t.Fatalf("db.Connect failed: %v", err)
	}
	defer pool.Close()
	_ = db.Migrate(ctx, pool)

	key := make([]byte, 32)
	_, _ = rand.Read(key)
	cipher, _ := crypto.NewCipher(key)

	now := time.Now().UTC().Truncate(time.Hour)
	mockEPG := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<?xml version="1.0"?><tv><channel id="auto.test"><display-name>Auto Test</display-name></channel><programme start="%s" stop="%s" channel="auto.test"><title>Auto Updated Show</title></programme></tv>`,
			now.Format("20060102150405 +0000"), now.Add(time.Hour).Format("20060102150405 +0000"))
	}))
	defer mockEPG.Close()

	// Insert an enabled HTTP EPG source that has never been synced (last_synced_at IS NULL).
	epgID := uuid.New()
	urlEnc, _ := cipher.EncryptString(mockEPG.URL)
	if _, err := pool.Exec(ctx, `
		INSERT INTO epg_sources (id, name, epg_type, url_enc, is_enabled)
		VALUES ($1, 'Auto Schedule EPG', 'xmltv_url', $2, TRUE)
	`, epgID, urlEnc); err != nil {
		t.Fatalf("inserting epg source: %v", err)
	}
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM epg_sources WHERE id = $1`, epgID) }()

	// Insert a layout with an AED-assigned channel.
	ingestSvc := ingest.NewService(pool, cipher)
	epgSvc := epg.NewService(pool, ingestSvc)
	aedSvc := aed.NewService(pool, cipher, nil)
	layoutSvc := layout.NewService(pool)

	srcID := uuid.New()
	sEnc, _ := cipher.EncryptString("http://auto.local/m.m3u8")
	_, _ = pool.Exec(ctx, `INSERT INTO sources (id, name, source_type, base_url_enc, sync_interval_mins) VALUES ($1, 'AutoSrc', 'm3u_url', $2, 0)`, srcID, sEnc)
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM sources WHERE id = $1`, srcID) }()

	_, _ = ingestSvc.SyncM3UReader(ctx, srcID, strings.NewReader("#EXTM3U\n#EXTINF:-1 group-title=\"PPV\",PPV 99 | Main Event\nhttp://auto.local/live/u/p/99.ts\n"))

	prof, _ := aedSvc.CreateProfile(ctx, aed.Profile{
		Name:             "Auto AED Static",
		Mode:             "static_block",
		DefaultDurationM: 180,
		Timezone:         "UTC",
		FallbackTitle:    "Auto AED Event",
		FallbackDesc:     "Auto refreshed",
	})
	defer func() { _ = aedSvc.DeleteProfile(ctx, prof.ID) }()

	lay, _ := layoutSvc.CreateLayout(ctx, "Auto AED Layout", nil, 1, 2)
	defer func() { _ = layoutSvc.DeleteLayout(ctx, lay.ID) }()
	grp, _ := layoutSvc.CreateGroup(ctx, lay.ID, "PPV", nil)
	var pcID uuid.UUID
	_ = pool.QueryRow(ctx, `SELECT id FROM provider_channels WHERE source_id = $1 LIMIT 1`, srcID).Scan(&pcID)
	_, _ = layoutSvc.BulkAddChannels(ctx, lay.ID, grp.ID, []uuid.UUID{pcID})
	chans, _ := layoutSvc.ListChannels(ctx, lay.ID, &grp.ID, "", nil)
	_ = layoutSvc.UpdateChannel(ctx, lay.ID, chans[0].ID, layout.ChannelUpdate{AEDProfileID: &prof.ID})

	eng, err := worker.NewEngine(redisURL, pool, cipher, ingestSvc, epgSvc, aedSvc, layoutSvc, nil, 720, 180)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	if err := eng.Start(ctx); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer eng.Shutdown()

	// Trigger one scheduler tick and wait for both epg_sync and aed_run jobs to complete.
	eng.RunScheduledTick(ctx, time.Now().UTC())

	deadline := time.Now().Add(10 * time.Second)
	var epgDone, aedDone bool
	for time.Now().Before(deadline) {
		var s1, s2 string
		_ = pool.QueryRow(ctx, `SELECT status FROM sync_jobs WHERE job_type = 'epg_sync' AND target_id = $1 ORDER BY created_at DESC LIMIT 1`, epgID).Scan(&s1)
		_ = pool.QueryRow(ctx, `SELECT status FROM sync_jobs WHERE job_type = 'aed_run' AND target_id = $1 ORDER BY created_at DESC LIMIT 1`, lay.ID).Scan(&s2)
		epgDone = s1 == "completed"
		aedDone = s2 == "completed"
		if epgDone && aedDone {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !epgDone || !aedDone {
		t.Fatalf("expected both scheduled jobs to complete: epgDone=%v aedDone=%v", epgDone, aedDone)
	}
	t.Log("Verified automatic scheduled EPG refresh and AED regeneration via Asynq worker")
}
