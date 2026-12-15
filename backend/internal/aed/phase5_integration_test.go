package aed_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/aed"
	"github.com/streamforge/backend/internal/crypto"
	"github.com/streamforge/backend/internal/db"
	"github.com/streamforge/backend/internal/export"
	"github.com/streamforge/backend/internal/ingest"
	"github.com/streamforge/backend/internal/layout"
	"github.com/streamforge/backend/internal/users"
	"github.com/streamforge/backend/internal/xc"
)

type mockScheduleProvider struct {
	ev aed.SportsEvent
}

func (m *mockScheduleProvider) FetchEvents(_ context.Context, _ string, _ time.Time) ([]aed.SportsEvent, error) {
	return []aed.SportsEvent{m.ev}, nil
}

// TestPhase5AEDAndBackupEndToEnd verifies the Phase 5 Definition of Done:
// - Syncs a mock PPV/Sports channel name
// - Runs AED sports matcher against schedule feed
// - Verifies enriched <programme> appears in BOTH trimmed XMLTV AND XC get_short_epg
// - Verifies Layout Clone + JSON Backup & Restore!
func TestPhase5AEDAndBackupEndToEnd(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	redisURL := os.Getenv("TEST_REDIS_URL")
	if dbURL == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL Phase 5 integration test")
	}
	if redisURL == "" {
		redisURL = "redis://redis:6379/0"
	}

	ctx := context.Background()
	pool, err := db.Connect(ctx, dbURL)
	if err != nil {
		t.Fatalf("db.Connect failed: %v", err)
	}
	defer pool.Close()
	_ = db.Migrate(ctx, pool)

	key := make([]byte, 32)
	_, _ = rand.Read(key)
	cipher, _ := crypto.NewCipher(key)

	eventStart := time.Now().UTC().Truncate(time.Hour).Add(30 * time.Minute)
	sportsProv := &mockScheduleProvider{
		ev: aed.SportsEvent{
			League:      "UFC",
			HomeTeam:    "Alex Pereira",
			AwayTeam:    "Magomed Ankalaev",
			Title:       "UFC 320 Main Event: Pereira vs Ankalaev",
			StartTime:   eventStart,
			DurationMin: 180,
			Venue:       "T-Mobile Arena",
			Description: "Light Heavyweight Championship live from T-Mobile Arena.",
		},
	}

	ingestSvc := ingest.NewService(pool, cipher)
	aedSvc := aed.NewService(pool, cipher, sportsProv)
	layoutSvc := layout.NewService(pool)
	exportSvc := export.NewService(pool, cipher)
	usersSvc := users.NewService(pool, cipher)

	// 1. Ingest a mock PPV channel with event info in raw_name.
	sourceID := uuid.New()
	srcURLEnc, _ := cipher.EncryptString("http://ppv.local/p.m3u8")
	_, _ = pool.Exec(ctx, `INSERT INTO sources (id, name, source_type, base_url_enc) VALUES ($1, 'PPV Source', 'm3u_url', $2)`, sourceID, srcURLEnc)
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM sources WHERE id = $1`, sourceID) }()

	m3u := "#EXTM3U\n#EXTINF:-1 group-title=\"PPV\",PPV 01 | Alex Pereira vs Magomed Ankalaev\nhttp://ppv.local/live/u/p/777.ts\n"
	if _, err := ingestSvc.SyncM3UReader(ctx, sourceID, strings.NewReader(m3u)); err != nil {
		t.Fatalf("SyncM3UReader failed: %v", err)
	}

	// 2. Create AED sports_matcher profile.
	league := "UFC"
	prof, err := aedSvc.CreateProfile(ctx, aed.Profile{
		Name:             "UFC PPV Matcher",
		Mode:             "sports_matcher",
		SportsLeagueID:   &league,
		DefaultDurationM: 180,
		Timezone:         "America/New_York",
		TitleTemplate:    "{{league}}: {{team1}} vs {{team2}}",
		DescTemplate:     "{{desc}}",
		FallbackTitle:    "No PPV Live",
		FallbackDesc:     "Standby",
	})
	if err != nil {
		t.Fatalf("CreateProfile failed: %v", err)
	}
	defer func() { _ = aedSvc.DeleteProfile(ctx, prof.ID) }()

	// 3. Create layout, add PPV channel, assign AED profile, and run SyncLayoutAEDs.
	lay, _ := layoutSvc.CreateLayout(ctx, "PPV Live Layout", nil, 1, 2)
	defer func() { _ = layoutSvc.DeleteLayout(ctx, lay.ID) }()
	grp, _ := layoutSvc.CreateGroup(ctx, lay.ID, "PPV Events", nil)

	var provChID uuid.UUID
	_ = pool.QueryRow(ctx, `SELECT id FROM provider_channels WHERE source_id = $1 LIMIT 1`, sourceID).Scan(&provChID)
	_, _ = layoutSvc.BulkAddChannels(ctx, lay.ID, grp.ID, []uuid.UUID{provChID})

	chans, _ := layoutSvc.ListChannels(ctx, lay.ID, &grp.ID, "", nil)
	if len(chans) != 1 {
		t.Fatalf("expected 1 channel in layout, got %d", len(chans))
	}
	if err := layoutSvc.UpdateChannel(ctx, lay.ID, chans[0].ID, layout.ChannelUpdate{
		AEDProfileID: &prof.ID,
	}); err != nil {
		t.Fatalf("assigning AED profile failed: %v", err)
	}

	aedStats, err := aedSvc.SyncLayoutAEDs(ctx, lay.ID)
	if err != nil {
		t.Fatalf("SyncLayoutAEDs failed: %v", err)
	}
	if aedStats.ChannelsProcessed != 1 || aedStats.SportsMatched != 1 || aedStats.ProgrammesCreated < 2 {
		t.Fatalf("unexpected AED sync stats: %+v", aedStats)
	}

	// 4. Verify enriched <programme> appears in trimmed XMLTV export!
	var xmlBuf bytes.Buffer
	if _, _, err := exportSvc.StreamLayoutXMLTV(ctx, lay.ID, &xmlBuf, false); err != nil {
		t.Fatalf("StreamLayoutXMLTV failed: %v", err)
	}
	if !strings.Contains(xmlBuf.String(), "UFC: Alex Pereira vs Magomed Ankalaev") || !strings.Contains(xmlBuf.String(), "T-Mobile Arena") {
		t.Fatalf("trimmed XMLTV missing enriched AED programme:\n%s", xmlBuf.String())
	}

	// 5. Verify enriched <programme> ALSO appears in XC get_short_epg!
	suf := uuid.New().String()[:6]
	u, _ := usersSvc.CreateUser(ctx, users.CreateUserInput{
		Username:   "aed_u_" + suf,
		Password:   "pass123",
		Role:       "user",
		XCUsername: "aed_xc_" + suf,
		XCPassword: "aed_p_" + suf,
	})
	defer func() { _ = usersSvc.DeleteUser(ctx, u.ID) }()
	_ = usersSvc.AssignLayout(ctx, u.ID, users.AssignLayoutInput{LayoutID: lay.ID, IsPrimaryXC: true})

	xcSrv := xc.NewServer(pool, redisURL, cipher, exportSvc, "http://localhost:8080")
	defer xcSrv.Close()
	r := chi.NewRouter()
	xcSrv.Mount(r)
	ts := httptest.NewServer(r)
	defer ts.Close()

	resp, err := http.Get(fmt.Sprintf("%s/player_api.php?username=%s&password=%s&action=get_short_epg&stream_id=%d&limit=10",
		ts.URL, u.XCUsername, u.XCPassword, chans[0].XCStreamID))
	if err != nil {
		t.Fatalf("XC get_short_epg failed: %v", err)
	}
	var epgResp struct {
		Listings []struct {
			Title       string `json:"title"`
			Description string `json:"description"`
		} `json:"epg_listings"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&epgResp)
	resp.Body.Close()

	foundInXC := false
	for _, l := range epgResp.Listings {
		tBytes, _ := base64.StdEncoding.DecodeString(l.Title)
		dBytes, _ := base64.StdEncoding.DecodeString(l.Description)
		if strings.Contains(string(tBytes), "Alex Pereira") && strings.Contains(string(dBytes), "T-Mobile Arena") {
			foundInXC = true
		}
	}
	if !foundInXC {
		t.Fatalf("XC get_short_epg did not contain enriched AED event: %+v", epgResp.Listings)
	}

	// 6. Verify Layout Clone + JSON Backup & Restore!
	cloned, err := layoutSvc.CloneLayout(ctx, lay.ID, "PPV Live Layout Clone")
	if err != nil {
		t.Fatalf("CloneLayout failed: %v", err)
	}
	defer func() { _ = layoutSvc.DeleteLayout(ctx, cloned.ID) }()

	backup, err := layoutSvc.ExportBackup(ctx, lay.ID)
	if err != nil || len(backup.Groups) != 1 || len(backup.Groups[0].Channels) != 1 {
		t.Fatalf("ExportBackup failed: backup=%+v err=%v", backup, err)
	}
	backup.Name = "PPV Restored From Backup"
	restored, chRestored, err := layoutSvc.RestoreBackup(ctx, *backup)
	if err != nil || chRestored != 1 {
		t.Fatalf("RestoreBackup failed: chRestored=%d err=%v", chRestored, err)
	}
	defer func() { _ = layoutSvc.DeleteLayout(ctx, restored.ID) }()

	t.Log("Phase 5 E2E verified: AED sports matcher -> trimmed XMLTV + XC get_short_epg + Layout Clone & JSON Backup/Restore")
}
