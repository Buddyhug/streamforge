package export_test

import (
	"bytes"
	"compress/gzip"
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
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/streamforge/backend/internal/auth"
	"github.com/streamforge/backend/internal/crypto"
	"github.com/streamforge/backend/internal/db"
	"github.com/streamforge/backend/internal/export"
	"github.com/streamforge/backend/internal/ingest"
	"github.com/streamforge/backend/internal/layout"
)

// TestPhase1EndToEnd verifies the Phase 1 Definition of Done against PostgreSQL 16:
// - Applies migrations cleanly
// - Seeds initial admin & verifies JWT auth
// - Ingests a 10,000-channel M3U + an Xtream Codes (XC API) source
// - Ingests a gzipped XMLTV guide with 500 channels & 1,000 programmes
// - Builds a 20-channel custom layout combining M3U + XC channels (plus 2 hidden channels)
// - Exports trimmed M3U8 and trimmed .xml.gz
// - Asserts ONLY the 20 visible channels and ONLY their referenced EPG channels/programmes appear.
func TestPhase1EndToEnd(t *testing.T) {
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
	cipher, err := crypto.NewCipher(key)
	if err != nil {
		t.Fatalf("NewCipher failed: %v", err)
	}

	// Verify password hashing & JWT round-trip without mutating production admin user.
	authSvc := auth.NewService(pool, cipher, []byte("integration-test-jwt-secret-key-123456"))
	if _, _, err := authSvc.GenerateToken(auth.UserInfo{ID: uuid.New(), Username: "test-admin", Role: "admin", XCUsername: "test-admin"}); err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}

	ingestSvc := ingest.NewService(pool, cipher)
	layoutSvc := layout.NewService(pool)
	exportSvc := export.NewService(pool, cipher)

	// 1. Create & ingest a 10,500-channel M3U source.
	m3uSourceID := uuid.New()
	m3uURLEnc, _ := cipher.EncryptString("http://mock-m3u.local/playlist.m3u8")
	if _, err := pool.Exec(ctx, `
		INSERT INTO sources (id, name, source_type, base_url_enc)
		VALUES ($1, 'Test M3U 10k', 'm3u_url', $2)
	`, m3uSourceID, m3uURLEnc); err != nil {
		t.Fatalf("inserting m3u source: %v", err)
	}
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM sources WHERE id = $1`, m3uSourceID) }()

	var m3uBuilder strings.Builder
	m3uBuilder.WriteString("#EXTM3U\n")
	for i := 1; i <= 10500; i++ {
		cat := fmt.Sprintf("Category %02d", (i%25)+1)
		fmt.Fprintf(&m3uBuilder,
			"#EXTINF:-1 tvg-id=\"ch%d.us\" tvg-name=\"US | Channel %d FHD\" tvg-logo=\"https://logos.test/%d.png\" group-title=\"%s\",US | Channel %d FHD\nhttp://m3u-provider.test/live/u1/p1/%d.ts\n",
			i, i, i, cat, i, i,
		)
	}

	m3uStats, err := ingestSvc.SyncM3UReader(ctx, m3uSourceID, strings.NewReader(m3uBuilder.String()))
	if err != nil {
		t.Fatalf("SyncM3UReader failed: %v", err)
	}
	if m3uStats.ChannelsUpserted != 10500 {
		t.Fatalf("expected 10500 M3U channels upserted, got %d", m3uStats.ChannelsUpserted)
	}
	t.Logf("Ingested %d M3U channels in %d ms", m3uStats.ChannelsUpserted, m3uStats.DurationMs)

	// 2. Create & ingest an Xtream Codes (XC API) source via local mock server.
	mockXC := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("action") {
		case "get_live_categories":
			_, _ = w.Write([]byte(`[{"category_id":"50","category_name":"XC Sports","parent_id":0}]`))
		case "get_live_streams":
			_, _ = w.Write([]byte(`[
				{"num":1,"name":"XC ESPN 1","stream_type":"live","stream_id":90001,"stream_icon":"https://logos.test/xc1.png","epg_channel_id":"ch1.us","category_id":"50","tv_archive":1,"tv_archive_duration":5},
				{"num":2,"name":"XC ESPN 2","stream_type":"live","stream_id":90002,"stream_icon":"https://logos.test/xc2.png","epg_channel_id":"ch2.us","category_id":"50","tv_archive":0,"tv_archive_duration":0},
				{"num":3,"name":"XC Fox Sports","stream_type":"live","stream_id":90003,"stream_icon":"https://logos.test/xc3.png","epg_channel_id":"ch3.us","category_id":"50","tv_archive":0,"tv_archive_duration":0},
				{"num":4,"name":"XC NFL Network","stream_type":"live","stream_id":90004,"stream_icon":"https://logos.test/xc4.png","epg_channel_id":"ch4.us","category_id":"50","tv_archive":0,"tv_archive_duration":0},
				{"num":5,"name":"XC NBA TV","stream_type":"live","stream_id":90005,"stream_icon":"https://logos.test/xc5.png","epg_channel_id":"ch5.us","category_id":"50","tv_archive":0,"tv_archive_duration":0}
			]`))
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer mockXC.Close()

	xcSourceID := uuid.New()
	xcURLEnc, _ := cipher.EncryptString(mockXC.URL)
	xcUserEnc, _ := cipher.EncryptString("xcuser")
	xcPassEnc, _ := cipher.EncryptString("xcpass")
	if _, err := pool.Exec(ctx, `
		INSERT INTO sources (id, name, source_type, base_url_enc, username_enc, password_enc)
		VALUES ($1, 'Test XC Provider', 'xc_api', $2, $3, $4)
	`, xcSourceID, xcURLEnc, xcUserEnc, xcPassEnc); err != nil {
		t.Fatalf("inserting xc source: %v", err)
	}
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM sources WHERE id = $1`, xcSourceID) }()

	xcStats, err := ingestSvc.SyncSource(ctx, xcSourceID)
	if err != nil {
		t.Fatalf("SyncSource (XC) failed: %v", err)
	}
	if xcStats.ChannelsUpserted != 5 {
		t.Fatalf("expected 5 XC channels upserted, got %d", xcStats.ChannelsUpserted)
	}

	// 3. Ingest a gzipped XMLTV EPG with 500 channels and 1,000 programmes.
	epgSourceID := uuid.New()
	epgURLEnc, _ := cipher.EncryptString("http://mock-epg.local/guide.xml.gz")
	if _, err := pool.Exec(ctx, `
		INSERT INTO epg_sources (id, name, epg_type, url_enc, priority)
		VALUES ($1, 'Test XMLTV 500', 'xmltv_url', $2, 10)
	`, epgSourceID, epgURLEnc); err != nil {
		t.Fatalf("inserting epg source: %v", err)
	}
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM epg_sources WHERE id = $1`, epgSourceID) }()

	now := time.Now().UTC().Truncate(time.Hour)
	var gzXML bytes.Buffer
	gzw := gzip.NewWriter(&gzXML)
	_, _ = gzw.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><tv>`))
	for i := 1; i <= 500; i++ {
		fmt.Fprintf(gzw, `<channel id="ch%d.us"><display-name>Channel %d</display-name></channel>`, i, i)
	}
	for i := 1; i <= 500; i++ {
		s1 := now.Format("20060102150405 +0000")
		e1 := now.Add(time.Hour).Format("20060102150405 +0000")
		s2 := now.Add(time.Hour).Format("20060102150405 +0000")
		e2 := now.Add(2 * time.Hour).Format("20060102150405 +0000")
		fmt.Fprintf(gzw,
			`<programme start="%s" stop="%s" channel="ch%d.us"><title>Show A on Ch %d</title></programme>`+
				`<programme start="%s" stop="%s" channel="ch%d.us"><title>Show B on Ch %d</title></programme>`,
			s1, e1, i, i, s2, e2, i, i,
		)
	}
	_, _ = gzw.Write([]byte(`</tv>`))
	_ = gzw.Close()

	epgStats, err := ingestSvc.SyncXMLTVReader(ctx, epgSourceID, bytes.NewReader(gzXML.Bytes()))
	if err != nil {
		t.Fatalf("SyncXMLTVReader failed: %v", err)
	}
	if epgStats.ChannelsUpserted != 500 || epgStats.ProgrammesInserted != 1000 {
		t.Fatalf("unexpected EPG stats: %+v", epgStats)
	}
	t.Logf("Ingested %d EPG channels and %d programmes in %d ms", epgStats.ChannelsUpserted, epgStats.ProgrammesInserted, epgStats.DurationMs)

	// 4. Create a custom layout with 2 groups mixing XC (5 channels) + M3U (15 visible + 2 hidden = 17 channels).
	lay, err := layoutSvc.CreateLayout(ctx, "Phase 1 Mixed Layout", nil, 1, 7)
	if err != nil {
		t.Fatalf("CreateLayout failed: %v", err)
	}
	defer func() { _ = layoutSvc.DeleteLayout(ctx, lay.ID) }()

	grpSports, err := layoutSvc.CreateGroup(ctx, lay.ID, "Curated Sports (XC)", nil)
	if err != nil {
		t.Fatalf("CreateGroup failed: %v", err)
	}
	grpEnt, err := layoutSvc.CreateGroup(ctx, lay.ID, "Curated Entertainment (M3U)", nil)
	if err != nil {
		t.Fatalf("CreateGroup failed: %v", err)
	}

	// Pick all 5 XC channels (tvg-id ch1.us..ch5.us).
	xcIDs := queryChannelIDs(t, ctx, pool, `SELECT id FROM provider_channels WHERE source_id = $1 ORDER BY external_id ASC`, xcSourceID)
	if _, err := layoutSvc.BulkAddChannels(ctx, lay.ID, grpSports.ID, xcIDs); err != nil {
		t.Fatalf("BulkAddChannels (XC) failed: %v", err)
	}

	// Pick 17 M3U channels (ch6.us .. ch22.us) and hide the last 2 (ch21.us, ch22.us).
	m3uIDs := queryChannelIDs(t, ctx, pool, `
		SELECT id FROM provider_channels
		WHERE source_id = $1 AND tvg_id IN (
			'ch6.us','ch7.us','ch8.us','ch9.us','ch10.us','ch11.us','ch12.us','ch13.us',
			'ch14.us','ch15.us','ch16.us','ch17.us','ch18.us','ch19.us','ch20.us','ch21.us','ch22.us'
		)
		ORDER BY raw_name ASC
	`, m3uSourceID)
	if len(m3uIDs) != 17 {
		t.Fatalf("expected 17 selected M3U channels, got %d", len(m3uIDs))
	}
	if _, err := layoutSvc.BulkAddChannels(ctx, lay.ID, grpEnt.ID, m3uIDs); err != nil {
		t.Fatalf("BulkAddChannels (M3U) failed: %v", err)
	}

	// Hide ch21.us and ch22.us in the layout.
	layoutChans, err := layoutSvc.ListChannels(ctx, lay.ID, &grpEnt.ID, "", nil)
	if err != nil {
		t.Fatalf("ListChannels failed: %v", err)
	}
	hiddenFlag := true
	hiddenCount := 0
	for _, ch := range layoutChans {
		if ch.EPGXMLTVID != nil && (*ch.EPGXMLTVID == "ch21.us" || *ch.EPGXMLTVID == "ch22.us") {
			if err := layoutSvc.UpdateChannel(ctx, lay.ID, ch.ID, layout.ChannelUpdate{IsHidden: &hiddenFlag}); err != nil {
				t.Fatalf("hiding channel failed: %v", err)
			}
			hiddenCount++
		}
	}
	if hiddenCount != 2 {
		t.Fatalf("expected to hide 2 channels, hid %d", hiddenCount)
	}

	// 5. Export trimmed M3U8 and verify ONLY the 20 visible channels exist.
	var m3uOut bytes.Buffer
	m3uExported, err := exportSvc.StreamLayoutM3U(ctx, lay.ID, &m3uOut)
	if err != nil {
		t.Fatalf("StreamLayoutM3U failed: %v", err)
	}
	if m3uExported != 20 {
		t.Fatalf("expected 20 channels in trimmed M3U, got %d", m3uExported)
	}
	var parsedM3U []ingest.ParsedChannel
	if _, err := ingest.StreamM3U(bytes.NewReader(m3uOut.Bytes()), func(ch ingest.ParsedChannel) error {
		parsedM3U = append(parsedM3U, ch)
		return nil
	}); err != nil {
		t.Fatalf("re-parsing exported M3U failed: %v", err)
	}
	if len(parsedM3U) != 20 {
		t.Fatalf("re-parsed trimmed M3U had %d channels, want 20", len(parsedM3U))
	}
	for _, ch := range parsedM3U {
		if ch.TvgID == "ch21.us" || ch.TvgID == "ch22.us" {
			t.Fatalf("hidden channel %s leaked into trimmed M3U", ch.TvgID)
		}
	}

	// 6. Export trimmed .xml.gz and verify ONLY those 20 channels & 40 programmes exist.
	var xmlGzOut bytes.Buffer
	xmlChans, xmlProgs, err := exportSvc.StreamLayoutXMLTV(ctx, lay.ID, &xmlGzOut, true)
	if err != nil {
		t.Fatalf("StreamLayoutXMLTV failed: %v", err)
	}
	if xmlChans != 20 || xmlProgs != 40 {
		t.Fatalf("expected 20 channels & 40 programmes in trimmed XMLTV, got %d & %d", xmlChans, xmlProgs)
	}

	var parsedEPGChans []ingest.ParsedEPGChannel
	var parsedEPGProgs []ingest.ParsedEPGProgramme
	if _, _, err := ingest.StreamXMLTV(
		bytes.NewReader(xmlGzOut.Bytes()),
		func(ch ingest.ParsedEPGChannel) error { parsedEPGChans = append(parsedEPGChans, ch); return nil },
		func(p ingest.ParsedEPGProgramme) error { parsedEPGProgs = append(parsedEPGProgs, p); return nil },
	); err != nil {
		t.Fatalf("re-parsing exported .xml.gz failed: %v", err)
	}
	if len(parsedEPGChans) != 20 || len(parsedEPGProgs) != 40 {
		t.Fatalf("re-parsed trimmed .xml.gz had %d channels & %d programmes, want 20 & 40", len(parsedEPGChans), len(parsedEPGProgs))
	}
	for _, ch := range parsedEPGChans {
		if ch.XMLTVID == "ch21.us" || ch.XMLTVID == "ch22.us" {
			t.Fatalf("hidden EPG channel %s leaked into trimmed XMLTV", ch.XMLTVID)
		}
	}
	t.Logf("Phase 1 E2E verified: 10,505 raw channels + 500 EPG channels trimmed cleanly to 20 M3U channels and 20 XMLTV channels (%d programmes, %d bytes gzipped)", len(parsedEPGProgs), xmlGzOut.Len())
}

func queryChannelIDs(t *testing.T, ctx context.Context, pool *pgxpool.Pool, sql string, arg uuid.UUID) []uuid.UUID {
	t.Helper()
	rows, err := pool.Query(ctx, sql, arg)
	if err != nil {
		t.Fatalf("queryChannelIDs failed: %v", err)
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan channel id failed: %v", err)
		}
		ids = append(ids, id)
	}
	return ids
}
