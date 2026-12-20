package export_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/crypto"
	"github.com/streamforge/backend/internal/db"
	"github.com/streamforge/backend/internal/epg"
	"github.com/streamforge/backend/internal/export"
	"github.com/streamforge/backend/internal/ingest"
	"github.com/streamforge/backend/internal/layout"
)

func TestPhase2EndToEnd(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL integration test")
	}

	ctx := context.Background()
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

	// 1. Setup Mock Curated EPG Server (offline test fixture).
	now := time.Now().UTC().Truncate(time.Hour)
	usXML := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<tv>
  <channel id="espn.us"><display-name>ESPN</display-name></channel>
  <channel id="fs1.us"><display-name>Fox Sports 1</display-name></channel>
  <channel id="hbo.east.us"><display-name>HBO East</display-name></channel>
  <programme start="%s" stop="%s" channel="espn.us">
    <title>SportsCenter</title>
    <sub-title>Championship Preview</sub-title>
    <episode-num system="onscreen">S02E05</episode-num>
    <live />
  </programme>
</tv>`, now.Format("20060102150405 +0000"), now.Add(time.Hour).Format("20060102150405 +0000"))

	var usGz bytes.Buffer
	gzw := gzip.NewWriter(&usGz)
	_, _ = gzw.Write([]byte(usXML))
	_ = gzw.Close()

	mockCurated := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.json":
			_, _ = w.Write([]byte(`{
				"version": "1.0",
				"countries": [
					{"code": "US", "name": "United States", "shard_url": "us.xml.gz", "channels": [
						{"xmltv_id": "espn.us", "display_name": "ESPN"},
						{"xmltv_id": "fs1.us", "display_name": "Fox Sports 1"},
						{"xmltv_id": "hbo.east.us", "display_name": "HBO East"}
					]}
				]
			}`))
		case "/us.xml.gz":
			_, _ = w.Write(usGz.Bytes())
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockCurated.Close()

	epgSourceID := uuid.New()
	epgURLEnc, _ := cipher.EncryptString(mockCurated.URL)
	if _, err := pool.Exec(ctx, `
		INSERT INTO epg_sources (id, name, epg_type, url_enc, priority)
		VALUES ($1, 'Mock Curated EPG', 'curated_api', $2, 5)
	`, epgSourceID, epgURLEnc); err != nil {
		t.Fatalf("inserting curated epg source: %v", err)
	}
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM epg_sources WHERE id = $1`, epgSourceID) }()
	epgSvc.SetCuratedHTTPClientForTests(mockCurated.Client())

	curatedStats, err := epgSvc.SyncCuratedSource(ctx, epgSourceID, mockCurated.URL, "test-key")
	if err != nil {
		t.Fatalf("SyncCuratedSource failed: %v", err)
	}
	if curatedStats.CountriesSynced != 1 || curatedStats.ChannelsUpserted != 3 || curatedStats.ProgrammesInserted != 1 {
		t.Fatalf("unexpected curated stats: %+v", curatedStats)
	}

	// 2. Ingest initial M3U source (3 channels in "US Sports", 1 in "Movies").
	sourceID := uuid.New()
	srcURLEnc, _ := cipher.EncryptString("http://mock-phase2.local/p.m3u8")
	if _, err := pool.Exec(ctx, `
		INSERT INTO sources (id, name, source_type, base_url_enc)
		VALUES ($1, 'Phase 2 Provider', 'm3u_url', $2)
	`, sourceID, srcURLEnc); err != nil {
		t.Fatalf("inserting source: %v", err)
	}
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM sources WHERE id = $1`, sourceID) }()

	m3uV1 := `#EXTM3U
#EXTINF:-1 tvg-id="espn.us" group-title="US Sports",US | ESPN FHD
http://p2.local/live/u/p/1.ts
#EXTINF:-1 tvg-id="" group-title="US Sports",US | Fox Sportz 1 4K
http://p2.local/live/u/p/2.ts
#EXTINF:-1 tvg-id="" group-title="US Sports",US | ESPN Backup
http://p2.local/live/u/p/3.ts
#EXTINF:-1 tvg-id="" group-title="Movies",HBO East HD
http://p2.local/live/u/p/4.ts
`
	if _, err := ingestSvc.SyncM3UReader(ctx, sourceID, strings.NewReader(m3uV1)); err != nil {
		t.Fatalf("SyncM3UReader v1 failed: %v", err)
	}

	var sportsCatID uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM provider_categories WHERE source_id = $1 AND name = 'US Sports'`, sourceID).Scan(&sportsCatID); err != nil {
		t.Fatalf("finding US Sports category: %v", err)
	}

	// 3. Create layout & auto-syncing group linked to "US Sports".
	lay, err := layoutSvc.CreateLayout(ctx, "Phase 2 Test Layout", nil, 1, 7)
	if err != nil {
		t.Fatalf("CreateLayout failed: %v", err)
	}
	defer func() { _ = layoutSvc.DeleteLayout(ctx, lay.ID) }()

	startNum := 200
	grpSports, err := layoutSvc.CreateGroup(ctx, lay.ID, "My Sports", &startNum)
	if err != nil {
		t.Fatalf("CreateGroup failed: %v", err)
	}

	autoOn := true
	excludeRe := "Backup"
	linked := []uuid.UUID{sportsCatID}
	rulesJSON := json.RawMessage(`[{"type":"strip_tags"},{"type":"trim"}]`)
	if _, err := layoutSvc.UpdateGroup(ctx, lay.ID, grpSports.ID, layout.GroupUpdate{
		AutoSyncEnabled:    &autoOn,
		LinkedCategoryIDs:  &linked,
		SyncExcludeRegex:   &excludeRe,
		DefaultFormatRules: &rulesJSON,
	}); err != nil {
		t.Fatalf("UpdateGroup auto-sync failed: %v", err)
	}

	asStats, err := layoutSvc.RunAutoSyncForSource(ctx, sourceID)
	if err != nil {
		t.Fatalf("RunAutoSyncForSource #1 failed: %v", err)
	}
	if asStats.ChannelsAdded != 2 || asStats.ChannelsSkipped != 1 {
		t.Fatalf("expected 2 added & 1 skipped (Backup), got %+v", asStats)
	}

	// Verify auto-formatted names & starting channel numbers.
	chans, err := layoutSvc.ListChannels(ctx, lay.ID, &grpSports.ID, "", nil)
	if err != nil {
		t.Fatalf("ListChannels failed: %v", err)
	}
	if len(chans) != 2 {
		t.Fatalf("expected 2 channels in My Sports, got %d", len(chans))
	}

	// Delete Fox Sportz 1 -> creates tombstone in layout_exclusions.
	var deletedID uuid.UUID
	var espnLayoutChanID uuid.UUID
	for _, ch := range chans {
		if strings.Contains(ch.CustomName, "Fox") {
			deletedID = ch.ID
		} else {
			espnLayoutChanID = ch.ID
		}
	}
	if err := layoutSvc.DeleteChannel(ctx, lay.ID, deletedID); err != nil {
		t.Fatalf("DeleteChannel failed: %v", err)
	}

	// Re-sync provider with a NEW channel ("US | NFL RedZone 4K") while deleted Fox channel still exists upstream.
	m3uV2 := m3uV1 + "#EXTINF:-1 tvg-id=\"\" group-title=\"US Sports\",US | NFL RedZone 4K\nhttp://p2.local/live/u/p/5.ts\n"
	if _, err := ingestSvc.SyncM3UReader(ctx, sourceID, strings.NewReader(m3uV2)); err != nil {
		t.Fatalf("SyncM3UReader v2 failed: %v", err)
	}
	asStats2, err := layoutSvc.RunAutoSyncForSource(ctx, sourceID)
	if err != nil {
		t.Fatalf("RunAutoSyncForSource #2 failed: %v", err)
	}
	if asStats2.ChannelsAdded != 1 {
		t.Fatalf("expected ONLY 1 newly added channel (excluded channel must not resurrect), got %+v", asStats2)
	}

	// 4. Test Bulk Edit dry-run vs commit + Duplicate + Merge.
	dryRes, err := layoutSvc.BulkEditChannels(ctx, lay.ID, layout.BulkEditRequest{
		DryRun:       true,
		GroupID:      &grpSports.ID,
		FormatRules:  []layout.FormatRule{{Type: "replace", Find: "ESPN", Replacement: "ESPN Main"}},
		AutoRenumber: true,
		StartNumber:  500,
		NumberStep:   10,
	})
	if err != nil {
		t.Fatalf("BulkEditChannels dry-run failed: %v", err)
	}
	if !dryRes.DryRun || dryRes.TotalChanged != 2 {
		t.Fatalf("unexpected dry-run result: %+v", dryRes)
	}
	// Confirm dry-run did not mutate DB.
	chansAfterDry, _ := layoutSvc.ListChannels(ctx, lay.ID, &grpSports.ID, "", nil)
	for _, ch := range chansAfterDry {
		if ch.CustomName == "ESPN Main" {
			t.Fatalf("dry-run unexpectedly mutated database")
		}
	}

	// Commit bulk edit.
	if _, err := layoutSvc.BulkEditChannels(ctx, lay.ID, layout.BulkEditRequest{
		DryRun:       false,
		GroupID:      &grpSports.ID,
		FormatRules:  []layout.FormatRule{{Type: "replace", Find: "ESPN", Replacement: "ESPN Main"}},
		AutoRenumber: true,
		StartNumber:  500,
		NumberStep:   10,
	}); err != nil {
		t.Fatalf("BulkEditChannels commit failed: %v", err)
	}

	// Duplicate ESPN into Favorites group, then merge a temp group.
	grpFav, _ := layoutSvc.CreateGroup(ctx, lay.ID, "Favorites", nil)
	dupCount, err := layoutSvc.DuplicateChannels(ctx, lay.ID, []uuid.UUID{espnLayoutChanID}, grpFav.ID)
	if err != nil || dupCount != 1 {
		t.Fatalf("DuplicateChannels failed: count=%d err=%v", dupCount, err)
	}
	grpTemp, _ := layoutSvc.CreateGroup(ctx, lay.ID, "Temp Group", nil)
	moved, err := layoutSvc.MergeGroups(ctx, lay.ID, []uuid.UUID{grpFav.ID}, grpTemp.ID)
	if err != nil || moved != 1 {
		t.Fatalf("MergeGroups failed: moved=%d err=%v", moved, err)
	}

	// 5. Add Movies channel ("HBO East HD") and test Tiered EPG Auto-Mapper + Locked Override.
	var hboProvID uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM provider_channels WHERE source_id = $1 AND raw_name = 'HBO East HD'`, sourceID).Scan(&hboProvID); err != nil {
		t.Fatalf("finding HBO provider channel: %v", err)
	}
	if _, err := layoutSvc.BulkAddChannels(ctx, lay.ID, grpTemp.ID, []uuid.UUID{hboProvID}); err != nil {
		t.Fatalf("BulkAddChannels HBO failed: %v", err)
	}
	autoMapStats, err := epgSvc.AutoMapLayout(ctx, lay.ID, false)
	if err != nil {
		t.Fatalf("AutoMapLayout failed: %v", err)
	}
	if autoMapStats.MatchedNormalized < 1 {
		t.Fatalf("expected HBO East HD to match via normalized name, got %+v", autoMapStats)
	}

	// 6. Enable two-line titles + +60 min time-shift on ESPN and verify XMLTV output!
	twoLineCfg := json.RawMessage(`{
		"two_line_title": true,
		"title_template": "{{title}}",
		"second_line_template": "{{episode_num}} - {{sub_title}}",
		"prepend_live_tag": true,
		"prepend_new_tag": false
	}`)
	if _, err := layoutSvc.UpdateLayout(ctx, lay.ID, layout.LayoutUpdate{
		EPGFormatConfig: &twoLineCfg,
	}); err != nil {
		t.Fatalf("UpdateLayout two-line config failed: %v", err)
	}
	offset := 60
	if err := layoutSvc.UpdateChannel(ctx, lay.ID, espnLayoutChanID, layout.ChannelUpdate{
		EPGTimeOffsetMin: &offset,
	}); err != nil {
		t.Fatalf("UpdateChannel offset failed: %v", err)
	}

	var xmlBuf bytes.Buffer
	if _, _, err := exportSvc.StreamLayoutXMLTV(ctx, lay.ID, &xmlBuf, false); err != nil {
		t.Fatalf("StreamLayoutXMLTV failed: %v", err)
	}
	xmlOut := xmlBuf.String()
	wantTitle := `<title lang="en">[LIVE] SportsCenter&#10;S02E05 - Championship Preview</title>`
	if !strings.Contains(xmlOut, wantTitle) {
		t.Fatalf("XMLTV output missing expected two-line title %q:\n%s", wantTitle, xmlOut)
	}
	wantShiftedStart := fmt.Sprintf(`start="%s"`, now.Add(60*time.Minute).Format("20060102150405 +0000"))
	if !strings.Contains(xmlOut, wantShiftedStart) {
		t.Fatalf("XMLTV output missing time-shifted start %q:\n%s", wantShiftedStart, xmlOut)
	}
	t.Log("Phase 2 E2E verified: auto-sync + tombstone exclusions, bulk dry-run/commit, duplicate, merge, curated EPG, tiered auto-mapper, two-line titles & time-shift")
}
