package xc_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/crypto"
	"github.com/streamforge/backend/internal/db"
	"github.com/streamforge/backend/internal/export"
	"github.com/streamforge/backend/internal/ingest"
	"github.com/streamforge/backend/internal/layout"
	"github.com/streamforge/backend/internal/users"
	"github.com/streamforge/backend/internal/xc"
)

func TestPhase4XCServerCompliance(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	redisURL := os.Getenv("TEST_REDIS_URL")
	if dbURL == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL XC integration test")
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

	ingestSvc := ingest.NewService(pool, cipher)
	layoutSvc := layout.NewService(pool)
	exportSvc := export.NewService(pool, cipher)
	usersSvc := users.NewService(pool, cipher)

	// Mock upstream XC VOD/Series server & media stream server.
	mockUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/player_api.php" {
			switch r.URL.Query().Get("action") {
			case "get_live_categories":
				_, _ = w.Write([]byte(`[{"category_id":1,"category_name":"Local"}]`))
			case "get_live_streams":
				_, _ = w.Write([]byte(`[{"stream_id":101,"name":"Dual","category_id":"1"}]`))
			case "get_vod_categories":
				_, _ = w.Write([]byte(`[{"category_id":"10","category_name":"Action Movies","parent_id":0},{"category_id":"99","category_name":"Adult","parent_id":0}]`))
			case "get_vod_streams":
				_, _ = w.Write([]byte(`[{"stream_id":701,"name":"Die Hard","category_id":"10"},{"stream_id":702,"name":"Blocked Movie","category_id":"99"}]`))
			case "get_series_categories":
				_, _ = w.Write([]byte(`[{"category_id":"20","category_name":"Sci-Fi Series","parent_id":0},{"category_id":"88","category_name":"Blocked Series","parent_id":0}]`))
			case "get_series":
				_, _ = w.Write([]byte(`[{"series_id":801,"name":"The Expanse","category_id":"20"},{"series_id":802,"name":"Blocked Show","category_id":"88"}]`))
			}
			return
		}
		if strings.HasPrefix(r.URL.Path, "/live/") {
			if strings.HasSuffix(r.URL.Path, ".m3u8") {
				w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
				_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1,\nsegment.ts\n#EXT-X-ENDLIST\n"))
				return
			}
			w.Header().Set("Content-Type", "video/mp2t")
			_, _ = w.Write([]byte("MOCK-TS-STREAM-PAYLOAD"))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer mockUpstream.Close()

	// Create upstream XC source.
	sourceID := uuid.New()
	uEnc, _ := cipher.EncryptString(mockUpstream.URL)
	unEnc, _ := cipher.EncryptString("up_user")
	pwEnc, _ := cipher.EncryptString("up_pass")
	if _, err := pool.Exec(ctx, `
		INSERT INTO sources (id, name, source_type, base_url_enc, username_enc, password_enc)
		VALUES ($1, 'XC Upstream', 'xc_api', $2, $3, $4)
	`, sourceID, uEnc, unEnc, pwEnc); err != nil {
		t.Fatalf("inserting source: %v", err)
	}
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM sources WHERE id = $1`, sourceID) }()

	epgTag := "xc.espn." + uuid.New().String()[:6] + ".us"
	m3u := fmt.Sprintf("#EXTM3U\n#EXTINF:-1 tvg-id=\"%s\" group-title=\"Sports\",ESPN HD\n%s/live/up_user/up_pass/5001.ts\n", epgTag, mockUpstream.URL)
	if _, err := ingestSvc.SyncM3UReader(ctx, sourceID, strings.NewReader(m3u)); err != nil {
		t.Fatalf("SyncM3UReader failed: %v", err)
	}

	// Create EPG channel & programme for get_short_epg.
	epgSourceID := uuid.New()
	epgURLEnc, _ := cipher.EncryptString("http://mock.local/e.xml")
	_, _ = pool.Exec(ctx, `INSERT INTO epg_sources (id, name, epg_type, url_enc) VALUES ($1, 'XC Test EPG', 'xmltv_url', $2)`, epgSourceID, epgURLEnc)
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM epg_sources WHERE id = $1`, epgSourceID) }()

	now := time.Now().UTC().Truncate(time.Hour)
	xmlData := fmt.Sprintf(`<?xml version="1.0"?><tv><channel id="%s"><display-name>ESPN</display-name></channel><programme start="%s" stop="%s" channel="%s"><title>NFL Live</title><desc>Game analysis</desc></programme></tv>`,
		epgTag, now.Format("20060102150405 +0000"), now.Add(2*time.Hour).Format("20060102150405 +0000"), epgTag)
	if _, err := ingestSvc.SyncXMLTVReader(ctx, epgSourceID, strings.NewReader(xmlData)); err != nil {
		t.Fatalf("SyncXMLTVReader failed: %v", err)
	}

	// Create layout + group + channel.
	lay, _ := layoutSvc.CreateLayout(ctx, "XC Test Layout", nil, 1, 7)
	defer func() { _ = layoutSvc.DeleteLayout(ctx, lay.ID) }()
	grp, _ := layoutSvc.CreateGroup(ctx, lay.ID, "US Sports", nil)

	var provChID uuid.UUID
	_ = pool.QueryRow(ctx, `SELECT id FROM provider_channels WHERE source_id = $1 LIMIT 1`, sourceID).Scan(&provChID)
	_, _ = layoutSvc.BulkAddChannels(ctx, lay.ID, grp.ID, []uuid.UUID{provChID})

	// Create XC user with allowed_vod_cats=["10"] and allowed_series_cats=["20"].
	suf := uuid.New().String()[:6]
	u, err := usersSvc.CreateUser(ctx, users.CreateUserInput{
		Username:       "xc_client_" + suf,
		Password:       "loginpass",
		Role:           "user",
		XCUsername:     "xcu_" + suf,
		XCPassword:     "xcp_" + suf,
		MaxConnections: 2,
	})
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}
	defer func() { _ = usersSvc.DeleteUser(ctx, u.ID) }()

	if err := usersSvc.AssignLayout(ctx, u.ID, users.AssignLayoutInput{
		LayoutID:          lay.ID,
		IsPrimaryXC:       true,
		VODSourceID:       &sourceID,
		AllowedVODCats:    []string{"10"},
		AllowedSeriesCats: []string{"20"},
		ProxyStreams:      false,
	}); err != nil {
		t.Fatalf("AssignLayout failed: %v", err)
	}
	_ = usersSvc.UpsertSourceCredential(ctx, u.ID, sourceID, "dedicated_u", "dedicated_p")

	// Mount XC server on httptest.
	xcSrv := xc.NewServer(pool, redisURL, cipher, exportSvc, "https://xc.example.com")
	defer xcSrv.Close()
	r := chi.NewRouter()
	xcSrv.Mount(r)
	ts := httptest.NewServer(r)
	defer ts.Close()

	clientNoRedirect := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	// 1. Auth endpoint
	resp, err := http.Get(fmt.Sprintf("%s/player_api.php?username=%s&password=%s", ts.URL, u.XCUsername, u.XCPassword))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("player_api auth failed: %v", err)
	}
	var authBody map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&authBody)
	resp.Body.Close()
	ui := authBody["user_info"].(map[string]any)
	if int(ui["auth"].(float64)) != 1 || ui["status"] != "Active" {
		t.Fatalf("unexpected user_info: %+v", ui)
	}

	// 2. get_live_categories
	resp, _ = http.Get(fmt.Sprintf("%s/player_api.php?username=%s&password=%s&action=get_live_categories", ts.URL, u.XCUsername, u.XCPassword))
	var cats []map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&cats)
	resp.Body.Close()
	if len(cats) != 1 || cats[0]["category_name"] != "US Sports" {
		t.Fatalf("unexpected live categories: %+v", cats)
	}
	if _, isStr := cats[0]["category_id"].(string); !isStr {
		t.Fatalf("category_id MUST be JSON string, got %T", cats[0]["category_id"])
	}

	// 3. get_live_streams (strict JSON type check!)
	resp, _ = http.Get(fmt.Sprintf("%s/player_api.php?username=%s&password=%s&action=get_live_streams", ts.URL, u.XCUsername, u.XCPassword))
	rawStreams, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	dec := json.NewDecoder(bytes.NewReader(rawStreams))
	dec.UseNumber()
	var streams []map[string]any
	_ = dec.Decode(&streams)
	if len(streams) != 1 {
		t.Fatalf("expected 1 live stream, got %d: %s", len(streams), string(rawStreams))
	}
	streamIDNum, ok1 := streams[0]["stream_id"].(json.Number)
	_, ok2 := streams[0]["num"].(json.Number)
	_, ok3 := streams[0]["category_id"].(string)
	if !ok1 || !ok2 || !ok3 {
		t.Fatalf("XC JSON type quirk violated (stream_id & num must be int, category_id must be string): %s", string(rawStreams))
	}

	if streams[0]["container_extension"] != "ts" {
		t.Fatal("fixed TS channel needs an accurate format hint")
	}

	// 4. get_short_epg (Base64 title & description check)
	resp, _ = http.Get(fmt.Sprintf("%s/player_api.php?username=%s&password=%s&action=get_short_epg&stream_id=%s", ts.URL, u.XCUsername, u.XCPassword, streamIDNum.String()))
	var epgBody struct {
		Listings []struct {
			Title       string `json:"title"`
			Description string `json:"description"`
		} `json:"epg_listings"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&epgBody)
	resp.Body.Close()
	if len(epgBody.Listings) != 1 {
		t.Fatalf("expected 1 short EPG listing, got %d", len(epgBody.Listings))
	}
	decTitle, _ := base64.StdEncoding.DecodeString(epgBody.Listings[0].Title)
	decDesc, _ := base64.StdEncoding.DecodeString(epgBody.Listings[0].Description)
	if string(decTitle) != "NFL Live" || string(decDesc) != "Game analysis" {
		t.Fatalf("Base64 EPG mismatch: title=%q desc=%q", string(decTitle), string(decDesc))
	}

	// 5. Stream playback 302 Redirect with swapped per-user credentials!
	resp, err = clientNoRedirect.Get(fmt.Sprintf("%s/live/%s/%s/%s.ts", ts.URL, u.XCUsername, u.XCPassword, streamIDNum.String()))
	if err != nil || resp.StatusCode != http.StatusFound {
		t.Fatalf("expected HTTP 302 Found for /live/..., got status=%d err=%v", resp.StatusCode, err)
	}
	loc := resp.Header.Get("Location")
	resp.Body.Close()
	if !strings.Contains(loc, "/live/dedicated_u/dedicated_p/5001.ts") {
		t.Fatalf("expected 302 Location with user-swapped credentials, got %q", loc)
	}

	// An M3U URL that looks like an XC path is still a fixed URL.
	livePrefix := fmt.Sprintf("%s/live/%s/%s/", ts.URL, u.XCUsername, u.XCPassword)
	checkLive := func(t *testing.T, file string, status int, location string) {
		t.Helper()
		response, err := clientNoRedirect.Get(livePrefix + file)
		if err != nil {
			t.Fatal("failed to query the local test server")
		}
		defer response.Body.Close()
		if response.StatusCode != status || response.Header.Get("Location") != location {
			t.Fatalf("%s: unexpected status %d or redirect destination", file, response.StatusCode)
		}
	}
	checkLive(t, streamIDNum.String()+".m3u8", http.StatusNotAcceptable, "")
	checkLive(t, streamIDNum.String()+".mp4", http.StatusNotAcceptable, "")

	// 6. VOD & Series passthrough respecting allowed_vod_cats & allowed_series_cats!
	resp, _ = http.Get(fmt.Sprintf("%s/player_api.php?username=%s&password=%s&action=get_vod_streams", ts.URL, u.XCUsername, u.XCPassword))
	var vods []map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&vods)
	resp.Body.Close()
	if len(vods) != 1 || vods[0]["name"] != "Die Hard" {
		t.Fatalf("expected only allowed VOD cat 10 (Die Hard), got %+v", vods)
	}

	resp, _ = http.Get(fmt.Sprintf("%s/player_api.php?username=%s&password=%s&action=get_series", ts.URL, u.XCUsername, u.XCPassword))
	var series []map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&series)
	resp.Body.Close()
	if len(series) != 1 || series[0]["name"] != "The Expanse" {
		t.Fatalf("expected only allowed Series cat 20 (The Expanse), got %+v", series)
	}

	// 7. Movie redirect (/movie/...)
	resp, _ = clientNoRedirect.Get(fmt.Sprintf("%s/movie/%s/%s/701.mp4", ts.URL, u.XCUsername, u.XCPassword))
	if resp.StatusCode != http.StatusFound || !strings.Contains(resp.Header.Get("Location"), "/movie/dedicated_u/dedicated_p/701.mp4") {
		t.Fatalf("unexpected /movie/ redirect: status=%d loc=%q", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp.Body.Close()

	// 8. xmltv.php with gzip & get.php
	reqGzip, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/xmltv.php?username=%s&password=%s", ts.URL, u.XCUsername, u.XCPassword), nil)
	reqGzip.Header.Set("Accept-Encoding", "gzip")
	resp, err = clientNoRedirect.Do(reqGzip)
	if err != nil || resp.StatusCode != 200 || resp.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("xmltv.php gzip failed: status=%d ce=%q err=%v", resp.StatusCode, resp.Header.Get("Content-Encoding"), err)
	}
	gzr, err := gzip.NewReader(resp.Body)
	if err != nil {
		t.Fatalf("gzip reader failed: %v", err)
	}
	xmlBytes, _ := io.ReadAll(gzr)
	_ = gzr.Close()
	resp.Body.Close()
	if !strings.Contains(string(xmlBytes), "NFL Live") {
		t.Fatalf("xmltv.php missing programme:\n%s", string(xmlBytes))
	}

	// 9. Proxy mode test
	_ = usersSvc.AssignLayout(ctx, u.ID, users.AssignLayoutInput{
		LayoutID:     lay.ID,
		IsPrimaryXC:  true,
		ProxyStreams: true,
	})
	resp, err = clientNoRedirect.Get(fmt.Sprintf("%s/live/%s/%s/%s.ts", ts.URL, u.XCUsername, u.XCPassword, streamIDNum.String()))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("proxy mode failed: status=%d err=%v", resp.StatusCode, err)
	}
	streamBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(streamBytes) != "MOCK-TS-STREAM-PAYLOAD" {
		t.Fatalf("unexpected proxied payload: %q", string(streamBytes))
	}

	// 10. Proxy-mode M3U must reference StreamForge's local proxy rather than
	// leaking the decrypted upstream provider URL into the playlist.
	resp, err = clientNoRedirect.Get(fmt.Sprintf("%s/get.php?username=%s&password=%s&type=m3u_plus&output=ts", ts.URL, u.XCUsername, u.XCPassword))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("proxy-mode get.php failed: status=%d err=%v", resp.StatusCode, err)
	}
	m3uBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	m3uOutput := string(m3uBytes)
	if !strings.Contains(m3uOutput, fmt.Sprintf("https://xc.example.com/live/%s/%s/%s.ts", u.XCUsername, u.XCPassword, streamIDNum.String())) {
		t.Fatalf("proxy-mode M3U missing local proxy URL:\n%s", m3uOutput)
	}
	if strings.Contains(m3uOutput, mockUpstream.URL) || strings.Contains(m3uOutput, "up_user") || strings.Contains(m3uOutput, "up_pass") {
		t.Fatalf("proxy-mode M3U leaked upstream provider URL or credentials:\n%s", m3uOutput)
	}
	checkLive(t, streamIDNum.String()+".m3u8", http.StatusNotAcceptable, "")

	// Reuse the mock XC account after all checks for the original M3U row.
	// The importer builds a TS path and records that its suffix is selectable.
	if _, err := ingestSvc.SyncSource(ctx, sourceID); err != nil {
		t.Fatal("mock XC source sync failed")
	}
	var generated uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM provider_channels WHERE source_id=$1
		AND external_id='101' AND live_url_kind='xc'`, sourceID).Scan(&generated); err != nil {
		t.Fatal("missing generated XC channel")
	}
	if _, err := layoutSvc.BulkAddChannels(ctx, lay.ID, grp.ID, []uuid.UUID{generated}); err != nil {
		t.Fatal(err)
	}
	var mapped int
	if err := pool.QueryRow(ctx, `SELECT xc_stream_id FROM layout_channels
		WHERE layout_id=$1 AND provider_channel_id=$2`, lay.ID, generated).Scan(&mapped); err != nil {
		t.Fatal(err)
	}
	channel := fmt.Sprint(mapped)
	checkLive(t, channel+".m3u8", http.StatusNotAcceptable, "") // TS-only proxy
	if err := usersSvc.AssignLayout(ctx, u.ID, users.AssignLayoutInput{
		LayoutID: lay.ID, IsPrimaryXC: true, AllowedVODCats: []string{}, AllowedSeriesCats: []string{},
	}); err != nil {
		t.Fatal(err)
	}
	origin := mockUpstream.URL + "/live/dedicated_u/dedicated_p/101"
	checkLive(t, channel, http.StatusFound, origin+".ts")
	for ext, mime := range map[string]string{".ts": "video/mp2t", ".m3u8": "application/vnd.apple.mpegurl"} {
		checkLive(t, channel+ext, http.StatusFound, origin+ext)
		res, err := ts.Client().Get(livePrefix + channel + ext)
		if err != nil {
			t.Fatal("failed to follow redirect")
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != mime {
			t.Fatalf("wrong content for %s", ext)
		}
	}
	t.Run("compatible backup for fixed TS primary", func(t *testing.T) {
		if _, err := pool.Exec(ctx, `UPDATE layout_channels SET backup_channel_ids=ARRAY[$1::uuid]
			WHERE layout_id=$2 AND provider_channel_id=$3`, generated, lay.ID, provChID); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `UPDATE provider_channels SET is_active=TRUE, health_status='offline'
			WHERE id=$1`, provChID); err != nil {
			t.Fatal(err)
		}
		checkLive(t, streamIDNum.String()+".m3u8", http.StatusFound, origin+".m3u8")
		checkLive(t, streamIDNum.String()+".ts", http.StatusFound, origin+".ts")
		if _, err := pool.Exec(ctx, `UPDATE provider_channels SET health_status='offline' WHERE id=$1`, generated); err != nil {
			t.Fatal(err)
		}
		checkLive(t, streamIDNum.String()+".m3u8", http.StatusNotAcceptable, "")
	})
	t.Log("Phase 4 XC Server compliance verified: auth, live cats/streams JSON types, Base64 EPG, 302 redirect, proxy mode, VOD/Series filtering, get.php, xmltv.php")
}
