package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	defaultTraktBaseURL       = "https://api.trakt.tv"
	catalogJSONResponseLimit  = 4 << 20
	catalogDefaultMaxItems    = 50
	catalogMaxItems           = 250
	catalogSyncErrorMaxLength = 500
)

// CatalogSettingsDTO exposes catalog provider state without returning secrets.
type CatalogSettingsDTO struct {
	HasTraktClientID    bool      `json:"has_trakt_client_id"`
	HasTraktAccessToken bool      `json:"has_trakt_access_token"`
	UpdatedAt           time.Time `json:"updated_at"`
}

// UpdateCatalogSettingsInput updates optional encrypted Trakt credentials.
type UpdateCatalogSettingsInput struct {
	TraktClientID    *string `json:"trakt_client_id"`    // nil = keep; "" = clear
	TraktAccessToken *string `json:"trakt_access_token"` // nil = keep; "" = clear
}

// CatalogThread represents a curated, source-backed movie/show list.
type CatalogThread struct {
	ID             uuid.UUID  `json:"id"`
	Name           string     `json:"name"`
	Description    string     `json:"description"`
	MediaType      string     `json:"media_type"`
	SourceProvider string     `json:"source_provider"`
	SourceRef      string     `json:"source_ref"`
	MaxItems       int        `json:"max_items"`
	IsSystem       bool       `json:"is_system"`
	IsEnabled      bool       `json:"is_enabled"`
	SortOrder      int        `json:"sort_order"`
	ItemCount      int        `json:"item_count"`
	LastSyncedAt   *time.Time `json:"last_synced_at,omitempty"`
	LastSyncStatus string     `json:"last_sync_status,omitempty"`
	LastSyncError  string     `json:"last_sync_error,omitempty"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// CatalogThreadItem is a normalized item from a curated external list.
type CatalogThreadItem struct {
	ID          uuid.UUID  `json:"id"`
	ThreadID    uuid.UUID  `json:"thread_id"`
	MediaType   string     `json:"media_type"`
	ExternalID  string     `json:"external_id"`
	Title       string     `json:"title"`
	ReleaseYear int        `json:"release_year"`
	Overview    string     `json:"overview,omitempty"`
	PosterURL   string     `json:"poster_url,omitempty"`
	BackdropURL string     `json:"backdrop_url,omitempty"`
	Rating      float64    `json:"rating,omitempty"`
	Rank        int        `json:"rank"`
	ExternalURL string     `json:"external_url,omitempty"`
	MetadataID  *uuid.UUID `json:"metadata_id,omitempty"`
	FetchedAt   time.Time  `json:"fetched_at"`
}

// CreateCatalogThreadInput creates a custom catalog thread. ChillLink URLs are
// encrypted at rest; SourceRef is returned as a redacted display value.
type CreateCatalogThreadInput struct {
	Name           string `json:"name"`
	Description    string `json:"description"`
	MediaType      string `json:"media_type"`
	SourceProvider string `json:"source_provider"`
	SourceRef      string `json:"source_ref"`
	MaxItems       int    `json:"max_items"`
}

type CatalogSyncResult struct {
	ThreadID     uuid.UUID `json:"thread_id"`
	ItemsFetched int       `json:"items_fetched"`
	SyncedAt     time.Time `json:"synced_at"`
}

type catalogThreadRecord struct {
	CatalogThread
	SourceURL string
}

type catalogItemDraft struct {
	MediaType   string
	ExternalID  string
	Title       string
	ReleaseYear int
	Overview    string
	PosterURL   string
	BackdropURL string
	Rating      float64
	Rank        int
	ExternalURL string
	RawPayload  json.RawMessage
}

// SetTraktBaseURL overrides the Trakt API host for deterministic integration tests.
func (s *Service) SetTraktBaseURL(baseURL string) {
	if strings.TrimSpace(baseURL) != "" {
		s.traktBaseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	}
}

// GetCatalogSettings returns configured Trakt credential state without exposing secrets.
func (s *Service) GetCatalogSettings(ctx context.Context) (CatalogSettingsDTO, error) {
	var dto CatalogSettingsDTO
	var clientID, accessToken []byte
	if err := s.pool.QueryRow(ctx, `
		SELECT trakt_client_id_enc, trakt_access_token_enc, updated_at
		FROM catalog_settings WHERE id = 1
	`).Scan(&clientID, &accessToken, &dto.UpdatedAt); err != nil {
		return dto, err
	}
	dto.HasTraktClientID = len(clientID) > 0
	dto.HasTraktAccessToken = len(accessToken) > 0
	return dto, nil
}

// UpdateCatalogSettings stores Trakt credentials encrypted with the application key.
func (s *Service) UpdateCatalogSettings(ctx context.Context, in UpdateCatalogSettingsInput) (CatalogSettingsDTO, error) {
	var clientEnc, tokenEnc []byte
	updateClient, updateToken := false, false
	if in.TraktClientID != nil {
		updateClient = true
		if strings.TrimSpace(*in.TraktClientID) != "" {
			var err error
			clientEnc, err = s.cipher.EncryptString(strings.TrimSpace(*in.TraktClientID))
			if err != nil {
				return CatalogSettingsDTO{}, fmt.Errorf("encrypting Trakt client ID: %w", err)
			}
		}
	}
	if in.TraktAccessToken != nil {
		updateToken = true
		if strings.TrimSpace(*in.TraktAccessToken) != "" {
			var err error
			tokenEnc, err = s.cipher.EncryptString(strings.TrimSpace(*in.TraktAccessToken))
			if err != nil {
				return CatalogSettingsDTO{}, fmt.Errorf("encrypting Trakt access token: %w", err)
			}
		}
	}
	if _, err := s.pool.Exec(ctx, `
		UPDATE catalog_settings
		SET trakt_client_id_enc = CASE WHEN $1 THEN $2 ELSE trakt_client_id_enc END,
		    trakt_access_token_enc = CASE WHEN $3 THEN $4 ELSE trakt_access_token_enc END,
		    updated_at = NOW()
		WHERE id = 1
	`, updateClient, clientEnc, updateToken, tokenEnc); err != nil {
		return CatalogSettingsDTO{}, err
	}
	return s.GetCatalogSettings(ctx)
}

// ListCatalogThreads returns curated thread definitions with item counts.
func (s *Service) ListCatalogThreads(ctx context.Context) ([]CatalogThread, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT t.id, t.name, t.description, t.media_type, t.source_provider, t.source_ref,
		       t.max_items, t.is_system, t.is_enabled, t.sort_order, COUNT(i.id)::int,
		       t.last_synced_at, COALESCE(t.last_sync_status, ''), COALESCE(t.last_sync_error, ''), t.updated_at
		FROM catalog_threads t
		LEFT JOIN catalog_thread_items i ON i.thread_id = t.id
		GROUP BY t.id
		ORDER BY t.sort_order, t.name
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	threads := make([]CatalogThread, 0)
	for rows.Next() {
		var thread CatalogThread
		if err := rows.Scan(
			&thread.ID, &thread.Name, &thread.Description, &thread.MediaType, &thread.SourceProvider,
			&thread.SourceRef, &thread.MaxItems, &thread.IsSystem, &thread.IsEnabled, &thread.SortOrder,
			&thread.ItemCount, &thread.LastSyncedAt, &thread.LastSyncStatus, &thread.LastSyncError, &thread.UpdatedAt,
		); err != nil {
			return nil, err
		}
		threads = append(threads, thread)
	}
	return threads, rows.Err()
}

// ListCatalogThreadItems returns the newest synchronized items in rank order.
func (s *Service) ListCatalogThreadItems(ctx context.Context, threadID uuid.UUID, limit int) ([]CatalogThreadItem, error) {
	if limit <= 0 || limit > catalogMaxItems {
		limit = catalogMaxItems
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, thread_id, media_type, external_id, title, release_year,
		       overview, poster_url, backdrop_url, COALESCE(rating, 0), rank,
		       external_url, metadata_id, fetched_at
		FROM catalog_thread_items
		WHERE thread_id = $1
		ORDER BY rank, title
		LIMIT $2
	`, threadID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]CatalogThreadItem, 0)
	for rows.Next() {
		var item CatalogThreadItem
		if err := rows.Scan(
			&item.ID, &item.ThreadID, &item.MediaType, &item.ExternalID, &item.Title, &item.ReleaseYear,
			&item.Overview, &item.PosterURL, &item.BackdropURL, &item.Rating, &item.Rank,
			&item.ExternalURL, &item.MetadataID, &item.FetchedAt,
		); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// CreateCatalogThread creates a source-backed curated list.
func (s *Service) CreateCatalogThread(ctx context.Context, in CreateCatalogThreadInput) (CatalogThread, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	in.MediaType = strings.ToLower(strings.TrimSpace(in.MediaType))
	in.SourceProvider = strings.ToLower(strings.TrimSpace(in.SourceProvider))
	in.SourceRef = strings.TrimSpace(in.SourceRef)
	if in.Name == "" || in.SourceRef == "" {
		return CatalogThread{}, errors.New("name and source_ref are required")
	}
	if in.MediaType != "movie" && in.MediaType != "series" && in.MediaType != "mixed" {
		return CatalogThread{}, errors.New("media_type must be movie, series, or mixed")
	}
	if in.SourceProvider != "trakt" && in.SourceProvider != "chilllink" {
		return CatalogThread{}, errors.New("source_provider must be trakt or chilllink")
	}
	if in.MaxItems <= 0 {
		in.MaxItems = catalogDefaultMaxItems
	}
	if in.MaxItems > catalogMaxItems {
		in.MaxItems = catalogMaxItems
	}

	var sourceURLEnc []byte
	if in.SourceProvider == "trakt" {
		if err := validateTraktSourceRef(in.SourceRef); err != nil {
			return CatalogThread{}, err
		}
	} else {
		display, fullURL, err := s.prepareChillLinkURL(in.SourceRef)
		if err != nil {
			return CatalogThread{}, err
		}
		in.SourceRef = display
		sourceURLEnc, err = s.cipher.EncryptString(fullURL)
		if err != nil {
			return CatalogThread{}, fmt.Errorf("encrypting ChillLink URL: %w", err)
		}
	}

	var thread CatalogThread
	err := s.pool.QueryRow(ctx, `
		INSERT INTO catalog_threads (name, description, media_type, source_provider, source_ref, source_url_enc, max_items, sort_order)
		VALUES ($1, $2, $3, $4, $5, $6, $7, COALESCE((SELECT MAX(sort_order) + 10 FROM catalog_threads), 10))
		RETURNING id, name, description, media_type, source_provider, source_ref, max_items,
		          is_system, is_enabled, sort_order, 0, last_synced_at,
		          COALESCE(last_sync_status, ''), COALESCE(last_sync_error, ''), updated_at
	`, in.Name, in.Description, in.MediaType, in.SourceProvider, in.SourceRef, sourceURLEnc, in.MaxItems).Scan(
		&thread.ID, &thread.Name, &thread.Description, &thread.MediaType, &thread.SourceProvider,
		&thread.SourceRef, &thread.MaxItems, &thread.IsSystem, &thread.IsEnabled, &thread.SortOrder,
		&thread.ItemCount, &thread.LastSyncedAt, &thread.LastSyncStatus, &thread.LastSyncError, &thread.UpdatedAt,
	)
	if err != nil {
		return CatalogThread{}, fmt.Errorf("creating catalog thread: %w", err)
	}
	return thread, nil
}

// DeleteCatalogThread removes custom threads. Built-in system threads are retained.
func (s *Service) DeleteCatalogThread(ctx context.Context, threadID uuid.UUID) error {
	var isSystem bool
	if err := s.pool.QueryRow(ctx, `SELECT is_system FROM catalog_threads WHERE id = $1`, threadID).Scan(&isSystem); err != nil {
		return err
	}
	if isSystem {
		return errors.New("system catalog threads cannot be deleted")
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM catalog_threads WHERE id = $1`, threadID)
	return err
}

// SyncCatalogThread refreshes one thread and atomically replaces its cached items.
func (s *Service) SyncCatalogThread(ctx context.Context, threadID uuid.UUID) (CatalogSyncResult, error) {
	thread, err := s.loadCatalogThread(ctx, threadID)
	if err != nil {
		return CatalogSyncResult{}, err
	}

	var drafts []catalogItemDraft
	switch thread.SourceProvider {
	case "trakt":
		drafts, err = s.fetchTraktCatalog(ctx, thread)
	case "chilllink":
		drafts, err = s.fetchChillLinkCatalog(ctx, thread)
	default:
		err = errors.New("unsupported catalog provider")
	}
	if err != nil {
		message := catalogSyncError(err)
		_, _ = s.pool.Exec(ctx, `
			UPDATE catalog_threads SET last_sync_status = 'error', last_sync_error = $2, updated_at = NOW() WHERE id = $1
		`, threadID, message)
		return CatalogSyncResult{}, err
	}
	if len(drafts) == 0 {
		err = errors.New("catalog source returned no supported movie or show items")
		_, _ = s.pool.Exec(ctx, `
			UPDATE catalog_threads SET last_sync_status = 'error', last_sync_error = $2, updated_at = NOW() WHERE id = $1
		`, threadID, catalogSyncError(err))
		return CatalogSyncResult{}, err
	}

	now := time.Now().UTC()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return CatalogSyncResult{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM catalog_thread_items WHERE thread_id = $1`, threadID); err != nil {
		return CatalogSyncResult{}, err
	}
	for _, draft := range drafts {
		var metadataID *uuid.UUID
		_ = tx.QueryRow(ctx, `
			SELECT id FROM media_metadata
			WHERE media_type = $1 AND normalized_title = $2
			  AND ($3 = 0 OR release_year = $3)
			ORDER BY CASE WHEN release_year = $3 THEN 0 ELSE 1 END, updated_at DESC
			LIMIT 1
		`, draft.MediaType, NormalizeTitle(draft.Title), draft.ReleaseYear).Scan(&metadataID)
		if _, err := tx.Exec(ctx, `
			INSERT INTO catalog_thread_items (
				thread_id, media_type, external_id, title, release_year, overview, poster_url,
				backdrop_url, rating, rank, external_url, metadata_id, raw_payload, fetched_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		`, threadID, draft.MediaType, draft.ExternalID, draft.Title, draft.ReleaseYear, draft.Overview,
			draft.PosterURL, draft.BackdropURL, draft.Rating, draft.Rank, draft.ExternalURL, metadataID,
			draft.RawPayload, now); err != nil {
			return CatalogSyncResult{}, err
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE catalog_threads
		SET last_synced_at = $2, last_sync_status = 'ok', last_sync_error = NULL, updated_at = NOW()
		WHERE id = $1
	`, threadID, now); err != nil {
		return CatalogSyncResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return CatalogSyncResult{}, err
	}
	return CatalogSyncResult{ThreadID: threadID, ItemsFetched: len(drafts), SyncedAt: now}, nil
}

func (s *Service) loadCatalogThread(ctx context.Context, threadID uuid.UUID) (catalogThreadRecord, error) {
	var thread catalogThreadRecord
	var sourceURLEnc []byte
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, description, media_type, source_provider, source_ref, max_items,
		       is_system, is_enabled, sort_order, last_synced_at,
		       COALESCE(last_sync_status, ''), COALESCE(last_sync_error, ''), updated_at, source_url_enc
		FROM catalog_threads WHERE id = $1
	`, threadID).Scan(
		&thread.ID, &thread.Name, &thread.Description, &thread.MediaType, &thread.SourceProvider, &thread.SourceRef,
		&thread.MaxItems, &thread.IsSystem, &thread.IsEnabled, &thread.SortOrder, &thread.LastSyncedAt,
		&thread.LastSyncStatus, &thread.LastSyncError, &thread.UpdatedAt, &sourceURLEnc,
	)
	if err != nil {
		return thread, err
	}
	if len(sourceURLEnc) > 0 {
		thread.SourceURL, _ = s.cipher.DecryptString(sourceURLEnc)
	}
	return thread, nil
}

func (s *Service) loadTraktCredentials(ctx context.Context) (clientID, accessToken string, err error) {
	var clientEnc, tokenEnc []byte
	if err := s.pool.QueryRow(ctx, `
		SELECT trakt_client_id_enc, trakt_access_token_enc FROM catalog_settings WHERE id = 1
	`).Scan(&clientEnc, &tokenEnc); err != nil {
		return "", "", err
	}
	if len(clientEnc) > 0 {
		clientID, _ = s.cipher.DecryptString(clientEnc)
	}
	if len(tokenEnc) > 0 {
		accessToken, _ = s.cipher.DecryptString(tokenEnc)
	}
	return strings.TrimSpace(clientID), strings.TrimSpace(accessToken), nil
}

func (s *Service) fetchTraktCatalog(ctx context.Context, thread catalogThreadRecord) ([]catalogItemDraft, error) {
	clientID, accessToken, err := s.loadTraktCredentials(ctx)
	if err != nil {
		return nil, errors.New("Trakt credentials are not configured")
	}
	if clientID == "" {
		return nil, errors.New("Trakt client ID is required before syncing catalog threads")
	}
	ref := strings.Trim(strings.TrimSpace(thread.SourceRef), "/")
	base := strings.TrimRight(s.traktBaseURL, "/")
	endpoint, err := url.Parse(base + "/" + ref)
	if err != nil {
		return nil, errors.New("invalid Trakt source path")
	}
	query := endpoint.Query()
	query.Set("limit", strconv.Itoa(thread.MaxItems))
	query.Set("extended", "full")
	endpoint.RawQuery = query.Encode()
	req, err := s.newGETRequest(ctx, endpoint.String())
	if err != nil {
		return nil, errors.New("Trakt API URL is not allowed")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "StreamForge/0.2 catalog")
	req.Header.Set("trakt-api-key", clientID)
	req.Header.Set("trakt-api-version", "2")
	if accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+accessToken)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, errors.New("Trakt API request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Trakt API returned HTTP %d", resp.StatusCode)
	}
	raw, err := readMetadataAtMost(resp.Body, catalogJSONResponseLimit)
	if err != nil {
		return nil, errors.New("Trakt API response was too large")
	}
	return parseTraktCatalogPayload(raw, thread.MediaType, thread.MaxItems)
}

func (s *Service) fetchChillLinkCatalog(ctx context.Context, thread catalogThreadRecord) ([]catalogItemDraft, error) {
	if thread.SourceURL == "" {
		return nil, errors.New("ChillLink feed URL is not configured")
	}
	req, err := s.newGETRequest(ctx, thread.SourceURL)
	if err != nil {
		return nil, errors.New("ChillLink feed URL is not allowed")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "StreamForge/0.2 catalog")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, errors.New("ChillLink feed request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ChillLink feed returned HTTP %d", resp.StatusCode)
	}
	raw, err := readMetadataAtMost(resp.Body, catalogJSONResponseLimit)
	if err != nil {
		return nil, errors.New("ChillLink feed response was too large")
	}
	return parseChillLinkCatalogPayload(raw, thread.MediaType, thread.MaxItems)
}

func parseTraktCatalogPayload(raw []byte, mediaHint string, maxItems int) ([]catalogItemDraft, error) {
	var entries []json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, errors.New("Trakt response was not a JSON array")
	}
	items := make([]catalogItemDraft, 0, len(entries))
	for idx, entry := range entries {
		obj, ok := jsonObject(entry)
		if !ok {
			continue
		}
		kind := mediaHint
		mediaRaw, hasMovie := obj["movie"]
		showRaw, hasShow := obj["show"]
		payload := entry
		if hasMovie {
			payload = mediaRaw
			kind = "movie"
		} else if hasShow {
			payload = showRaw
			kind = "series"
		}
		if kind == "mixed" || kind == "auto" || kind == "" {
			kind = stringValue(obj, "media_type", "type")
		}
		if kind == "show" {
			kind = "series"
		}
		item, ok := parseCatalogMediaObject(payload, kind, idx+1, "trakt")
		if ok {
			items = append(items, item)
		}
		if len(items) >= maxItems {
			break
		}
	}
	return items, nil
}

func parseChillLinkCatalogPayload(raw []byte, mediaHint string, maxItems int) ([]catalogItemDraft, error) {
	entries, err := catalogFeedEntries(raw)
	if err != nil {
		return nil, err
	}
	items := make([]catalogItemDraft, 0, len(entries))
	for idx, entry := range entries {
		obj, ok := jsonObject(entry)
		if !ok {
			continue
		}
		kind := mediaHint
		if kind == "mixed" || kind == "auto" || kind == "" {
			kind = stringValue(obj, "media_type", "type", "kind")
		}
		if kind == "show" || kind == "tv" {
			kind = "series"
		}
		item, ok := parseCatalogMediaObject(entry, kind, idx+1, "chilllink")
		if ok {
			items = append(items, item)
		}
		if len(items) >= maxItems {
			break
		}
	}
	return items, nil
}

func catalogFeedEntries(raw []byte) ([]json.RawMessage, error) {
	var entries []json.RawMessage
	if json.Unmarshal(raw, &entries) == nil {
		return entries, nil
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, errors.New("ChillLink feed was not valid JSON")
	}
	for _, key := range []string{"items", "results", "entries", "movies", "shows"} {
		if candidate, ok := envelope[key]; ok && json.Unmarshal(candidate, &entries) == nil {
			return entries, nil
		}
	}
	return nil, errors.New("ChillLink feed must contain an items array")
}

func parseCatalogMediaObject(raw json.RawMessage, mediaType string, rank int, provider string) (catalogItemDraft, bool) {
	obj, ok := jsonObject(raw)
	if !ok {
		return catalogItemDraft{}, false
	}
	if mediaType == "show" || mediaType == "tv" {
		mediaType = "series"
	}
	if mediaType != "movie" && mediaType != "series" {
		return catalogItemDraft{}, false
	}
	title := stringValue(obj, "title", "name")
	if title == "" {
		return catalogItemDraft{}, false
	}
	year := intValue(obj, "year", "release_year")
	if year == 0 {
		released := stringValue(obj, "released", "release_date", "first_aired")
		if len(released) >= 4 {
			year, _ = strconv.Atoi(released[:4])
		}
	}
	ids := nestedObject(obj, "ids")
	externalID := ""
	for _, key := range []string{"trakt", "imdb", "tmdb", "tvdb", "slug", "id", "external_id"} {
		value := stringValue(obj, key)
		if value == "" && ids != nil {
			value = stringValue(ids, key)
		}
		if value != "" {
			externalID = provider + ":" + key + ":" + value
			break
		}
	}
	if externalID == "" {
		externalID = provider + ":title:" + NormalizeTitle(title) + ":" + strconv.Itoa(year)
	}
	poster := safeCatalogURL(imageValue(obj, "poster_url", "poster", "image"))
	backdrop := safeCatalogURL(imageValue(obj, "backdrop_url", "backdrop", "background"))
	externalURL := safeCatalogURL(stringValue(obj, "external_url", "url", "link"))
	if provider == "trakt" && externalURL == "" && ids != nil {
		slug := stringValue(ids, "slug")
		if slug != "" {
			path := "movies"
			if mediaType == "series" {
				path = "shows"
			}
			externalURL = "https://trakt.tv/" + path + "/" + url.PathEscape(slug)
		}
	}
	return catalogItemDraft{
		MediaType:   mediaType,
		ExternalID:  externalID,
		Title:       title,
		ReleaseYear: year,
		Overview:    stringValue(obj, "overview", "description", "plot"),
		PosterURL:   poster,
		BackdropURL: backdrop,
		Rating:      floatValue(obj, "rating", "score"),
		Rank:        rank,
		ExternalURL: externalURL,
		RawPayload:  append(json.RawMessage(nil), raw...),
	}, true
}

func jsonObject(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return nil, false
	}
	return obj, true
}

func nestedObject(obj map[string]json.RawMessage, key string) map[string]json.RawMessage {
	value, ok := obj[key]
	if !ok {
		return nil
	}
	result, _ := jsonObject(value)
	return result
}

func stringValue(obj map[string]json.RawMessage, keys ...string) string {
	for _, key := range keys {
		value, ok := obj[key]
		if !ok {
			continue
		}
		var str string
		if json.Unmarshal(value, &str) == nil && strings.TrimSpace(str) != "" {
			return strings.TrimSpace(str)
		}
		var number json.Number
		if json.Unmarshal(value, &number) == nil && number.String() != "" {
			return number.String()
		}
	}
	return ""
}

func intValue(obj map[string]json.RawMessage, keys ...string) int {
	for _, key := range keys {
		value := stringValue(obj, key)
		if n, err := strconv.Atoi(value); err == nil {
			return n
		}
	}
	return 0
}

func floatValue(obj map[string]json.RawMessage, keys ...string) float64 {
	for _, key := range keys {
		value := stringValue(obj, key)
		if n, err := strconv.ParseFloat(value, 64); err == nil {
			return n
		}
	}
	return 0
}

func imageValue(obj map[string]json.RawMessage, keys ...string) string {
	for _, key := range keys {
		if value := stringValue(obj, key); value != "" {
			return value
		}
		if nested := nestedObject(obj, key); nested != nil {
			for _, nestedKey := range []string{"full", "medium", "large", "url"} {
				if value := stringValue(nested, nestedKey); value != "" {
					return value
				}
			}
		}
	}
	if images := nestedObject(obj, "images"); images != nil {
		for _, key := range keys {
			if nested := nestedObject(images, key); nested != nil {
				for _, nestedKey := range []string{"full", "medium", "large", "url"} {
					if value := stringValue(nested, nestedKey); value != "" {
						return value
					}
				}
			}
		}
	}
	return ""
}

func safeCatalogURL(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return ""
	}
	return parsed.String()
}

func validateTraktSourceRef(ref string) error {
	ref = strings.Trim(strings.TrimSpace(ref), "/")
	if ref == "" || strings.Contains(ref, "..") || strings.ContainsAny(ref, "?#") {
		return errors.New("Trakt source_ref must be a relative API path")
	}
	for _, prefix := range []string{"movies/", "shows/", "lists/", "users/"} {
		if strings.HasPrefix(ref, prefix) {
			return nil
		}
	}
	return errors.New("Trakt source_ref must start with movies/, shows/, lists/, or users/")
}

func (s *Service) prepareChillLinkURL(raw string) (display, full string, err error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return "", "", errors.New("ChillLink source_ref must be an HTTP(S) URL without embedded credentials")
	}
	if err := validateMetadataURL(parsed.String(), s.allowPrivateTestURLs); err != nil {
		return "", "", err
	}
	full = parsed.String()
	parsed.RawQuery = ""
	parsed.Fragment = ""
	display = parsed.String()
	return display, full, nil
}

func catalogSyncError(err error) string {
	message := strings.TrimSpace(err.Error())
	if len(message) > catalogSyncErrorMaxLength {
		message = message[:catalogSyncErrorMaxLength]
	}
	return message
}
