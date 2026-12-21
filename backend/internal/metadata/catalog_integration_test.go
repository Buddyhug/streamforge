package metadata

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/crypto"
	"github.com/streamforge/backend/internal/db"
)

func TestCatalogThreadSyncRetainsPreviousItemsOnProviderFailure(t *testing.T) {
	ctx := context.Background()
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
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
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"items": []map[string]any{
				{"type": "movie", "id": "chill-movie-1", "title": "Arrival", "year": 2016, "rating": 8.0},
				{"type": "show", "id": "chill-show-1", "title": "The Bear", "year": 2022},
			},
		})
	}))
	defer server.Close()

	service := NewService(pool, cipher)
	service.SetHTTPClientForTests(server.Client())
	var previousClientID, previousAccessToken []byte
	if err := pool.QueryRow(ctx, `SELECT trakt_client_id_enc, trakt_access_token_enc FROM catalog_settings WHERE id = 1`).Scan(&previousClientID, &previousAccessToken); err != nil {
		t.Fatalf("reading existing catalog settings: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(ctx, `UPDATE catalog_settings SET trakt_client_id_enc = $1, trakt_access_token_enc = $2 WHERE id = 1`, previousClientID, previousAccessToken)
	}()
	clientID := "trakt-client-secret"
	accessToken := "trakt-access-secret"
	if settings, err := service.UpdateCatalogSettings(ctx, UpdateCatalogSettingsInput{
		TraktClientID:    &clientID,
		TraktAccessToken: &accessToken,
	}); err != nil || !settings.HasTraktClientID || !settings.HasTraktAccessToken {
		t.Fatalf("expected encrypted Trakt settings to save: %+v (%v)", settings, err)
	}
	var rawClientID, rawAccessToken []byte
	if err := pool.QueryRow(ctx, `SELECT trakt_client_id_enc, trakt_access_token_enc FROM catalog_settings WHERE id = 1`).Scan(&rawClientID, &rawAccessToken); err != nil {
		t.Fatalf("reading encrypted Trakt settings: %v", err)
	}
	if strings.Contains(string(rawClientID), clientID) || strings.Contains(string(rawAccessToken), accessToken) {
		t.Fatal("Trakt credentials were stored in plaintext")
	}
	secretURL := server.URL + "/feed.json?token=do-not-store-in-plaintext"
	thread, err := service.CreateCatalogThread(ctx, CreateCatalogThreadInput{
		Name:           "Catalog integration test",
		Description:    "temporary",
		MediaType:      "mixed",
		SourceProvider: "chilllink",
		SourceRef:      secretURL,
		MaxItems:       10,
	})
	if err != nil {
		t.Fatalf("CreateCatalogThread failed: %v", err)
	}
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM catalog_threads WHERE id = $1`, thread.ID) }()
	if strings.Contains(thread.SourceRef, "do-not-store-in-plaintext") {
		t.Fatalf("expected redacted source display, got %q", thread.SourceRef)
	}

	var encryptedURL []byte
	if err := pool.QueryRow(ctx, `SELECT source_url_enc FROM catalog_threads WHERE id = $1`, thread.ID).Scan(&encryptedURL); err != nil {
		t.Fatalf("reading encrypted source URL: %v", err)
	}
	if len(encryptedURL) == 0 || strings.Contains(string(encryptedURL), "do-not-store-in-plaintext") {
		t.Fatalf("expected encrypted source URL at rest")
	}

	result, err := service.SyncCatalogThread(ctx, thread.ID)
	if err != nil || result.ItemsFetched != 2 {
		t.Fatalf("initial sync failed: result=%+v err=%v", result, err)
	}
	items, err := service.ListCatalogThreadItems(ctx, thread.ID, 10)
	if err != nil || len(items) != 2 {
		t.Fatalf("expected 2 cached items, got %d (%v)", len(items), err)
	}

	baseEnc, _ := cipher.EncryptString("https://provider.example")
	userEnc, _ := cipher.EncryptString("provider-user")
	passEnc, _ := cipher.EncryptString("provider-password")
	sourceID := uuid.New()
	if _, err := pool.Exec(ctx, `
		INSERT INTO sources (id, name, source_type, base_url_enc, username_enc, password_enc)
		VALUES ($1, 'Catalog match integration source', 'xc_api', $2, $3, $4)
	`, sourceID, baseEnc, userEnc, passEnc); err != nil {
		t.Fatalf("creating source failed: %v", err)
	}
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM sources WHERE id = $1`, sourceID) }()
	matchResult, err := service.MatchCatalogThread(ctx, thread.ID, sourceID, []CatalogSourceItemInput{
		{MediaType: "movie", UpstreamID: "vod-1", Title: "Arrival", ReleaseYear: 2016, IMDbID: "tt2543164"},
		{MediaType: "series", UpstreamID: "series-1", Title: "The Bear", ReleaseYear: 2022, TMDBID: 136315},
	}, true)
	if err != nil || matchResult.Matched != 2 || matchResult.Approved != 2 || matchResult.Unmatched != 0 {
		t.Fatalf("catalog matching failed: result=%+v err=%v", matchResult, err)
	}
	playable, err := service.ListApprovedCatalogItems(ctx, thread.ID, sourceID, "", 10)
	if err != nil || len(playable) != 2 || playable[0].UpstreamID == "" {
		t.Fatalf("expected two approved playback items, got %+v (%v)", playable, err)
	}

	status = http.StatusBadGateway
	if _, err := service.SyncCatalogThread(ctx, thread.ID); err == nil {
		t.Fatal("expected provider failure")
	}
	items, err = service.ListCatalogThreadItems(ctx, thread.ID, 10)
	if err != nil || len(items) != 2 {
		t.Fatalf("failed sync should retain previous items, got %d (%v)", len(items), err)
	}
	threads, err := service.ListCatalogThreads(ctx)
	if err != nil {
		t.Fatalf("ListCatalogThreads failed: %v", err)
	}
	for _, listed := range threads {
		if listed.ID == thread.ID && listed.LastSyncStatus != "error" {
			t.Fatalf("expected error status after failed sync, got %+v", listed)
		}
	}
}
