package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	maxXCSourceCatalogItems = 100000
	// Fuzzy candidates are never auto-approved, so this threshold can catch
	// common provider punctuation/typo drift while still requiring review.
	fuzzyCatalogMatchMin = 0.76
)

// CatalogSourceItemInput is the safe, normalized subset of an XC catalog item
// needed to match it to a curated catalog item. It intentionally excludes URLs
// that could contain credentials or direct stream paths.
type CatalogSourceItemInput struct {
	MediaType   string
	UpstreamID  string
	CategoryID  string
	Title       string
	ReleaseYear int
	IMDbID      string
	TMDBID      int
	PosterURL   string
	Overview    string
}

type CatalogMatch struct {
	ID            uuid.UUID `json:"id"`
	CatalogItemID uuid.UUID `json:"catalog_item_id"`
	SourceID      uuid.UUID `json:"source_id"`
	SourceItemID  uuid.UUID `json:"source_item_id"`
	MediaType     string    `json:"media_type"`
	UpstreamID    string    `json:"upstream_id"`
	CatalogTitle  string    `json:"catalog_title"`
	SourceTitle   string    `json:"source_title"`
	ReleaseYear   int       `json:"release_year"`
	PosterURL     string    `json:"poster_url,omitempty"`
	MatchMethod   string    `json:"match_method"`
	MatchScore    float64   `json:"match_score"`
	IsApproved    bool      `json:"is_approved"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type CatalogMatchResult struct {
	ThreadID     uuid.UUID `json:"thread_id"`
	SourceID     uuid.UUID `json:"source_id"`
	SourceItems  int       `json:"source_items"`
	CatalogItems int       `json:"catalog_items"`
	Matched      int       `json:"matched"`
	Approved     int       `json:"approved"`
	NeedsReview  int       `json:"needs_review"`
	Unmatched    int       `json:"unmatched"`
	MatchedAt    time.Time `json:"matched_at"`
}

type CatalogPlaybackItem struct {
	CatalogItemID uuid.UUID `json:"catalog_item_id"`
	MediaType     string    `json:"media_type"`
	UpstreamID    string    `json:"upstream_id"`
	Title         string    `json:"title"`
	ReleaseYear   int       `json:"release_year"`
	Overview      string    `json:"overview,omitempty"`
	PosterURL     string    `json:"poster_url,omitempty"`
	MatchMethod   string    `json:"match_method"`
	MatchScore    float64   `json:"match_score"`
}

// ParseXCSourceCatalogPayload converts an XC movie or series array into a
// bounded, URL-free cache representation.
func ParseXCSourceCatalogPayload(raw []byte, mediaType string) ([]CatalogSourceItemInput, error) {
	if mediaType != "movie" && mediaType != "series" {
		return nil, errors.New("media type must be movie or series")
	}
	var entries []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, errors.New("XC catalog was not a JSON array")
	}
	items := make([]CatalogSourceItemInput, 0, minInt(len(entries), maxXCSourceCatalogItems))
	seen := make(map[string]struct{}, len(entries))
	for _, obj := range entries {
		idKey := "stream_id"
		if mediaType == "series" {
			idKey = "series_id"
		}
		upstreamID := stringValue(obj, idKey, "id")
		title := stringValue(obj, "name", "title")
		if upstreamID == "" || title == "" {
			continue
		}
		if _, ok := seen[upstreamID]; ok {
			continue
		}
		seen[upstreamID] = struct{}{}
		year := intValue(obj, "year")
		if year == 0 {
			released := stringValue(obj, "releaseDate", "release_date", "first_aired")
			if len(released) >= 4 {
				year, _ = strconv.Atoi(released[:4])
			}
		}
		if year == 0 {
			year = ParseTitle(title, mediaType).Year
		}
		tmdbID := intValue(obj, "tmdb_id", "tmdb")
		poster := safeCatalogURL(stringValue(obj, "stream_icon", "cover", "movie_image", "poster_url", "poster"))
		items = append(items, CatalogSourceItemInput{
			MediaType:   mediaType,
			UpstreamID:  upstreamID,
			CategoryID:  stringValue(obj, "category_id"),
			Title:       title,
			ReleaseYear: year,
			IMDbID:      strings.TrimSpace(stringValue(obj, "imdb_id", "imdb")),
			TMDBID:      tmdbID,
			PosterURL:   poster,
			Overview:    stringValue(obj, "plot", "overview", "description"),
		})
		if len(items) >= maxXCSourceCatalogItems {
			break
		}
	}
	return items, nil
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// GetCatalogThread returns a thread definition without exposing encrypted feed URLs.
func (s *Service) GetCatalogThread(ctx context.Context, threadID uuid.UUID) (CatalogThread, error) {
	thread, err := s.loadCatalogThread(ctx, threadID)
	return thread.CatalogThread, err
}

// MatchCatalogThread refreshes the safe source cache and creates one best match
// per curated item. Explicit IDs and exact title/year matches are approved by
// default; fuzzy matches remain visible for operator review.
func (s *Service) MatchCatalogThread(ctx context.Context, threadID, sourceID uuid.UUID, sourceItems []CatalogSourceItemInput, autoApproveExact bool) (CatalogMatchResult, error) {
	thread, err := s.loadCatalogThread(ctx, threadID)
	if err != nil {
		return CatalogMatchResult{}, err
	}
	if len(sourceItems) == 0 {
		return CatalogMatchResult{}, errors.New("source catalog returned no supported items")
	}
	for _, item := range sourceItems {
		if item.MediaType != "movie" && item.MediaType != "series" || item.UpstreamID == "" || item.Title == "" {
			return CatalogMatchResult{}, errors.New("source catalog contains an invalid item")
		}
		if thread.MediaType != "mixed" && item.MediaType != thread.MediaType {
			return CatalogMatchResult{}, fmt.Errorf("source catalog contains %s items but thread expects %s", item.MediaType, thread.MediaType)
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return CatalogMatchResult{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	mediaTypes := []string{thread.MediaType}
	if thread.MediaType == "mixed" {
		mediaTypes = []string{"movie", "series"}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM catalog_source_items WHERE source_id = $1 AND media_type = ANY($2)`, sourceID, mediaTypes); err != nil {
		return CatalogMatchResult{}, err
	}
	rows := make([][]any, len(sourceItems))
	for i, item := range sourceItems {
		parsed := ParseTitle(item.Title, item.MediaType)
		normalizedTitle := parsed.NormalizedTitle
		releaseYear := item.ReleaseYear
		if releaseYear == 0 {
			releaseYear = parsed.Year
		}
		rows[i] = []any{sourceID, item.MediaType, item.UpstreamID, item.CategoryID, item.Title,
			normalizedTitle, releaseYear, item.IMDbID, item.TMDBID,
			item.PosterURL, item.Overview}
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"catalog_source_items"},
		[]string{"source_id", "media_type", "upstream_id", "category_id", "title", "normalized_title", "release_year", "imdb_id", "tmdb_id", "poster_url", "overview"},
		pgx.CopyFromRows(rows)); err != nil {
		return CatalogMatchResult{}, err
	}

	sourceByID, err := loadSourceMatchItems(ctx, tx, sourceID, mediaTypes)
	if err != nil {
		return CatalogMatchResult{}, err
	}
	curatedRows, err := tx.Query(ctx, `
		SELECT id, media_type, title, release_year, raw_payload
		FROM catalog_thread_items WHERE thread_id = $1 ORDER BY rank, title
	`, threadID)
	if err != nil {
		return CatalogMatchResult{}, err
	}
	defer curatedRows.Close()

	type curatedItem struct {
		id         uuid.UUID
		mediaType  string
		title      string
		year       int
		rawPayload []byte
	}
	curated := make([]curatedItem, 0)
	for curatedRows.Next() {
		var item curatedItem
		if err := curatedRows.Scan(&item.id, &item.mediaType, &item.title, &item.year, &item.rawPayload); err != nil {
			return CatalogMatchResult{}, err
		}
		curated = append(curated, item)
	}
	if err := curatedRows.Err(); err != nil {
		return CatalogMatchResult{}, err
	}

	if _, err := tx.Exec(ctx, `
		DELETE FROM catalog_item_matches m USING catalog_thread_items ci
		WHERE m.catalog_item_id = ci.id AND ci.thread_id = $1 AND m.source_id = $2
	`, threadID, sourceID); err != nil {
		return CatalogMatchResult{}, err
	}
	matches := make([][]any, 0, len(curated))
	approved, review := 0, 0
	for _, item := range curated {
		candidate, method, score := findCatalogMatch(item.mediaType, item.title, item.year, item.rawPayload, sourceByID)
		if candidate == nil {
			continue
		}
		isApproved := autoApproveExact && method != "fuzzy_title"
		if isApproved {
			approved++
		} else {
			review++
		}
		matches = append(matches, []any{item.id, sourceID, candidate.id, method, score, isApproved})
	}
	if len(matches) > 0 {
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"catalog_item_matches"},
			[]string{"catalog_item_id", "source_id", "source_item_id", "match_method", "match_score", "is_approved"},
			pgx.CopyFromRows(matches)); err != nil {
			return CatalogMatchResult{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return CatalogMatchResult{}, err
	}

	now := time.Now().UTC()
	return CatalogMatchResult{
		ThreadID:     threadID,
		SourceID:     sourceID,
		SourceItems:  len(sourceItems),
		CatalogItems: len(curated),
		Matched:      len(matches),
		Approved:     approved,
		NeedsReview:  review,
		Unmatched:    len(curated) - len(matches),
		MatchedAt:    now,
	}, nil
}

type sourceMatchItem struct {
	id         uuid.UUID
	mediaType  string
	upstreamID string
	title      string
	normalized string
	year       int
	imdbID     string
	tmdbID     int
	posterURL  string
}

type sourceMatchIndex struct {
	byIMDb map[string][]sourceMatchItem
	byTMDB map[int][]sourceMatchItem
	byKey  map[string][]sourceMatchItem
	all    []sourceMatchItem
}

func loadSourceMatchItems(ctx context.Context, tx pgx.Tx, sourceID uuid.UUID, mediaTypes []string) (sourceMatchIndex, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, media_type, upstream_id, title, normalized_title, release_year, imdb_id, tmdb_id, poster_url
		FROM catalog_source_items WHERE source_id = $1 AND media_type = ANY($2)
	`, sourceID, mediaTypes)
	if err != nil {
		return sourceMatchIndex{}, err
	}
	defer rows.Close()
	index := sourceMatchIndex{byIMDb: map[string][]sourceMatchItem{}, byTMDB: map[int][]sourceMatchItem{}, byKey: map[string][]sourceMatchItem{}}
	for rows.Next() {
		var item sourceMatchItem
		if err := rows.Scan(&item.id, &item.mediaType, &item.upstreamID, &item.title, &item.normalized, &item.year, &item.imdbID, &item.tmdbID, &item.posterURL); err != nil {
			return sourceMatchIndex{}, err
		}
		index.all = append(index.all, item)
		if item.imdbID != "" {
			index.byIMDb[strings.ToLower(item.imdbID)] = append(index.byIMDb[strings.ToLower(item.imdbID)], item)
		}
		if item.tmdbID != 0 {
			index.byTMDB[item.tmdbID] = append(index.byTMDB[item.tmdbID], item)
		}
		index.byKey[fmt.Sprintf("%s|%d|%s", item.normalized, item.year, item.mediaType)] = append(index.byKey[fmt.Sprintf("%s|%d|%s", item.normalized, item.year, item.mediaType)], item)
	}
	return index, rows.Err()
}

func findCatalogMatch(mediaType, title string, year int, raw json.RawMessage, index sourceMatchIndex) (*sourceMatchItem, string, float64) {
	ids := catalogItemIDs(raw)
	normalized := NormalizeTitle(title)
	if ids.imdb != "" {
		for i := range index.byIMDb[strings.ToLower(ids.imdb)] {
			candidate := index.byIMDb[strings.ToLower(ids.imdb)][i]
			if candidate.mediaType == mediaType {
				return &candidate, "imdb_id", 1.0
			}
		}
	}
	if ids.tmdb != 0 {
		for i := range index.byTMDB[ids.tmdb] {
			candidate := index.byTMDB[ids.tmdb][i]
			if candidate.mediaType == mediaType {
				return &candidate, "tmdb_id", 0.99
			}
		}
	}
	key := fmt.Sprintf("%s|%d|%s", normalized, year, mediaType)
	if year > 0 {
		if candidates := index.byKey[key]; len(candidates) > 0 {
			candidate := candidates[0]
			return &candidate, "exact_title_year", 0.97
		}
	}
	if normalized == "" {
		return nil, "", 0
	}
	var best *sourceMatchItem
	bestScore := 0.0
	for i := range index.all {
		candidate := index.all[i]
		if candidate.mediaType != mediaType || candidate.normalized == "" {
			continue
		}
		if year > 0 && candidate.year > 0 && year != candidate.year {
			continue
		}
		score := titleSimilarity(normalized, candidate.normalized)
		if score > bestScore {
			copyCandidate := candidate
			best = &copyCandidate
			bestScore = score
		}
	}
	if best != nil && bestScore >= fuzzyCatalogMatchMin {
		return best, "fuzzy_title", bestScore
	}
	return nil, "", 0
}

type catalogIDs struct {
	imdb string
	tmdb int
}

func catalogItemIDs(raw json.RawMessage) catalogIDs {
	obj, ok := jsonObject(raw)
	if !ok {
		return catalogIDs{}
	}
	ids := nestedObject(obj, "ids")
	result := catalogIDs{imdb: strings.TrimSpace(stringValue(obj, "imdb_id", "imdb")), tmdb: intValue(obj, "tmdb_id", "tmdb")}
	if ids != nil {
		if result.imdb == "" {
			result.imdb = strings.TrimSpace(stringValue(ids, "imdb", "imdb_id"))
		}
		if result.tmdb == 0 {
			result.tmdb = intValue(ids, "tmdb", "tmdb_id")
		}
	}
	return result
}

func titleSimilarity(a, b string) float64 {
	if a == b {
		return 1
	}
	if a == "" || b == "" {
		return 0
	}
	edit := levenshtein(a, b)
	maxLen := len([]rune(a))
	if other := len([]rune(b)); other > maxLen {
		maxLen = other
	}
	editScore := 1 - float64(edit)/float64(maxLen)
	left := strings.Fields(a)
	right := make(map[string]struct{}, len(strings.Fields(b)))
	for _, token := range strings.Fields(b) {
		right[token] = struct{}{}
	}
	common := 0
	seen := make(map[string]struct{}, len(left))
	for _, token := range left {
		if _, ok := seen[token]; ok {
			continue
		}
		seen[token] = struct{}{}
		if _, ok := right[token]; ok {
			common++
		}
	}
	union := len(seen) + len(right) - common
	tokenScore := 0.0
	if union > 0 {
		tokenScore = float64(common) / float64(union)
	}
	return math.Round((editScore*0.65+tokenScore*0.35)*1000) / 1000
}

func levenshtein(a, b string) int {
	left, right := []rune(a), []rune(b)
	previous := make([]int, len(right)+1)
	for j := range previous {
		previous[j] = j
	}
	for i, leftRune := range left {
		current := make([]int, len(right)+1)
		current[0] = i + 1
		for j, rightRune := range right {
			cost := 0
			if leftRune != rightRune {
				cost = 1
			}
			current[j+1] = minInt(current[j]+1, minInt(previous[j+1]+1, previous[j]+cost))
		}
		previous = current
	}
	return previous[len(right)]
}

// ListCatalogMatches returns all source matches for one curated thread.
func (s *Service) ListCatalogMatches(ctx context.Context, threadID, sourceID uuid.UUID) ([]CatalogMatch, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT m.id, m.catalog_item_id, m.source_id, m.source_item_id,
		       si.media_type, si.upstream_id, ci.title, si.title, ci.release_year,
		       si.poster_url, m.match_method, m.match_score, m.is_approved, m.updated_at
		FROM catalog_item_matches m
		JOIN catalog_thread_items ci ON ci.id = m.catalog_item_id
		JOIN catalog_source_items si ON si.id = m.source_item_id
		WHERE ci.thread_id = $1 AND m.source_id = $2
		ORDER BY ci.rank, ci.title
	`, threadID, sourceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	matches := make([]CatalogMatch, 0)
	for rows.Next() {
		var item CatalogMatch
		if err := rows.Scan(&item.ID, &item.CatalogItemID, &item.SourceID, &item.SourceItemID,
			&item.MediaType, &item.UpstreamID, &item.CatalogTitle, &item.SourceTitle, &item.ReleaseYear,
			&item.PosterURL, &item.MatchMethod, &item.MatchScore, &item.IsApproved, &item.UpdatedAt); err != nil {
			return nil, err
		}
		matches = append(matches, item)
	}
	return matches, rows.Err()
}

func (s *Service) SetCatalogMatchApproval(ctx context.Context, matchID uuid.UUID, approved bool) error {
	result, err := s.pool.Exec(ctx, `UPDATE catalog_item_matches SET is_approved = $2, updated_at = NOW() WHERE id = $1`, matchID, approved)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return errors.New("catalog match not found")
	}
	return nil
}

// ListApprovedCatalogItems returns safe playback IDs for a user's Watch Portal.
func (s *Service) ListApprovedCatalogItems(ctx context.Context, threadID, sourceID uuid.UUID, mediaType string, limit int) ([]CatalogPlaybackItem, error) {
	if limit <= 0 || limit > catalogMaxItems {
		limit = catalogMaxItems
	}
	rows, err := s.pool.Query(ctx, `
		SELECT ci.id, si.media_type, si.upstream_id, ci.title, ci.release_year,
		       ci.overview, COALESCE(NULLIF(ci.poster_url, ''), si.poster_url),
		       m.match_method, m.match_score
		FROM catalog_item_matches m
		JOIN catalog_thread_items ci ON ci.id = m.catalog_item_id
		JOIN catalog_source_items si ON si.id = m.source_item_id
		WHERE ci.thread_id = $1 AND m.source_id = $2 AND m.is_approved = TRUE
		  AND ($3 = '' OR si.media_type = $3)
		ORDER BY ci.rank, ci.title LIMIT $4
	`, threadID, sourceID, mediaType, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]CatalogPlaybackItem, 0)
	for rows.Next() {
		var item CatalogPlaybackItem
		if err := rows.Scan(&item.CatalogItemID, &item.MediaType, &item.UpstreamID, &item.Title,
			&item.ReleaseYear, &item.Overview, &item.PosterURL, &item.MatchMethod, &item.MatchScore); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
