package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/streamforge/backend/internal/auth"
	"github.com/streamforge/backend/internal/crypto"
	"github.com/streamforge/backend/internal/db"
	"github.com/streamforge/backend/internal/export"
	"github.com/streamforge/backend/internal/metadata"
	"github.com/streamforge/backend/internal/subtitles"
	"github.com/streamforge/backend/internal/xc"
)

func TestPhase12ContentMetadataHub(t *testing.T) {
	// 1. Unit check: dirty IPTV title parser
	p1 := metadata.ParseTitle("EN | Inception (2010) 4K UHD HEVC", "movie")
	if p1.CleanTitle != "Inception" || p1.Year != 2010 || p1.NormalizedTitle != "inception" {
		t.Fatalf("unexpected ParseTitle movie result: %+v", p1)
	}
	p2 := metadata.ParseTitle("US: Breaking Bad S02E05 1080p WEB-DL.mkv", "auto")
	if p2.CleanTitle != "Breaking Bad" || p2.Season != 2 || p2.Episode != 5 || p2.MediaType != "series" {
		t.Fatalf("unexpected ParseTitle series result: %+v", p2)
	}

	// 2. Unit check: XMLTV IMDb star-rating serialization
	var xmlBuf bytes.Buffer
	now := time.Now().UTC().Truncate(time.Minute)
	if err := export.WriteXMLTVProgramme(&xmlBuf, export.XMLTVProgrammeRow{
		ChannelXMLTVID: "hbo.us",
		StartTime:      now,
		StopTime:       now.Add(2 * time.Hour),
		Title:          "Inception",
		Rating:         "IMDb 8.8/10",
		IconURL:        "https://image.tmdb.org/t/p/w500/inception.jpg",
	}, export.EPGFormatConfig{}); err != nil {
		t.Fatalf("WriteXMLTVProgramme failed: %v", err)
	}
	if !strings.Contains(xmlBuf.String(), `<star-rating system="IMDb"><value>8.8/10</value></star-rating>`) {
		t.Fatalf("expected IMDb <star-rating> in XMLTV output, got:\n%s", xmlBuf.String())
	}

	// 3. Full DB + HTTP integration test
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
		t.Fatalf("crypto.NewCipher failed: %v", err)
	}

	// Mock external metadata providers (TMDB, OMDb, IMDb gzipped TSV dataset, OpenSubtitles)
	var gotOpenSubIMDbID string
	mockProviders := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/imdb/title.ratings.tsv.gz":
			w.Header().Set("Content-Type", "application/gzip")
			gz := gzip.NewWriter(w)
			_, _ = gz.Write([]byte("tconst\taverageRating\tnumVotes\n"))
			_, _ = gz.Write([]byte("tt1375666\t8.8\t2550000\n"))
			_, _ = gz.Write([]byte("tt0000001\t4.1\t1200\n"))
			_, _ = gz.Write([]byte("tt9999999\t9.9\t10\n")) // filtered out by minVotes=500
			_ = gz.Close()

		case r.URL.Path == "/tmdb/search/movie":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{
						"id":            27205,
						"title":         "Inception",
						"overview":      "A thief who steals corporate secrets through dream-sharing technology.",
						"poster_path":   "/inception_poster.jpg",
						"backdrop_path": "/inception_bg.jpg",
						"release_date":  "2010-07-16",
						"vote_average":  8.4,
					},
				},
			})

		case r.URL.Path == "/tmdb/movie/27205":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"imdb_id": "tt1375666",
				"runtime": 148,
				"genres":  []map[string]string{{"name": "Action"}, {"name": "Sci-Fi"}},
				"credits": map[string]any{
					"cast": []map[string]string{{"name": "Leonardo DiCaprio"}, {"name": "Joseph Gordon-Levitt"}},
					"crew": []map[string]string{{"name": "Christopher Nolan", "job": "Director"}},
				},
				"videos": map[string]any{
					"results": []map[string]string{{"site": "YouTube", "type": "Trailer", "key": "YoHD9XEInc0"}},
				},
			})

		case r.URL.Path == "/omdb/":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Response":   "True",
				"Title":      "Inception",
				"Year":       "2010",
				"Rated":      "PG-13",
				"imdbID":     "tt1375666",
				"imdbRating": "8.8",
				"imdbVotes":  "2,550,000",
				"Ratings": []map[string]string{
					{"Source": "Rotten Tomatoes", "Value": "87%"},
					{"Source": "Metacritic", "Value": "74/100"},
				},
			})

		case r.URL.Path == "/opensub/subtitles":
			gotOpenSubIMDbID = r.URL.Query().Get("imdb_id")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"attributes": map[string]any{
							"language":       "en",
							"download_count": 50000,
							"ratings":        9.5,
							"release":        "Inception.2010.1080p.BluRay",
							"files":          []map[string]any{{"file_id": 777, "file_name": "inception.srt"}},
						},
					},
				},
			})

		case r.URL.Path == "/xc-upstream/player_api.php":
			switch r.URL.Query().Get("action") {
			case "get_vod_categories":
				_ = json.NewEncoder(w).Encode([]map[string]any{
					{"category_id": "10", "category_name": "Movies", "parent_id": 0},
				})
			case "get_vod_streams":
				_ = json.NewEncoder(w).Encode([]map[string]any{
					{"num": 1, "name": "EN | Inception (2010) 4K", "stream_id": 501, "category_id": "10", "stream_icon": ""},
					{"num": 2, "name": "Unrated Random Clip", "stream_id": 502, "category_id": "10", "stream_icon": ""},
				})
			case "get_vod_info":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"info":       map[string]any{"name": "EN | Inception (2010) 4K"},
					"movie_data": map[string]any{"stream_id": 501, "name": "EN | Inception (2010) 4K"},
				})
			}

		default:
			http.NotFound(w, r)
		}
	}))
	defer mockProviders.Close()

	// Clean any prior test row for inception
	_, _ = pool.Exec(ctx, `DELETE FROM media_metadata WHERE normalized_title = 'inception'`)
	_, _ = pool.Exec(ctx, `DELETE FROM imdb_ratings WHERE tconst IN ('tt1375666', 'tt0000001')`)

	metaSvc := metadata.NewService(pool, cipher)
	metaSvc.SetBaseURLs(
		mockProviders.URL+"/tmdb",
		mockProviders.URL+"/omdb",
		mockProviders.URL+"/tvmaze",
		mockProviders.URL+"/itunes",
		mockProviders.URL+"/imdb/title.ratings.tsv.gz",
	)
	metaSvc.SetHTTPClientForTests(mockProviders.Client())

	// Save mock TMDB & OMDb keys (and restore empty after test)
	tmdbKey := "mock-tmdb-key"
	omdbKey := "mock-omdb-key"
	enable := true
	if _, err := metaSvc.UpdateSettings(ctx, metadata.UpdateSettingsInput{
		TMDBAPIKey:             &tmdbKey,
		OMDbAPIKey:             &omdbKey,
		EnableIMDbDataset:      &enable,
		EnableXCEnrichment:     &enable,
		EnableSmartCollections: &enable,
		EnableSubtitleIDMatch:  &enable,
	}); err != nil {
		t.Fatalf("UpdateSettings failed: %v", err)
	}
	defer func() {
		empty := ""
		_, _ = metaSvc.UpdateSettings(ctx, metadata.UpdateSettingsInput{TMDBAPIKey: &empty, OMDbAPIKey: &empty})
		_, _ = pool.Exec(ctx, `DELETE FROM media_metadata WHERE normalized_title = 'inception'`)
	}()

	// 4. Sync streaming IMDb ratings TSV
	syncStats, err := metaSvc.SyncIMDbRatingsDataset(ctx, 500)
	if err != nil {
		t.Fatalf("SyncIMDbRatingsDataset failed: %v", err)
	}
	if syncStats.RowsImported != 2 {
		t.Fatalf("expected 2 IMDb rows imported (>=500 votes), got %+v", syncStats)
	}

	// 5. Lookup dirty title -> TMDB + local IMDb dataset + OMDb
	meta, _, err := metaSvc.Lookup(ctx, "EN | Inception (2010) 4K", "movie", 0, true)
	if err != nil {
		t.Fatalf("Lookup failed: %v", err)
	}
	if meta.IMDbID != "tt1375666" || meta.TMDBID != 27205 || meta.IMDbRating != 8.8 || meta.RottenTomatoes != "87%" || meta.Director != "Christopher Nolan" {
		t.Fatalf("unexpected enriched metadata: %+v", meta)
	}

	// 6. Verify Subtitles Studio auto-resolves IMDb ID via Metadata Hub
	subSvc := subtitles.NewService(pool, cipher, t.TempDir(), nil)
	subSvc.SetProviderBaseURLs(mockProviders.URL+"/opensub", mockProviders.URL+"/subdl")
	subSvc.SetHTTPClientForTests(mockProviders.Client())
	subSvc.SetMediaIDResolver(metaSvc)
	subKey := "mock-opensub-key"
	if _, err := subSvc.UpdateSettings(ctx, subtitles.UpdateSettingsInput{
		Provider:         "opensubtitles",
		APIKey:           &subKey,
		DefaultLanguages: []string{"en"},
		AutoInjectHLS:    true,
	}); err != nil {
		t.Fatalf("subSvc.UpdateSettings failed: %v", err)
	}
	defer func() {
		empty := ""
		_, _ = subSvc.UpdateSettings(ctx, subtitles.UpdateSettingsInput{
			Provider:         "opensubtitles",
			APIKey:           &empty,
			DefaultLanguages: []string{"en"},
			AutoInjectHLS:    true,
		})
	}()

	_, parsedSub, hits, err := subSvc.SearchExternal(ctx, subtitles.SearchRequest{Query: "Inception (2010)"})
	if err != nil {
		t.Fatalf("SearchExternal failed: %v", err)
	}
	if parsedSub.IMDbID != "tt1375666" || gotOpenSubIMDbID != "1375666" || len(hits) != 1 {
		t.Fatalf("expected exact IMDb ID resolution for OpenSubtitles, got parsed=%+v query_imdb_id=%q hits=%d", parsedSub, gotOpenSubIMDbID, len(hits))
	}

	// 7. Verify XC Server VOD enrichment + Smart Collections (★ IMDb 7.5+ Top Rated)
	authSvc := auth.NewService(pool, cipher, []byte("test-jwt-secret"))
	_ = authSvc
	exportSvc := export.NewService(pool, cipher)
	xcSrv := xc.NewServer(pool, "redis://redis:6379/4", cipher, exportSvc, "http://localhost:8080")
	xcSrv.SetMetadataService(metaSvc)
	defer xcSrv.Close()

	// Create temporary XC source + user + layout for end-to-end XC VOD test
	var srcID, userID, layoutID string
	baseEnc, _ := cipher.EncryptString(mockProviders.URL + "/xc-upstream")
	uEnc, _ := cipher.EncryptString("upuser")
	pEnc, _ := cipher.EncryptString("uppass")
	xcPassEnc, _ := cipher.EncryptString("p12testpass")
	if err := pool.QueryRow(ctx, `
		INSERT INTO sources (name, source_type, base_url_enc, username_enc, password_enc)
		VALUES ('Phase12 Mock XC', 'xc_api', $1, $2, $3) RETURNING id::text
	`, baseEnc, uEnc, pEnc).Scan(&srcID); err != nil {
		t.Fatalf("insert test source: %v", err)
	}
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM sources WHERE id = $1`, srcID) }()

	if err := pool.QueryRow(ctx, `
		INSERT INTO users (username, password_hash, role, xc_username, xc_password_enc)
		VALUES ('p12_meta_user', 'notused', 'user', 'p12_xc_meta', $1) RETURNING id::text
	`, xcPassEnc).Scan(&userID); err != nil {
		t.Fatalf("insert test user: %v", err)
	}
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID) }()

	if err := pool.QueryRow(ctx, `INSERT INTO layouts (name) VALUES ('Phase12 Layout') RETURNING id::text`).Scan(&layoutID); err != nil {
		t.Fatalf("insert test layout: %v", err)
	}
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM layouts WHERE id = $1`, layoutID) }()

	if _, err := pool.Exec(ctx, `
		INSERT INTO user_layouts (user_id, layout_id, is_primary_xc, vod_source_id)
		VALUES ($1, $2, TRUE, $3)
	`, userID, layoutID, srcID); err != nil {
		t.Fatalf("insert user_layout: %v", err)
	}

	apiSrv := NewServer(pool, cipher, authSvc, nil, nil, nil, nil, nil, exportSvc, nil, nil, nil, xcSrv, t.TempDir(), t.TempDir())
	apiSrv.SetMetadataService(metaSvc)
	handler := apiSrv.Router()

	// 7a. get_vod_categories should prepend sf_top_rated & sf_new_releases
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/player_api.php?username=p12_xc_meta&password=p12testpass&action=get_vod_categories", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "sf_top_rated") {
		t.Fatalf("expected smart VOD categories in get_vod_categories, got %d: %s", rec.Code, rec.Body.String())
	}

	// 7b. get_vod_streams with category_id=sf_top_rated should return only Inception (8.8 >= 7.5) with enriched poster/rating
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/player_api.php?username=p12_xc_meta&password=p12testpass&action=get_vod_streams&category_id=sf_top_rated", nil)
	handler.ServeHTTP(rec2, req2)
	var topRated []map[string]any
	if err := json.Unmarshal(rec2.Body.Bytes(), &topRated); err != nil {
		t.Fatalf("decode sf_top_rated response: %v (%s)", err, rec2.Body.String())
	}
	if len(topRated) != 1 || topRated[0]["imdb_id"] != "tt1375666" || topRated[0]["rating"] != "8.8" {
		t.Fatalf("expected only enriched Inception in sf_top_rated, got: %+v", topRated)
	}

	// 7c. get_vod_info should include enriched trailer & director
	rec3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodGet, "/player_api.php?username=p12_xc_meta&password=p12testpass&action=get_vod_info&vod_id=501", nil)
	handler.ServeHTTP(rec3, req3)
	if !strings.Contains(rec3.Body.String(), "Christopher Nolan") || !strings.Contains(rec3.Body.String(), "YoHD9XEInc0") {
		t.Fatalf("expected enriched get_vod_info with director & youtube_trailer, got: %s", rec3.Body.String())
	}
}
