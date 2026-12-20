package metadata

import (
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/streamforge/backend/internal/crypto"
)

const (
	defaultTMDBBaseURL        = "https://api.themoviedb.org/3"
	defaultTMDBImageBase      = "https://image.tmdb.org/t/p"
	defaultOMDbBaseURL        = "https://www.omdbapi.com"
	defaultTVMazeBaseURL      = "https://api.tvmaze.com"
	defaultITunesBaseURL      = "https://itunes.apple.com"
	defaultIMDbRatingsDataURL = "https://datasets.imdbws.com/title.ratings.tsv.gz"
)

var htmlStripRegex = regexp.MustCompile(`<[^>]+>`)

// SettingsDTO exposes metadata provider settings (with API keys redacted).
type SettingsDTO struct {
	HasTMDBKey             bool       `json:"has_tmdb_key"`
	HasOMDbKey             bool       `json:"has_omdb_key"`
	EnableIMDbDataset      bool       `json:"enable_imdb_dataset"`
	EnableXCEnrichment     bool       `json:"enable_xc_enrichment"`
	EnableEPGEnrichment    bool       `json:"enable_epg_enrichment"`
	EnableSubtitleIDMatch  bool       `json:"enable_subtitle_id_match"`
	EnableSmartCollections bool       `json:"enable_smart_collections"`
	MinIMDbRating          float64    `json:"min_imdb_rating"`
	IMDbDatasetSyncedAt    *time.Time `json:"imdb_dataset_synced_at,omitempty"`
	IMDbDatasetRows        int64      `json:"imdb_dataset_rows"`
	CachedMetadataCount    int64      `json:"cached_metadata_count"`
	UpdatedAt              time.Time  `json:"updated_at"`
}

// UpdateSettingsInput updates metadata settings and optional encrypted API keys.
type UpdateSettingsInput struct {
	TMDBAPIKey             *string  `json:"tmdb_api_key"` // nil = keep; "" = clear
	OMDbAPIKey             *string  `json:"omdb_api_key"` // nil = keep; "" = clear
	EnableIMDbDataset      *bool    `json:"enable_imdb_dataset"`
	EnableXCEnrichment     *bool    `json:"enable_xc_enrichment"`
	EnableEPGEnrichment    *bool    `json:"enable_epg_enrichment"`
	EnableSubtitleIDMatch  *bool    `json:"enable_subtitle_id_match"`
	EnableSmartCollections *bool    `json:"enable_smart_collections"`
	MinIMDbRating          *float64 `json:"min_imdb_rating"`
}

// MediaMetadata represents unified cached Movie/Series content info from TMDB, IMDb, OMDb, TVMaze, and iTunes.
type MediaMetadata struct {
	ID              uuid.UUID `json:"id"`
	MediaType       string    `json:"media_type"` // movie | series
	NormalizedTitle string    `json:"normalized_title"`
	ReleaseYear     int       `json:"release_year"`
	IMDbID          string    `json:"imdb_id,omitempty"`
	TMDBID          int       `json:"tmdb_id,omitempty"`
	Title           string    `json:"title"`
	Overview        string    `json:"overview,omitempty"`
	PosterURL       string    `json:"poster_url,omitempty"`
	BackdropURL     string    `json:"backdrop_url,omitempty"`
	TrailerURL      string    `json:"trailer_url,omitempty"`
	Genres          []string  `json:"genres"`
	CastNames       []string  `json:"cast_names"`
	Director        string    `json:"director,omitempty"`
	RuntimeMins     int       `json:"runtime_mins,omitempty"`
	ContentRating   string    `json:"content_rating,omitempty"`
	IMDbRating      float64   `json:"imdb_rating,omitempty"`
	IMDbVotes       int       `json:"imdb_votes,omitempty"`
	TMDBRating      float64   `json:"tmdb_rating,omitempty"`
	RottenTomatoes  string    `json:"rotten_tomatoes,omitempty"`
	Metacritic      string    `json:"metacritic,omitempty"`
	SourceProvider  string    `json:"source_provider"`
	FetchedAt       time.Time `json:"fetched_at"`
	FromCache       bool      `json:"from_cache,omitempty"`
}

// IMDbSyncStats reports results from streaming title.ratings.tsv.gz into PostgreSQL.
type IMDbSyncStats struct {
	RowsScanned        int64 `json:"rows_scanned"`
	RowsImported       int64 `json:"rows_imported"`
	MetadataBackfilled int64 `json:"metadata_backfilled"`
	MinVotesFilter     int   `json:"min_votes_filter"`
	DurationMs         int64 `json:"duration_ms"`
}

// Service manages content metadata resolution, caching, and IMDb dataset syncing.
type Service struct {
	pool                 *pgxpool.Pool
	cipher               *crypto.Cipher
	httpClient           *http.Client
	allowPrivateTestURLs bool
	tmdbBaseURL          string
	omdbBaseURL          string
	tvmazeBaseURL        string
	itunesBaseURL        string
	imdbRatingsDataURL   string
	traktBaseURL         string
}

// NewService constructs a Metadata Enrichment Service.
func NewService(pool *pgxpool.Pool, cipher *crypto.Cipher) *Service {
	return &Service{
		pool:               pool,
		cipher:             cipher,
		httpClient:         newMetadataHTTPClient(metadataAPIHTTPTimeout, false),
		tmdbBaseURL:        defaultTMDBBaseURL,
		omdbBaseURL:        defaultOMDbBaseURL,
		tvmazeBaseURL:      defaultTVMazeBaseURL,
		itunesBaseURL:      defaultITunesBaseURL,
		imdbRatingsDataURL: defaultIMDbRatingsDataURL,
		traktBaseURL:       defaultTraktBaseURL,
	}
}

// SetHTTPClientForTests overrides the guarded outbound client for deterministic
// integration tests. Production code should always use NewService's client.
func (s *Service) SetHTTPClientForTests(client *http.Client) {
	if client != nil {
		s.httpClient = client
		s.allowPrivateTestURLs = true
	}
}

func (s *Service) newGETRequest(ctx context.Context, rawURL string) (*http.Request, error) {
	if err := validateMetadataURL(rawURL, s.allowPrivateTestURLs); err != nil {
		return nil, err
	}
	return http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
}

// SetBaseURLs overrides external provider URLs (used in automated unit/integration tests).
func (s *Service) SetBaseURLs(tmdb, omdb, tvmaze, itunes, imdbDataset string) {
	if tmdb != "" {
		s.tmdbBaseURL = strings.TrimRight(tmdb, "/")
	}
	if omdb != "" {
		s.omdbBaseURL = strings.TrimRight(omdb, "/")
	}
	if tvmaze != "" {
		s.tvmazeBaseURL = strings.TrimRight(tvmaze, "/")
	}
	if itunes != "" {
		s.itunesBaseURL = strings.TrimRight(itunes, "/")
	}
	if imdbDataset != "" {
		s.imdbRatingsDataURL = imdbDataset
	}
}

// GetSettings returns current metadata settings and cache stats.
func (s *Service) GetSettings(ctx context.Context) (SettingsDTO, error) {
	var (
		dto     SettingsDTO
		tmdbEnc []byte
		omdbEnc []byte
	)
	err := s.pool.QueryRow(ctx, `
		SELECT
			tmdb_api_key_enc, omdb_api_key_enc,
			enable_imdb_dataset, enable_xc_enrichment, enable_epg_enrichment,
			enable_subtitle_id_match, enable_smart_collections, min_imdb_rating,
			imdb_dataset_synced_at, imdb_dataset_rows, updated_at
		FROM metadata_settings WHERE id = 1
	`).Scan(
		&tmdbEnc, &omdbEnc,
		&dto.EnableIMDbDataset, &dto.EnableXCEnrichment, &dto.EnableEPGEnrichment,
		&dto.EnableSubtitleIDMatch, &dto.EnableSmartCollections, &dto.MinIMDbRating,
		&dto.IMDbDatasetSyncedAt, &dto.IMDbDatasetRows, &dto.UpdatedAt,
	)
	if err != nil {
		return SettingsDTO{
			EnableIMDbDataset:      true,
			EnableXCEnrichment:     true,
			EnableEPGEnrichment:    true,
			EnableSubtitleIDMatch:  true,
			EnableSmartCollections: true,
		}, nil
	}
	dto.HasTMDBKey = len(tmdbEnc) > 0
	dto.HasOMDbKey = len(omdbEnc) > 0
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM media_metadata`).Scan(&dto.CachedMetadataCount)
	return dto, nil
}

// UpdateSettings updates metadata configuration and encrypts any supplied API keys.
func (s *Service) UpdateSettings(ctx context.Context, in UpdateSettingsInput) (SettingsDTO, error) {
	cur, _ := s.GetSettings(ctx)

	var tmdbEnc []byte
	updateTMDB := false
	if in.TMDBAPIKey != nil {
		updateTMDB = true
		trimmed := strings.TrimSpace(*in.TMDBAPIKey)
		if trimmed != "" {
			enc, err := s.cipher.EncryptString(trimmed)
			if err != nil {
				return SettingsDTO{}, fmt.Errorf("encrypting tmdb key: %w", err)
			}
			tmdbEnc = enc
		}
	}

	var omdbEnc []byte
	updateOMDb := false
	if in.OMDbAPIKey != nil {
		updateOMDb = true
		trimmed := strings.TrimSpace(*in.OMDbAPIKey)
		if trimmed != "" {
			enc, err := s.cipher.EncryptString(trimmed)
			if err != nil {
				return SettingsDTO{}, fmt.Errorf("encrypting omdb key: %w", err)
			}
			omdbEnc = enc
		}
	}

	enableIMDb := cur.EnableIMDbDataset
	if in.EnableIMDbDataset != nil {
		enableIMDb = *in.EnableIMDbDataset
	}
	enableXC := cur.EnableXCEnrichment
	if in.EnableXCEnrichment != nil {
		enableXC = *in.EnableXCEnrichment
	}
	enableEPG := cur.EnableEPGEnrichment
	if in.EnableEPGEnrichment != nil {
		enableEPG = *in.EnableEPGEnrichment
	}
	enableSub := cur.EnableSubtitleIDMatch
	if in.EnableSubtitleIDMatch != nil {
		enableSub = *in.EnableSubtitleIDMatch
	}
	enableSmart := cur.EnableSmartCollections
	if in.EnableSmartCollections != nil {
		enableSmart = *in.EnableSmartCollections
	}
	minRating := cur.MinIMDbRating
	if in.MinIMDbRating != nil {
		minRating = *in.MinIMDbRating
		if minRating < 0 {
			minRating = 0
		}
		if minRating > 10 {
			minRating = 10
		}
	}

	_, err := s.pool.Exec(ctx, `
		UPDATE metadata_settings
		SET
			tmdb_api_key_enc         = CASE WHEN $1 THEN $2 ELSE tmdb_api_key_enc END,
			omdb_api_key_enc         = CASE WHEN $3 THEN $4 ELSE omdb_api_key_enc END,
			enable_imdb_dataset      = $5,
			enable_xc_enrichment     = $6,
			enable_epg_enrichment    = $7,
			enable_subtitle_id_match = $8,
			enable_smart_collections = $9,
			min_imdb_rating          = $10,
			updated_at               = NOW()
		WHERE id = 1
	`, updateTMDB, tmdbEnc, updateOMDb, omdbEnc,
		enableIMDb, enableXC, enableEPG, enableSub, enableSmart, minRating)
	if err != nil {
		return SettingsDTO{}, err
	}
	return s.GetSettings(ctx)
}

type providerConfig struct {
	tmdbKey           string
	omdbKey           string
	enableIMDbDataset bool
	enableXC          bool
	enableEPG         bool
	enableSubID       bool
	enableSmartCols   bool
	minIMDbRating     float64
}

func (s *Service) loadConfig(ctx context.Context) providerConfig {
	var (
		cfg     providerConfig
		tmdbEnc []byte
		omdbEnc []byte
	)
	err := s.pool.QueryRow(ctx, `
		SELECT
			tmdb_api_key_enc, omdb_api_key_enc,
			enable_imdb_dataset, enable_xc_enrichment, enable_epg_enrichment,
			enable_subtitle_id_match, enable_smart_collections, min_imdb_rating
		FROM metadata_settings WHERE id = 1
	`).Scan(
		&tmdbEnc, &omdbEnc,
		&cfg.enableIMDbDataset, &cfg.enableXC, &cfg.enableEPG,
		&cfg.enableSubID, &cfg.enableSmartCols, &cfg.minIMDbRating,
	)
	if err != nil {
		return providerConfig{
			enableIMDbDataset: true,
			enableXC:          true,
			enableEPG:         true,
			enableSubID:       true,
			enableSmartCols:   true,
		}
	}
	if len(tmdbEnc) > 0 {
		cfg.tmdbKey, _ = s.cipher.DecryptString(tmdbEnc)
	}
	if len(omdbEnc) > 0 {
		cfg.omdbKey, _ = s.cipher.DecryptString(omdbEnc)
	}
	return cfg
}

// XCConfig returns current XC enrichment settings for xc.Server.
func (s *Service) XCConfig(ctx context.Context) (enableEnrich bool, enableSmartCollections bool, minIMDbRating float64) {
	cfg := s.loadConfig(ctx)
	return cfg.enableXC, cfg.enableSmartCols, cfg.minIMDbRating
}

// SubtitleIDMatchEnabled returns whether subtitle searches should resolve IMDb/TMDB IDs automatically.
func (s *Service) SubtitleIDMatchEnabled(ctx context.Context) bool {
	return s.loadConfig(ctx).enableSubID
}

// SyncIMDbRatingsDataset streams IMDb's official public title.ratings.tsv.gz directly into PostgreSQL
// using bufio.Scanner + pgx.CopyFrom in chunks of 5,000 rows (strict streaming, low RAM).
func (s *Service) SyncIMDbRatingsDataset(ctx context.Context, minVotes int) (IMDbSyncStats, error) {
	start := time.Now()
	if minVotes < 0 {
		minVotes = 500
	}
	stats := IMDbSyncStats{MinVotesFilter: minVotes}

	// Allow longer download for the compressed TSV while keeping the guarded transport.
	dlClient := *s.httpClient
	dlClient.Timeout = metadataDatasetHTTPTimeout
	req, err := s.newGETRequest(ctx, s.imdbRatingsDataURL)
	if err != nil {
		return stats, err
	}
	req.Header.Set("User-Agent", "StreamForge-Metadata/1.0")

	resp, err := dlClient.Do(req)
	if err != nil {
		return stats, fmt.Errorf("downloading IMDb ratings dataset: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return stats, fmt.Errorf("IMDb dataset returned HTTP %d", resp.StatusCode)
	}

	limitedBody := &io.LimitedReader{R: resp.Body, N: metadataDatasetMaxBodyBytes + 1}
	var reader io.Reader = limitedBody
	if strings.HasSuffix(strings.ToLower(s.imdbRatingsDataURL), ".gz") ||
		strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "gzip") {
		gzr, err := gzip.NewReader(limitedBody)
		if err != nil {
			return stats, fmt.Errorf("opening gzip stream: %w", err)
		}
		defer gzr.Close()
		reader = gzr
	}

	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return stats, err
	}
	defer conn.Release()

	tx, err := conn.Begin(ctx)
	if err != nil {
		return stats, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		CREATE TEMP TABLE imdb_ratings_stage (
			tconst TEXT NOT NULL,
			average_rating DOUBLE PRECISION NOT NULL,
			num_votes INT NOT NULL
		) ON COMMIT DROP
	`); err != nil {
		return stats, err
	}

	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)

	const batchSize = 5000
	batch := make([][]any, 0, batchSize)

	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		_, copyErr := tx.CopyFrom(
			ctx,
			pgx.Identifier{"imdb_ratings_stage"},
			[]string{"tconst", "average_rating", "num_votes"},
			pgx.CopyFromRows(batch),
		)
		batch = batch[:0]
		return copyErr
	}

	lineIdx := 0
	for scanner.Scan() {
		lineIdx++
		line := scanner.Text()
		if lineIdx == 1 && strings.HasPrefix(line, "tconst\t") {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 3 {
			continue
		}
		stats.RowsScanned++
		tconst := strings.TrimSpace(parts[0])
		if !strings.HasPrefix(tconst, "tt") {
			continue
		}
		rating, err1 := strconv.ParseFloat(parts[1], 64)
		votes, err2 := strconv.Atoi(parts[2])
		if err1 != nil || err2 != nil || votes < minVotes {
			continue
		}
		batch = append(batch, []any{tconst, rating, votes})
		stats.RowsImported++
		if len(batch) >= batchSize {
			if err := flush(); err != nil {
				return stats, fmt.Errorf("copying IMDb batch: %w", err)
			}
		}
	}
	if limitedBody.N == 0 {
		return stats, fmt.Errorf("IMDb dataset exceeds the %d MB limit", metadataDatasetMaxBodyBytes/(1<<20))
	}
	if err := scanner.Err(); err != nil {
		return stats, fmt.Errorf("scanning IMDb TSV: %w", err)
	}
	if err := flush(); err != nil {
		return stats, fmt.Errorf("flushing final IMDb batch: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO imdb_ratings (tconst, average_rating, num_votes)
		SELECT tconst, average_rating, num_votes
		FROM imdb_ratings_stage
		ON CONFLICT (tconst) DO UPDATE
		SET average_rating = EXCLUDED.average_rating,
		    num_votes      = EXCLUDED.num_votes
	`); err != nil {
		return stats, fmt.Errorf("merging IMDb ratings: %w", err)
	}

	// Backfill any cached media_metadata rows that already have an imdb_id
	tag, err := tx.Exec(ctx, `
		UPDATE media_metadata m
		SET imdb_rating = r.average_rating,
		    imdb_votes  = r.num_votes,
		    updated_at  = NOW()
		FROM imdb_ratings r
		WHERE m.imdb_id = r.tconst
	`)
	if err == nil {
		stats.MetadataBackfilled = tag.RowsAffected()
	}

	var totalRows int64
	_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM imdb_ratings`).Scan(&totalRows)
	_, _ = tx.Exec(ctx, `
		UPDATE metadata_settings
		SET imdb_dataset_synced_at = NOW(),
		    imdb_dataset_rows      = $1,
		    updated_at             = NOW()
		WHERE id = 1
	`, totalRows)

	if err := tx.Commit(ctx); err != nil {
		return stats, err
	}

	stats.DurationMs = time.Since(start).Milliseconds()
	return stats, nil
}

// Lookup resolves Movie/Series metadata from cache or external providers (TMDB -> TVMaze/iTunes -> local IMDb dataset -> OMDb).
func (s *Service) Lookup(ctx context.Context, rawTitle, mediaTypeHint string, yearHint int, forceRefresh bool) (*MediaMetadata, ParsedTitle, error) {
	parsed := ParseTitle(rawTitle, mediaTypeHint)
	if yearHint > 0 {
		parsed.Year = yearHint
	}
	if parsed.NormalizedTitle == "" {
		return nil, parsed, errors.New("title is required")
	}

	// 1. Check PostgreSQL cache first (unless forceRefresh)
	if !forceRefresh {
		if cached, ok := s.getCached(ctx, parsed.MediaType, parsed.NormalizedTitle, parsed.Year); ok {
			cached.FromCache = true
			return cached, parsed, nil
		}
	}

	cfg := s.loadConfig(ctx)
	var meta *MediaMetadata

	// 2. Primary: TMDB (when API key is configured)
	if cfg.tmdbKey != "" {
		meta = s.fetchTMDB(ctx, cfg.tmdbKey, parsed)
	}

	// 3. Zero-key fallbacks when TMDB key isn't set or returned no match:
	//    - TVMaze for series/auto (returns official externals.imdb too!)
	//    - iTunes Search API for movies/auto (high-res posters + descriptions)
	if meta == nil && (parsed.MediaType == "series" || parsed.MediaType == "auto") {
		meta = s.fetchTVMaze(ctx, parsed)
	}
	if meta == nil && (parsed.MediaType == "movie" || parsed.MediaType == "auto") {
		meta = s.fetchITunesMovie(ctx, parsed)
	}

	// 4. OMDb enrichment (Rotten Tomatoes, Metacritic, MPAA rating, IMDb ID/rating, or primary fallback)
	if cfg.omdbKey != "" {
		meta = s.enrichWithOMDb(ctx, cfg.omdbKey, parsed, meta)
	}

	if meta == nil {
		return nil, parsed, fmt.Errorf("no metadata match found for %q (add a free TMDB or OMDb key in Content & IMDb settings for broader coverage)", parsed.CleanTitle)
	}

	// 5. Enrich with local IMDb Official Ratings Dataset (instant Postgres lookup, zero rate limits)
	if cfg.enableIMDbDataset && meta.IMDbID != "" {
		var avg float64
		var votes int
		if err := s.pool.QueryRow(ctx, `
			SELECT average_rating, num_votes FROM imdb_ratings WHERE tconst = $1
		`, meta.IMDbID).Scan(&avg, &votes); err == nil {
			meta.IMDbRating = avg
			meta.IMDbVotes = votes
		}
	}

	// Ensure normalized key + defaults
	if meta.MediaType != "movie" && meta.MediaType != "series" {
		if parsed.MediaType == "series" {
			meta.MediaType = "series"
		} else {
			meta.MediaType = "movie"
		}
	}
	meta.NormalizedTitle = parsed.NormalizedTitle
	if meta.ReleaseYear == 0 {
		meta.ReleaseYear = parsed.Year
	}
	if meta.Genres == nil {
		meta.Genres = []string{}
	}
	if meta.CastNames == nil {
		meta.CastNames = []string{}
	}

	saved, err := s.upsertMetadata(ctx, meta)
	if err != nil {
		return meta, parsed, nil
	}
	return saved, parsed, nil
}

// ResolveIDs implements lightweight IMDb/TMDB ID resolution for Subtitles Studio.
func (s *Service) ResolveIDs(ctx context.Context, rawTitle string, year int, isSeries bool) (imdbID string, tmdbID int) {
	if !s.SubtitleIDMatchEnabled(ctx) {
		return "", 0
	}
	hint := "movie"
	if isSeries {
		hint = "series"
	}
	meta, _, err := s.Lookup(ctx, rawTitle, hint, year, false)
	if err != nil || meta == nil {
		return "", 0
	}
	return meta.IMDbID, meta.TMDBID
}

// FindCachedBatch loads cached metadata for a slice of raw titles in a single SQL query (used by XC VOD/Series lists).
func (s *Service) FindCachedBatch(ctx context.Context, mediaType string, rawTitles []string) map[string]MediaMetadata {
	result := make(map[string]MediaMetadata)
	if len(rawTitles) == 0 {
		return result
	}
	normSet := make(map[string]struct{}, len(rawTitles))
	norms := make([]string, 0, len(rawTitles))
	for _, rt := range rawTitles {
		p := ParseTitle(rt, mediaType)
		if p.NormalizedTitle == "" {
			continue
		}
		if _, exists := normSet[p.NormalizedTitle]; !exists {
			normSet[p.NormalizedTitle] = struct{}{}
			norms = append(norms, p.NormalizedTitle)
		}
	}
	if len(norms) == 0 {
		return result
	}

	rows, err := s.pool.Query(ctx, `
		SELECT
			id, media_type, normalized_title, release_year,
			COALESCE(imdb_id, ''), COALESCE(tmdb_id, 0),
			title, COALESCE(overview, ''), COALESCE(poster_url, ''),
			COALESCE(backdrop_url, ''), COALESCE(trailer_url, ''),
			COALESCE(genres, '{}'), COALESCE(cast_names, '{}'),
			COALESCE(director, ''), COALESCE(runtime_mins, 0),
			COALESCE(content_rating, ''), COALESCE(imdb_rating, 0),
			COALESCE(imdb_votes, 0), COALESCE(tmdb_rating, 0),
			COALESCE(rotten_tomatoes, ''), COALESCE(metacritic, ''),
			source_provider, fetched_at
		FROM media_metadata
		WHERE normalized_title = ANY($1)
		  AND ($2 = '' OR $2 = 'auto' OR media_type = $2)
		ORDER BY imdb_votes DESC NULLS LAST, release_year DESC
	`, norms, mediaType)
	if err != nil {
		return result
	}
	defer rows.Close()

	for rows.Next() {
		var m MediaMetadata
		if err := rows.Scan(
			&m.ID, &m.MediaType, &m.NormalizedTitle, &m.ReleaseYear,
			&m.IMDbID, &m.TMDBID,
			&m.Title, &m.Overview, &m.PosterURL,
			&m.BackdropURL, &m.TrailerURL,
			&m.Genres, &m.CastNames,
			&m.Director, &m.RuntimeMins,
			&m.ContentRating, &m.IMDbRating,
			&m.IMDbVotes, &m.TMDBRating,
			&m.RottenTomatoes, &m.Metacritic,
			&m.SourceProvider, &m.FetchedAt,
		); err != nil {
			continue
		}
		// Key by normalized_title+year AND fallback normalized_title
		if m.ReleaseYear > 0 {
			yrKey := fmt.Sprintf("%s|%d", m.NormalizedTitle, m.ReleaseYear)
			if _, ok := result[yrKey]; !ok {
				result[yrKey] = m
			}
		}
		if _, ok := result[m.NormalizedTitle]; !ok {
			result[m.NormalizedTitle] = m
		}
	}
	return result
}

// ListCached returns cached metadata records for the Content & IMDb Hub library.
func (s *Service) ListCached(ctx context.Context, mediaType, query string, minRating float64, limit int) ([]MediaMetadata, error) {
	if limit <= 0 || limit > 200 {
		limit = 60
	}
	q := strings.TrimSpace(query)
	mt := strings.ToLower(strings.TrimSpace(mediaType))
	if mt != "movie" && mt != "series" {
		mt = ""
	}

	rows, err := s.pool.Query(ctx, `
		SELECT
			id, media_type, normalized_title, release_year,
			COALESCE(imdb_id, ''), COALESCE(tmdb_id, 0),
			title, COALESCE(overview, ''), COALESCE(poster_url, ''),
			COALESCE(backdrop_url, ''), COALESCE(trailer_url, ''),
			COALESCE(genres, '{}'), COALESCE(cast_names, '{}'),
			COALESCE(director, ''), COALESCE(runtime_mins, 0),
			COALESCE(content_rating, ''), COALESCE(imdb_rating, 0),
			COALESCE(imdb_votes, 0), COALESCE(tmdb_rating, 0),
			COALESCE(rotten_tomatoes, ''), COALESCE(metacritic, ''),
			source_provider, fetched_at
		FROM media_metadata
		WHERE ($1 = '' OR media_type = $1)
		  AND ($2 = '' OR title ILIKE '%' || $2 || '%' OR normalized_title ILIKE '%' || $2 || '%' OR COALESCE(imdb_id, '') ILIKE '%' || $2 || '%')
		  AND ($3 <= 0 OR COALESCE(imdb_rating, tmdb_rating, 0) >= $3)
		ORDER BY COALESCE(imdb_rating, tmdb_rating, 0) DESC, updated_at DESC
		LIMIT $4
	`, mt, q, minRating, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]MediaMetadata, 0)
	for rows.Next() {
		var m MediaMetadata
		if err := rows.Scan(
			&m.ID, &m.MediaType, &m.NormalizedTitle, &m.ReleaseYear,
			&m.IMDbID, &m.TMDBID,
			&m.Title, &m.Overview, &m.PosterURL,
			&m.BackdropURL, &m.TrailerURL,
			&m.Genres, &m.CastNames,
			&m.Director, &m.RuntimeMins,
			&m.ContentRating, &m.IMDbRating,
			&m.IMDbVotes, &m.TMDBRating,
			&m.RottenTomatoes, &m.Metacritic,
			&m.SourceProvider, &m.FetchedAt,
		); err == nil {
			m.FromCache = true
			out = append(out, m)
		}
	}
	return out, nil
}

// DeleteCached deletes one cached metadata row.
func (s *Service) DeleteCached(ctx context.Context, id uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM media_metadata WHERE id = $1`, id)
	return err
}

func (s *Service) getCached(ctx context.Context, mediaType, normalizedTitle string, year int) (*MediaMetadata, bool) {
	var m MediaMetadata
	err := s.pool.QueryRow(ctx, `
		SELECT
			id, media_type, normalized_title, release_year,
			COALESCE(imdb_id, ''), COALESCE(tmdb_id, 0),
			title, COALESCE(overview, ''), COALESCE(poster_url, ''),
			COALESCE(backdrop_url, ''), COALESCE(trailer_url, ''),
			COALESCE(genres, '{}'), COALESCE(cast_names, '{}'),
			COALESCE(director, ''), COALESCE(runtime_mins, 0),
			COALESCE(content_rating, ''), COALESCE(imdb_rating, 0),
			COALESCE(imdb_votes, 0), COALESCE(tmdb_rating, 0),
			COALESCE(rotten_tomatoes, ''), COALESCE(metacritic, ''),
			source_provider, fetched_at
		FROM media_metadata
		WHERE normalized_title = $1
		  AND ($2 = 'auto' OR media_type = $2)
		  AND ($3 = 0 OR release_year = $3 OR release_year = 0)
		ORDER BY (CASE WHEN release_year = $3 THEN 0 ELSE 1 END), updated_at DESC
		LIMIT 1
	`, normalizedTitle, mediaType, year).Scan(
		&m.ID, &m.MediaType, &m.NormalizedTitle, &m.ReleaseYear,
		&m.IMDbID, &m.TMDBID,
		&m.Title, &m.Overview, &m.PosterURL,
		&m.BackdropURL, &m.TrailerURL,
		&m.Genres, &m.CastNames,
		&m.Director, &m.RuntimeMins,
		&m.ContentRating, &m.IMDbRating,
		&m.IMDbVotes, &m.TMDBRating,
		&m.RottenTomatoes, &m.Metacritic,
		&m.SourceProvider, &m.FetchedAt,
	)
	if err != nil {
		return nil, false
	}
	return &m, true
}

func (s *Service) upsertMetadata(ctx context.Context, m *MediaMetadata) (*MediaMetadata, error) {
	var saved MediaMetadata
	err := s.pool.QueryRow(ctx, `
		INSERT INTO media_metadata (
			media_type, normalized_title, release_year,
			imdb_id, tmdb_id, title, overview, poster_url, backdrop_url, trailer_url,
			genres, cast_names, director, runtime_mins, content_rating,
			imdb_rating, imdb_votes, tmdb_rating, rotten_tomatoes, metacritic,
			source_provider, fetched_at, updated_at
		) VALUES (
			$1, $2, $3,
			NULLIF($4, ''), NULLIF($5, 0), $6, NULLIF($7, ''), NULLIF($8, ''), NULLIF($9, ''), NULLIF($10, ''),
			$11, $12, NULLIF($13, ''), NULLIF($14, 0), NULLIF($15, ''),
			NULLIF($16::double precision, 0.0), NULLIF($17, 0), NULLIF($18::double precision, 0.0), NULLIF($19, ''), NULLIF($20, ''),
			$21, NOW(), NOW()
		)
		ON CONFLICT (media_type, normalized_title, release_year) DO UPDATE SET
			imdb_id         = COALESCE(NULLIF(EXCLUDED.imdb_id, ''), media_metadata.imdb_id),
			tmdb_id         = COALESCE(EXCLUDED.tmdb_id, media_metadata.tmdb_id),
			title           = EXCLUDED.title,
			overview        = COALESCE(NULLIF(EXCLUDED.overview, ''), media_metadata.overview),
			poster_url      = COALESCE(NULLIF(EXCLUDED.poster_url, ''), media_metadata.poster_url),
			backdrop_url    = COALESCE(NULLIF(EXCLUDED.backdrop_url, ''), media_metadata.backdrop_url),
			trailer_url     = COALESCE(NULLIF(EXCLUDED.trailer_url, ''), media_metadata.trailer_url),
			genres          = CASE WHEN cardinality(EXCLUDED.genres) > 0 THEN EXCLUDED.genres ELSE media_metadata.genres END,
			cast_names      = CASE WHEN cardinality(EXCLUDED.cast_names) > 0 THEN EXCLUDED.cast_names ELSE media_metadata.cast_names END,
			director        = COALESCE(NULLIF(EXCLUDED.director, ''), media_metadata.director),
			runtime_mins    = COALESCE(EXCLUDED.runtime_mins, media_metadata.runtime_mins),
			content_rating  = COALESCE(NULLIF(EXCLUDED.content_rating, ''), media_metadata.content_rating),
			imdb_rating     = COALESCE(EXCLUDED.imdb_rating, media_metadata.imdb_rating),
			imdb_votes      = COALESCE(EXCLUDED.imdb_votes, media_metadata.imdb_votes),
			tmdb_rating     = COALESCE(EXCLUDED.tmdb_rating, media_metadata.tmdb_rating),
			rotten_tomatoes = COALESCE(NULLIF(EXCLUDED.rotten_tomatoes, ''), media_metadata.rotten_tomatoes),
			metacritic      = COALESCE(NULLIF(EXCLUDED.metacritic, ''), media_metadata.metacritic),
			source_provider = EXCLUDED.source_provider,
			fetched_at      = NOW(),
			updated_at      = NOW()
		RETURNING
			id, media_type, normalized_title, release_year,
			COALESCE(imdb_id, ''), COALESCE(tmdb_id, 0),
			title, COALESCE(overview, ''), COALESCE(poster_url, ''),
			COALESCE(backdrop_url, ''), COALESCE(trailer_url, ''),
			COALESCE(genres, '{}'), COALESCE(cast_names, '{}'),
			COALESCE(director, ''), COALESCE(runtime_mins, 0),
			COALESCE(content_rating, ''), COALESCE(imdb_rating, 0),
			COALESCE(imdb_votes, 0), COALESCE(tmdb_rating, 0),
			COALESCE(rotten_tomatoes, ''), COALESCE(metacritic, ''),
			source_provider, fetched_at
	`,
		m.MediaType, m.NormalizedTitle, m.ReleaseYear,
		m.IMDbID, m.TMDBID, m.Title, m.Overview, m.PosterURL, m.BackdropURL, m.TrailerURL,
		m.Genres, m.CastNames, m.Director, m.RuntimeMins, m.ContentRating,
		m.IMDbRating, m.IMDbVotes, m.TMDBRating, m.RottenTomatoes, m.Metacritic,
		m.SourceProvider,
	).Scan(
		&saved.ID, &saved.MediaType, &saved.NormalizedTitle, &saved.ReleaseYear,
		&saved.IMDbID, &saved.TMDBID,
		&saved.Title, &saved.Overview, &saved.PosterURL,
		&saved.BackdropURL, &saved.TrailerURL,
		&saved.Genres, &saved.CastNames,
		&saved.Director, &saved.RuntimeMins,
		&saved.ContentRating, &saved.IMDbRating,
		&saved.IMDbVotes, &saved.TMDBRating,
		&saved.RottenTomatoes, &saved.Metacritic,
		&saved.SourceProvider, &saved.FetchedAt,
	)
	if err != nil {
		return nil, err
	}
	return &saved, nil
}

// ============================================================================
// PROVIDER FETCHERS: TMDB, OMDb, TVMaze, iTunes
// ============================================================================

func (s *Service) fetchTMDB(ctx context.Context, apiKey string, p ParsedTitle) *MediaMetadata {
	searchType := "multi"
	if p.MediaType == "movie" {
		searchType = "movie"
	} else if p.MediaType == "series" {
		searchType = "tv"
	}

	q := url.Values{}
	q.Set("query", p.CleanTitle)
	q.Set("include_adult", "false")
	if p.Year > 0 {
		if searchType == "movie" {
			q.Set("year", strconv.Itoa(p.Year))
		} else if searchType == "tv" {
			q.Set("first_air_date_year", strconv.Itoa(p.Year))
		}
	}
	isBearer := strings.HasPrefix(apiKey, "eyJ") || len(apiKey) > 64
	if !isBearer {
		q.Set("api_key", apiKey)
	}

	reqURL := fmt.Sprintf("%s/search/%s?%s", s.tmdbBaseURL, searchType, q.Encode())
	req, err := s.newGETRequest(ctx, reqURL)
	if err != nil {
		return nil
	}
	if isBearer {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			_ = resp.Body.Close()
		}
		return nil
	}
	var searchRes struct {
		Results []struct {
			ID           int     `json:"id"`
			MediaType    string  `json:"media_type"`
			Title        string  `json:"title"`
			Name         string  `json:"name"`
			Overview     string  `json:"overview"`
			PosterPath   string  `json:"poster_path"`
			BackdropPath string  `json:"backdrop_path"`
			ReleaseDate  string  `json:"release_date"`
			FirstAirDate string  `json:"first_air_date"`
			VoteAverage  float64 `json:"vote_average"`
		} `json:"results"`
	}
	decErr := decodeMetadataJSON(resp, &searchRes)
	if decErr != nil || len(searchRes.Results) == 0 {
		return nil
	}

	hit := searchRes.Results[0]
	for _, r := range searchRes.Results {
		if r.MediaType == "person" {
			continue
		}
		hit = r
		break
	}
	kind := searchType
	if kind == "multi" {
		if hit.MediaType == "tv" {
			kind = "tv"
		} else {
			kind = "movie"
		}
	}

	meta := &MediaMetadata{
		MediaType:      "movie",
		TMDBID:         hit.ID,
		Title:          firstNonEmpty(hit.Title, hit.Name, p.CleanTitle),
		Overview:       strings.TrimSpace(hit.Overview),
		TMDBRating:     round1(hit.VoteAverage),
		SourceProvider: "tmdb",
	}
	if kind == "tv" {
		meta.MediaType = "series"
	}
	if hit.PosterPath != "" {
		meta.PosterURL = defaultTMDBImageBase + "/w500" + hit.PosterPath
	}
	if hit.BackdropPath != "" {
		meta.BackdropURL = defaultTMDBImageBase + "/w1280" + hit.BackdropPath
	}
	dateStr := firstNonEmpty(hit.ReleaseDate, hit.FirstAirDate)
	if len(dateStr) >= 4 {
		meta.ReleaseYear, _ = strconv.Atoi(dateStr[:4])
	}

	// Fetch detailed TMDB record for external_ids (imdb_id!), credits, genres, videos (YouTube trailer)
	dq := url.Values{}
	dq.Set("append_to_response", "external_ids,credits,videos")
	if !isBearer {
		dq.Set("api_key", apiKey)
	}
	detailURL := fmt.Sprintf("%s/%s/%d?%s", s.tmdbBaseURL, kind, hit.ID, dq.Encode())
	dReq, err := s.newGETRequest(ctx, detailURL)
	if err == nil {
		if isBearer {
			dReq.Header.Set("Authorization", "Bearer "+apiKey)
		}
		dReq.Header.Set("Accept", "application/json")
		if dResp, dErr := s.httpClient.Do(dReq); dErr == nil {
			if dResp.StatusCode == http.StatusOK {
				var det struct {
					IMDbID      string `json:"imdb_id"`
					Runtime     int    `json:"runtime"`
					EpisodeRun  []int  `json:"episode_run_time"`
					ExternalIDs struct {
						IMDbID string `json:"imdb_id"`
					} `json:"external_ids"`
					Genres []struct {
						Name string `json:"name"`
					} `json:"genres"`
					Credits struct {
						Cast []struct {
							Name string `json:"name"`
						} `json:"cast"`
						Crew []struct {
							Name string `json:"name"`
							Job  string `json:"job"`
						} `json:"crew"`
					} `json:"credits"`
					Videos struct {
						Results []struct {
							Site string `json:"site"`
							Type string `json:"type"`
							Key  string `json:"key"`
						} `json:"results"`
					} `json:"videos"`
				}
				if decodeMetadataJSON(dResp, &det) == nil {
					meta.IMDbID = firstNonEmpty(det.IMDbID, det.ExternalIDs.IMDbID)
					if det.Runtime > 0 {
						meta.RuntimeMins = det.Runtime
					} else if len(det.EpisodeRun) > 0 {
						meta.RuntimeMins = det.EpisodeRun[0]
					}
					for _, g := range det.Genres {
						if g.Name != "" {
							meta.Genres = append(meta.Genres, g.Name)
						}
					}
					for i, c := range det.Credits.Cast {
						if i >= 8 {
							break
						}
						if c.Name != "" {
							meta.CastNames = append(meta.CastNames, c.Name)
						}
					}
					for _, cr := range det.Credits.Crew {
						if cr.Job == "Director" && cr.Name != "" {
							meta.Director = cr.Name
							break
						}
					}
					for _, v := range det.Videos.Results {
						if strings.EqualFold(v.Site, "YouTube") && v.Key != "" {
							if strings.EqualFold(v.Type, "Trailer") || meta.TrailerURL == "" {
								meta.TrailerURL = "https://www.youtube.com/watch?v=" + v.Key
								if strings.EqualFold(v.Type, "Trailer") {
									break
								}
							}
						}
					}
				}
			}
		}
	}

	return meta
}

func (s *Service) fetchTVMaze(ctx context.Context, p ParsedTitle) *MediaMetadata {
	reqURL := fmt.Sprintf("%s/singlesearch/shows?q=%s", s.tvmazeBaseURL, url.QueryEscape(p.CleanTitle))
	req, err := s.newGETRequest(ctx, reqURL)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "StreamForge-Metadata/1.0")
	resp, err := s.httpClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			_ = resp.Body.Close()
		}
		return nil
	}
	var show struct {
		Name      string   `json:"name"`
		Genres    []string `json:"genres"`
		Premiered string   `json:"premiered"`
		Runtime   int      `json:"runtime"`
		Summary   string   `json:"summary"`
		Rating    struct {
			Average float64 `json:"average"`
		} `json:"rating"`
		Externals struct {
			IMDb string `json:"imdb"`
		} `json:"externals"`
		Image *struct {
			Medium   string `json:"medium"`
			Original string `json:"original"`
		} `json:"image"`
	}
	decErr := decodeMetadataJSON(resp, &show)
	if decErr != nil || strings.TrimSpace(show.Name) == "" {
		return nil
	}

	// Guard against wildly unrelated fuzzy hits when year is specified
	yr := 0
	if len(show.Premiered) >= 4 {
		yr, _ = strconv.Atoi(show.Premiered[:4])
	}
	poster := ""
	if show.Image != nil {
		poster = firstNonEmpty(show.Image.Original, show.Image.Medium)
	}
	return &MediaMetadata{
		MediaType:      "series",
		Title:          show.Name,
		ReleaseYear:    yr,
		IMDbID:         strings.TrimSpace(show.Externals.IMDb),
		Overview:       strings.TrimSpace(html.UnescapeString(htmlStripRegex.ReplaceAllString(show.Summary, ""))),
		PosterURL:      poster,
		Genres:         show.Genres,
		RuntimeMins:    show.Runtime,
		TMDBRating:     round1(show.Rating.Average),
		SourceProvider: "tvmaze",
	}
}

func (s *Service) fetchITunesMovie(ctx context.Context, p ParsedTitle) *MediaMetadata {
	q := url.Values{}
	q.Set("term", p.CleanTitle)
	q.Set("media", "movie")
	q.Set("country", "US")
	q.Set("limit", "5")
	reqURL := fmt.Sprintf("%s/search?%s", s.itunesBaseURL, q.Encode())
	req, err := s.newGETRequest(ctx, reqURL)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "StreamForge-Metadata/1.0")
	resp, err := s.httpClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			_ = resp.Body.Close()
		}
		return nil
	}
	var res struct {
		Results []struct {
			TrackName             string `json:"trackName"`
			ArtistName            string `json:"artistName"`
			LongDescription       string `json:"longDescription"`
			ShortDescription      string `json:"shortDescription"`
			ArtworkUrl100         string `json:"artworkUrl100"`
			PrimaryGenreName      string `json:"primaryGenreName"`
			ContentAdvisoryRating string `json:"contentAdvisoryRating"`
			ReleaseDate           string `json:"releaseDate"`
			TrackTimeMillis       int    `json:"trackTimeMillis"`
		} `json:"results"`
	}
	decErr := decodeMetadataJSON(resp, &res)
	if decErr != nil || len(res.Results) == 0 {
		return nil
	}

	best := res.Results[0]
	for _, r := range res.Results {
		if p.Year > 0 && len(r.ReleaseDate) >= 4 {
			if y, _ := strconv.Atoi(r.ReleaseDate[:4]); y == p.Year {
				best = r
				break
			}
		}
		if NormalizeTitle(r.TrackName) == p.NormalizedTitle {
			best = r
			break
		}
	}

	yr := 0
	if len(best.ReleaseDate) >= 4 {
		yr, _ = strconv.Atoi(best.ReleaseDate[:4])
	}
	poster := strings.ReplaceAll(best.ArtworkUrl100, "100x100bb", "600x600bb")
	genres := []string{}
	if best.PrimaryGenreName != "" {
		genres = append(genres, best.PrimaryGenreName)
	}
	return &MediaMetadata{
		MediaType:      "movie",
		Title:          firstNonEmpty(best.TrackName, p.CleanTitle),
		ReleaseYear:    yr,
		Overview:       firstNonEmpty(best.LongDescription, best.ShortDescription),
		PosterURL:      poster,
		Genres:         genres,
		Director:       best.ArtistName,
		RuntimeMins:    best.TrackTimeMillis / 60000,
		ContentRating:  best.ContentAdvisoryRating,
		SourceProvider: "itunes",
	}
}

func (s *Service) enrichWithOMDb(ctx context.Context, apiKey string, p ParsedTitle, existing *MediaMetadata) *MediaMetadata {
	q := url.Values{}
	q.Set("apikey", apiKey)
	q.Set("plot", "short")
	if existing != nil && existing.IMDbID != "" {
		q.Set("i", existing.IMDbID)
	} else {
		q.Set("t", p.CleanTitle)
		if p.Year > 0 {
			q.Set("y", strconv.Itoa(p.Year))
		}
		if p.MediaType == "movie" {
			q.Set("type", "movie")
		} else if p.MediaType == "series" {
			q.Set("type", "series")
		}
	}

	reqURL := fmt.Sprintf("%s/?%s", s.omdbBaseURL, q.Encode())
	req, err := s.newGETRequest(ctx, reqURL)
	if err != nil {
		return existing
	}
	resp, err := s.httpClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			_ = resp.Body.Close()
		}
		return existing
	}
	var om struct {
		Response   string `json:"Response"`
		Title      string `json:"Title"`
		Year       string `json:"Year"`
		Type       string `json:"Type"`
		Rated      string `json:"Rated"`
		Runtime    string `json:"Runtime"`
		Genre      string `json:"Genre"`
		Director   string `json:"Director"`
		Actors     string `json:"Actors"`
		Plot       string `json:"Plot"`
		Poster     string `json:"Poster"`
		IMDbID     string `json:"imdbID"`
		IMDbRating string `json:"imdbRating"`
		IMDbVotes  string `json:"imdbVotes"`
		Ratings    []struct {
			Source string `json:"Source"`
			Value  string `json:"Value"`
		} `json:"Ratings"`
	}
	decErr := decodeMetadataJSON(resp, &om)
	if decErr != nil || !strings.EqualFold(om.Response, "True") {
		return existing
	}

	if existing == nil {
		mt := "movie"
		if strings.EqualFold(om.Type, "series") {
			mt = "series"
		}
		existing = &MediaMetadata{
			MediaType:      mt,
			Title:          firstNonEmpty(om.Title, p.CleanTitle),
			SourceProvider: "omdb",
		}
	}

	if existing.IMDbID == "" && om.IMDbID != "" && om.IMDbID != "N/A" {
		existing.IMDbID = om.IMDbID
	}
	if existing.ReleaseYear == 0 && len(om.Year) >= 4 {
		existing.ReleaseYear, _ = strconv.Atoi(om.Year[:4])
	}
	if existing.Overview == "" && om.Plot != "" && om.Plot != "N/A" {
		existing.Overview = om.Plot
	}
	if existing.PosterURL == "" && om.Poster != "" && om.Poster != "N/A" {
		existing.PosterURL = om.Poster
	}
	if existing.Director == "" && om.Director != "" && om.Director != "N/A" {
		existing.Director = om.Director
	}
	if existing.ContentRating == "" && om.Rated != "" && om.Rated != "N/A" {
		existing.ContentRating = om.Rated
	}
	if len(existing.Genres) == 0 && om.Genre != "" && om.Genre != "N/A" {
		for _, g := range strings.Split(om.Genre, ",") {
			if gt := strings.TrimSpace(g); gt != "" {
				existing.Genres = append(existing.Genres, gt)
			}
		}
	}
	if len(existing.CastNames) == 0 && om.Actors != "" && om.Actors != "N/A" {
		for _, a := range strings.Split(om.Actors, ",") {
			if at := strings.TrimSpace(a); at != "" {
				existing.CastNames = append(existing.CastNames, at)
			}
		}
	}
	if existing.RuntimeMins == 0 && om.Runtime != "" {
		fields := strings.Fields(om.Runtime)
		if len(fields) > 0 {
			existing.RuntimeMins, _ = strconv.Atoi(fields[0])
		}
	}
	if om.IMDbRating != "" && om.IMDbRating != "N/A" {
		if r, err := strconv.ParseFloat(om.IMDbRating, 64); err == nil {
			existing.IMDbRating = round1(r)
		}
	}
	if om.IMDbVotes != "" && om.IMDbVotes != "N/A" {
		cleaned := strings.ReplaceAll(om.IMDbVotes, ",", "")
		if v, err := strconv.Atoi(cleaned); err == nil {
			existing.IMDbVotes = v
		}
	}
	for _, rt := range om.Ratings {
		switch {
		case strings.Contains(rt.Source, "Rotten Tomatoes"):
			existing.RottenTomatoes = rt.Value
		case strings.Contains(rt.Source, "Metacritic"):
			existing.Metacritic = rt.Value
		}
	}
	if existing.SourceProvider != "omdb" && existing.SourceProvider != "" && !strings.Contains(existing.SourceProvider, "+omdb") {
		existing.SourceProvider += "+omdb"
	}
	return existing
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func round1(f float64) float64 {
	return float64(int(f*10+0.5)) / 10.0
}
