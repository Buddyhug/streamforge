package xc_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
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

// TestLiveFixtureRedirects exercises ingestion, encrypted storage, the live router
// and the actual redirected media. Use only a disposable TEST_DATABASE_URL.
func TestLiveFixtureRedirects(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("set TEST_DATABASE_URL for the live media integration test")
	}
	for _, dep := range []string{"python3", "ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(dep); err != nil {
			t.Skipf("missing %s", dep)
		}
	}
	cleanup, done := context.WithTimeout(context.Background(), 70*time.Second)
	defer done()
	ctx, cancel := context.WithTimeout(cleanup, time.Minute)
	defer cancel()
	encoders, err := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-encoders").Output()
	if err != nil || !strings.Contains(string(encoders), " libx264 ") {
		t.Skip("ffmpeg with libx264 required")
	}
	check := func(step string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s failed (%T)", step, err) // Errors can include URLs.
		}
	}
	cmd := exec.CommandContext(ctx, "python3", "../../../scripts/test_live_fixture.py", "--serve")
	stdout, err := cmd.StdoutPipe()
	check("fixture output", err)
	check("fixture start", cmd.Start())
	defer func() { cancel(); _ = cmd.Wait() }()
	line, err := bufio.NewReader(stdout).ReadString('\n')
	check("fixture startup", err)
	base := strings.TrimSpace(line)
	if !regexp.MustCompile(`^http://127\.0\.0\.1:[1-9][0-9]{0,4}$`).MatchString(base) {
		t.Fatal("expected a loopback fixture")
	}

	pool, err := db.Connect(ctx, dbURL)
	check("database connection", err)
	defer pool.Close()
	check("database migration", db.Migrate(ctx, pool))
	cipher, err := crypto.NewCipher(make([]byte, 32))
	check("cipher", err)
	encrypt := func(s string) []byte {
		b, err := cipher.EncryptString(s)
		check("encrypt", err)
		return b
	}
	source := uuid.New()
	_, err = pool.Exec(ctx, `
		INSERT INTO sources (id, name, source_type, base_url_enc, username_enc, password_enc)
		VALUES ($1, 'Loopback XC', 'xc_api', $2, $3, $4)`, source, encrypt(base), encrypt("demo"), encrypt("demo"))
	check("source insert", err)
	defer pool.Exec(cleanup, "DELETE FROM sources WHERE id = $1", source)
	stats, err := ingest.NewService(pool, cipher).SyncSource(ctx, source)
	check("XC sync", err)
	if stats.ChannelsUpserted != 4 {
		t.Fatal("expected four fixture channels")
	}
	var sealed []byte
	check("saved URL", pool.QueryRow(ctx, `SELECT stream_url_enc FROM provider_channels
		WHERE source_id = $1 AND external_id = '101'`, source).Scan(&sealed))
	saved, err := cipher.DecryptString(sealed)
	check("decrypt saved URL", err)
	if saved != base+"/live/demo/demo/101.ts" {
		t.Fatal("unexpected stored address for generated channel")
	}

	layouts := layout.NewService(pool)
	lay, err := layouts.CreateLayout(ctx, "Fixture "+source.String(), nil, 1, 7)
	check("create layout", err)
	defer layouts.DeleteLayout(cleanup, lay.ID)
	group, err := layouts.CreateGroup(ctx, lay.ID, "Loopback", nil)
	check("create group", err)
	ids := make(map[string]int)
	for _, id := range []string{"101", "102", "103", "104"} {
		var pc uuid.UUID
		check("find channel", pool.QueryRow(ctx, `SELECT id FROM provider_channels
			WHERE source_id = $1 AND external_id = $2`, source, id).Scan(&pc))
		_, err := layouts.BulkAddChannels(ctx, lay.ID, group.ID, []uuid.UUID{pc})
		check("attach channel", err)
		var mapped int
		check("find XC ID", pool.QueryRow(ctx, `SELECT xc_stream_id FROM layout_channels
			WHERE layout_id = $1 AND provider_channel_id = $2`, lay.ID, pc).Scan(&mapped))
		ids[id] = mapped
	}
	accounts := users.NewService(pool, cipher)
	user, err := accounts.CreateUser(ctx, users.CreateUserInput{
		Username: "fixture_" + source.String()[:8], Password: uuid.NewString(), MaxConnections: 1,
	})
	check("create local user", err)
	defer accounts.DeleteUser(cleanup, user.ID)
	check("assign layout", accounts.AssignLayout(ctx, user.ID, users.AssignLayoutInput{
		LayoutID: lay.ID, IsPrimaryXC: true, AllowedVODCats: []string{}, AllowedSeriesCats: []string{},
	}))
	server := xc.NewServer(pool, os.Getenv("TEST_REDIS_URL"), cipher, export.NewService(pool, cipher), "")
	defer server.Close()
	router := chi.NewRouter()
	server.Mount(router)

	const sig = "?sig=fixture%2Bdemo&v=1"
	for _, tc := range []struct{ id, ext, path string }{
		{"101", "ts", "/live/demo/demo/101.ts"},
		{"101", "m3u8", "/live/demo/demo/101.m3u8"},
		{"102", "m3u8", "/signed/102.m3u8" + sig},
		{"104", "ts", "/signed/104.ts" + sig},
		{"102", "ts", ""},
		{"104", "m3u8", ""},
		{"103", "ts", "/live/demo/demo/103.ts"},
	} {
		t.Run(tc.id+"_"+tc.ext, func(t *testing.T) {
			path := fmt.Sprintf("/live/%s/%s/%d.%s", user.XCUsername, user.XCPassword, ids[tc.id], tc.ext)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequestWithContext(ctx, "GET", path, nil))
			target := w.Header().Get("Location")
			if tc.path == "" {
				if w.Code != http.StatusNotAcceptable || target != "" {
					t.Fatalf("expected 406 without redirect, got %d", w.Code)
				}
				return
			}
			if w.Code != http.StatusFound || target != base+tc.path {
				t.Fatalf("expected exact fixture redirect, got HTTP %d", w.Code)
			}
			if tc.id == "103" {
				client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
				req, err := http.NewRequestWithContext(ctx, "GET", target, nil)
				if err != nil {
					t.Fatal("invalid local request")
				}
				resp, err := client.Do(req)
				if err != nil {
					t.Fatal("could not fetch broken feed")
				}
				resp.Body.Close()
				if resp.StatusCode != http.StatusNotFound {
					t.Fatalf("broken feed returned %d", resp.StatusCode)
				}
				return
			}
			format := map[string]string{"ts": "mpegts", "m3u8": "hls"}[tc.ext]
			probe := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-count_frames", "-select_streams", "v:0",
				"-show_entries", "stream=nb_read_frames", "-of", "json", "-f", format, target)
			probe.Env = append(os.Environ(), "no_proxy=127.0.0.1")
			data, err := probe.Output()
			var info struct{ Streams []map[string]string }
			if err != nil || json.Unmarshal(data, &info) != nil || len(info.Streams) != 1 || info.Streams[0]["nb_read_frames"] != "30" {
				t.Fatalf("expected 30 decoded %s frames", format)
			}
		})
	}

	t.Run("direct and relay lineups", func(t *testing.T) {
		// Both modes use the same layout. A cached redirect list must not
		// advertise an HLS-only channel when the account switches to TS relay.
		auth := "?username=" + user.XCUsername + "&password=" + user.XCPassword
		get := func(path string) *httptest.ResponseRecorder {
			t.Helper()
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequestWithContext(ctx, "GET", path, nil))
			if w.Code != http.StatusOK {
				t.Fatalf("lineup request returned HTTP %d", w.Code)
			}
			return w
		}
		for _, proxy := range []bool{false, true} {
			want := 4
			if proxy {
				want = 3
				err := accounts.AssignLayout(ctx, user.ID, users.AssignLayoutInput{
					LayoutID: lay.ID, IsPrimaryXC: true, ProxyStreams: true,
					AllowedVODCats: []string{}, AllowedSeriesCats: []string{},
				})
				if err != nil {
					t.Fatal("could not enable relay for fixture")
				}
			}
			var streams []struct {
				ID   int    `json:"stream_id"`
				Kind string `json:"container_extension"`
			}
			api := get("/player_api.php" + auth + "&action=get_live_streams")
			if json.NewDecoder(api.Body).Decode(&streams) != nil || len(streams) != want {
				t.Fatalf("expected %d XC channels", want)
			}
			for _, stream := range streams {
				kind := "ts"
				if stream.ID == ids["102"] {
					if proxy {
						t.Fatal("relay advertised an HLS-only channel")
					}
					kind = "m3u8"
				}
				if stream.Kind != kind {
					t.Fatal("unexpected XC format hint")
				}
			}
			m3u := get("/get.php" + auth).Body.String()
			if strings.Count(m3u, "#EXTINF:") != want || strings.Contains(m3u, "Fixed HLS") == proxy {
				t.Fatalf("incorrect M3U lineup in proxy mode %t", proxy)
			}
			if proxy && strings.Contains(m3u, base) {
				t.Fatal("relay playlist exposed an upstream address")
			}
		}
	})
}
