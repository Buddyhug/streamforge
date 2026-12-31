package ingest

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/crypto"
	"github.com/streamforge/backend/internal/db"
)

func refreshTestService(t *testing.T) (context.Context, *Service) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run the PostgreSQL refresh test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	pool, err := db.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	cipher, err := crypto.NewCipher(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	return ctx, NewService(pool, cipher)
}

func TestRefreshPreservesLineup(t *testing.T) {
	ctx, svc := refreshTestService(t)
	id := uuid.New()
	_, err := svc.pool.Exec(ctx, `
		INSERT INTO sources (id, name, source_type, base_url_enc)
		VALUES ($1, 'refresh fixture', 'm3u_file', $2)
	`, id, []byte("fixture"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := svc.pool.Exec(ctx, "DELETE FROM sources WHERE id = $1", id); err != nil {
			t.Error(err)
		}
	})

	const first = "#EXTM3U\n#EXTINF:-1,First\nhttps://example.invalid/1.ts\n"
	const both = first + "#EXTINF:-1,Second\nhttps://example.invalid/2.ts\n"
	check := func(wantActive bool) uuid.UUID {
		t.Helper()
		var second uuid.UUID
		var active bool
		err := svc.pool.QueryRow(ctx, `
			SELECT id, is_active FROM provider_channels WHERE source_id = $1 AND raw_name = 'Second'
		`, id).Scan(&second, &active)
		if err != nil || active != wantActive {
			t.Fatalf("second channel: active %v, want %v, error %v", active, wantActive, err)
		}
		return second
	}
	if _, err := svc.SyncM3UReader(ctx, id, strings.NewReader(both)); err != nil {
		t.Fatal(err)
	}
	original := check(true)
	for _, input := range []string{"#EXTM3U\n", "<html>Temporarily unavailable</html>", first + "#EXTINF:-1,Missing URL"} {
		if _, err := svc.SyncM3UReader(ctx, id, strings.NewReader(input)); err == nil {
			t.Fatal("accepted empty or truncated provider snapshot")
		}
		check(true)
	}
	stats, err := svc.SyncM3UReader(ctx, id, strings.NewReader(first))
	if err != nil || stats.ChannelsDeactivated != 1 {
		t.Fatalf("valid one-channel refresh: %+v, error %v", stats, err)
	}
	check(false)
	if _, err := svc.SyncM3UReader(ctx, id, strings.NewReader(both)); err != nil {
		t.Fatal(err)
	}
	if check(true) != original {
		t.Fatal("restored channel lost its stable identity")
	}
}

func TestRefreshPreservesMissingGuideChannel(t *testing.T) {
	ctx, svc := refreshTestService(t)
	id := uuid.New()
	_, err := svc.pool.Exec(ctx, `
		INSERT INTO epg_sources (id, name, epg_type, url_enc)
		VALUES ($1, 'refresh fixture', 'xmltv_url', $2)
	`, id, []byte("fixture"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := svc.pool.Exec(ctx, "DELETE FROM epg_sources WHERE id = $1", id); err != nil {
			t.Error(err)
		}
	})

	const a = `<programme start="20990101120000 +0000" channel="a"><title>Original</title></programme>`
	const b = `<programme start="20990101120000 +0000" channel="b"><title>Keep</title></programme>`
	const updated = `<programme start="20990101120000 +0000" channel="a"><title>Updated</title></programme>`
	syncGuide := func(body string) error {
		_, err := svc.SyncXMLTVReader(ctx, id, strings.NewReader(body))
		return err
	}
	check := func(want string) {
		t.Helper()
		var titles string
		err := svc.pool.QueryRow(ctx, `
			SELECT string_agg(p.title, ',' ORDER BY c.xmltv_id)
			FROM epg_programmes p JOIN epg_channels c ON p.epg_channel_id = c.id
			WHERE c.epg_source_id = $1
		`, id).Scan(&titles)
		if err != nil || titles != want {
			t.Fatalf("guide titles %q, want %q, error %v", titles, want, err)
		}
	}
	if err := syncGuide("<tv>" + a + b + "</tv>"); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"<tv/>", `<tv><channel id="a"/></tv>`, "<tv>" + updated + "<programme"} {
		if err := syncGuide(body); err == nil {
			t.Fatal("accepted empty or malformed guide")
		}
		check("Original,Keep")
	}
	if err := syncGuide("<tv>" + updated + "</tv>"); err != nil {
		t.Fatal(err)
	}
	check("Updated,Keep")
	if err := syncGuide("<tv>" + a + b + "</tv>"); err != nil {
		t.Fatal(err)
	}
	check("Original,Keep")

	// A malformed tail must roll back even after the first COPY has run.
	// A valid second batch for the same channel must keep the first batch.
	var guide strings.Builder
	guide.WriteString("<tv>")
	start := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i <= batchSize; i++ {
		fmt.Fprintf(&guide, `<programme start="%s" channel="a"><title>New</title></programme>`,
			start.Add(time.Duration(i)*time.Hour).Format("20060102150405 -0700"))
	}
	if err := syncGuide(guide.String() + "<programme"); err == nil {
		t.Fatal("accepted a malformed second batch")
	}
	check("Original,Keep")
	if err := syncGuide(guide.String() + "</tv>"); err != nil {
		t.Fatal(err)
	}
	check(strings.Repeat("New,", batchSize+1) + "Keep")
}
