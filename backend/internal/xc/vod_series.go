package xc

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/streamforge/backend/internal/metadata"
)

const (
	smartCatTopRated    = "sf_top_rated"
	smartCatNewReleases = "sf_new_releases"
)

type upstreamXCCreds struct {
	baseURL  string
	username string
	password string
}

func (s *Server) resolveUpstreamVODSource(ctx context.Context, user *xcUser) (*upstreamXCCreds, error) {
	if user.VODSourceID == nil {
		return nil, fmt.Errorf("no vod_source_id configured for user")
	}
	var baseEnc, userEnc, passEnc []byte
	err := s.pool.QueryRow(ctx, `
		SELECT base_url_enc, username_enc, password_enc
		FROM sources
		WHERE id = $1 AND source_type = 'xc_api'
	`, *user.VODSourceID).Scan(&baseEnc, &userEnc, &passEnc)
	if err != nil {
		return nil, err
	}

	baseURL, err := s.cipher.DecryptString(baseEnc)
	if err != nil {
		return nil, err
	}

	// Prefer per-user upstream credential override when present.
	var uOverrideEnc, pOverrideEnc []byte
	if err := s.pool.QueryRow(ctx, `
		SELECT username_enc, password_enc
		FROM user_source_credentials
		WHERE user_id = $1 AND source_id = $2
	`, user.ID, *user.VODSourceID).Scan(&uOverrideEnc, &pOverrideEnc); err == nil {
		userEnc = uOverrideEnc
		passEnc = pOverrideEnc
	}

	username, err := s.cipher.DecryptString(userEnc)
	if err != nil {
		return nil, err
	}
	password, err := s.cipher.DecryptString(passEnc)
	if err != nil {
		return nil, err
	}

	return &upstreamXCCreds{
		baseURL:  strings.TrimRight(baseURL, "/"),
		username: username,
		password: password,
	}, nil
}

func (s *Server) resolveVODSeriesStreamURL(ctx context.Context, user *xcUser, mediaType, itemID, ext string) (string, error) {
	creds, err := s.resolveUpstreamVODSource(ctx, user)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s/%s/%s/%s/%s.%s",
		creds.baseURL,
		mediaType,
		url.PathEscape(creds.username),
		url.PathEscape(creds.password),
		url.PathEscape(itemID),
		url.PathEscape(ext),
	), nil
}

// handleVODSeriesPassthrough proxies upstream XC VOD & Series endpoints, caches in Redis (15 min),
// and enforces per-user allowed_vod_cats / allowed_series_cats filtering.
func (s *Server) handleVODSeriesPassthrough(w http.ResponseWriter, r *http.Request, user *xcUser, action string) {
	creds, err := s.resolveUpstreamVODSource(r.Context(), user)
	if err != nil {
		writeXCJSON(w, http.StatusOK, []any{})
		return
	}

	reqCategoryID := strings.TrimSpace(r.FormValue("category_id"))
	isSmartCat := reqCategoryID == smartCatTopRated || reqCategoryID == smartCatNewReleases

	q := url.Values{}
	q.Set("username", creds.username)
	q.Set("password", creds.password)
	q.Set("action", action)
	for _, extraParam := range []string{"category_id", "vod_id", "series_id"} {
		val := strings.TrimSpace(r.FormValue(extraParam))
		if val == "" {
			continue
		}
		// Never forward StreamForge virtual smart category IDs to the upstream provider.
		if extraParam == "category_id" && isSmartCat {
			continue
		}
		q.Set(extraParam, val)
	}

	cacheCatKey := reqCategoryID
	if isSmartCat {
		cacheCatKey = ""
	}
	cacheKey := fmt.Sprintf("xc:vod:%s:%s:%s:%s:%s",
		user.VODSourceID.String(),
		action,
		cacheCatKey,
		r.FormValue("vod_id"),
		r.FormValue("series_id"),
	)

	var raw []byte
	if s.redisClient != nil {
		raw, _ = s.redisClient.Get(r.Context(), cacheKey).Bytes()
	}

	if len(raw) == 0 {
		upstreamURL := fmt.Sprintf("%s/player_api.php?%s", creds.baseURL, q.Encode())
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, upstreamURL, nil)
		if err != nil {
			writeXCJSON(w, http.StatusOK, []any{})
			return
		}
		req.Header.Set("User-Agent", "StreamForge-XC/1.0")
		resp, err := s.httpClient.Do(req)
		if err != nil || resp.StatusCode != http.StatusOK {
			if resp != nil {
				_ = resp.Body.Close()
			}
			writeXCJSON(w, http.StatusOK, []any{})
			return
		}
		raw, err = io.ReadAll(io.LimitReader(resp.Body, 50<<20))
		_ = resp.Body.Close()
		if err != nil {
			writeXCJSON(w, http.StatusOK, []any{})
			return
		}
		if s.redisClient != nil && len(raw) > 0 {
			_ = s.redisClient.Set(r.Context(), cacheKey, raw, 15*time.Minute).Err()
		}
	}

	// Filter JSON arrays by per-user allowed_vod_cats / allowed_series_cats when configured.
	var allowedCats []string
	switch action {
	case "get_vod_categories", "get_vod_streams":
		allowedCats = user.AllowedVODCats
	case "get_series_categories", "get_series":
		allowedCats = user.AllowedSeriesCats
	}

	if len(allowedCats) > 0 && !isSmartCat {
		raw = filterByCategoryID(raw, allowedCats)
	}

	// Enrich VOD & Series responses with cached TMDB/IMDb/OMDb posters, ratings, plots & smart collections.
	if s.metadataSvc != nil {
		raw = s.enrichXCVODPayload(r.Context(), user.VODSourceID.String(), action, reqCategoryID, raw)
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (s *Server) enrichXCVODPayload(ctx context.Context, sourceID, action, reqCategoryID string, raw []byte) []byte {
	enableEnrich, enableSmartCols, minIMDb := s.metadataSvc.XCConfig(ctx)
	if !enableEnrich && !enableSmartCols && minIMDb <= 0 {
		return raw
	}

	// Serve pre-enriched list JSON directly from Redis when available (avoids re-marshaling 20k+ items).
	var enrichedCacheKey string
	if s.redisClient != nil && (action == "get_vod_streams" || action == "get_series") {
		enrichedCacheKey = fmt.Sprintf("xc:vod:enriched:%s:%s:%s:%t:%t:%.1f",
			sourceID, action, reqCategoryID, enableEnrich, enableSmartCols, minIMDb)
		if cached, err := s.redisClient.Get(ctx, enrichedCacheKey).Bytes(); err == nil && len(cached) > 0 {
			return cached
		}
	}

	switch action {
	case "get_vod_categories":
		if !enableSmartCols {
			return raw
		}
		var cats []map[string]any
		if err := json.Unmarshal(raw, &cats); err != nil {
			return raw
		}
		smart := []map[string]any{
			{"category_id": smartCatTopRated, "category_name": "★ IMDb 7.5+ Top Rated", "parent_id": 0},
			{"category_id": smartCatNewReleases, "category_name": "✨ New Releases", "parent_id": 0},
		}
		out, err := json.Marshal(append(smart, cats...))
		if err != nil {
			return raw
		}
		return out

	case "get_vod_streams", "get_series":
		var items []map[string]any
		if err := json.Unmarshal(raw, &items); err != nil || len(items) == 0 {
			return raw
		}
		mediaType := "movie"
		if action == "get_series" {
			mediaType = "series"
		}
		titles := make([]string, 0, len(items))
		for _, it := range items {
			if name, ok := it["name"].(string); ok && name != "" {
				titles = append(titles, name)
			}
		}
		cached := s.metadataSvc.FindCachedBatch(ctx, mediaType, titles)
		currentYear := time.Now().UTC().Year()

		filtered := make([]map[string]any, 0, len(items))
		for _, it := range items {
			name, _ := it["name"].(string)
			p := metadata.ParseTitle(name, mediaType)
			var m metadata.MediaMetadata
			var found bool
			if p.Year > 0 {
				m, found = cached[fmt.Sprintf("%s|%d", p.NormalizedTitle, p.Year)]
			}
			if !found {
				m, found = cached[p.NormalizedTitle]
			}

			if found && enableEnrich {
				applyMetadataToXCListItem(it, m, mediaType)
			}

			// Effective rating for filtering / smart categories
			effRating := m.IMDbRating
			if effRating == 0 {
				effRating = m.TMDBRating
			}
			effYear := m.ReleaseYear
			if effYear == 0 {
				effYear = p.Year
			}

			if reqCategoryID == smartCatTopRated {
				if effRating < 7.5 {
					continue
				}
				it["category_id"] = smartCatTopRated
			} else if reqCategoryID == smartCatNewReleases {
				if effYear < currentYear-1 {
					continue
				}
				it["category_id"] = smartCatNewReleases
			} else if minIMDb > 0 && found && effRating > 0 && effRating < minIMDb {
				continue
			}

			filtered = append(filtered, it)
		}
		out, err := json.Marshal(filtered)
		if err != nil {
			return raw
		}
		if enrichedCacheKey != "" && s.redisClient != nil {
			_ = s.redisClient.Set(ctx, enrichedCacheKey, out, 10*time.Minute).Err()
		}
		return out

	case "get_vod_info", "get_series_info":
		if !enableEnrich {
			return raw
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			return raw
		}
		info, ok := doc["info"].(map[string]any)
		if !ok {
			return raw
		}
		title := ""
		if v, ok := info["name"].(string); ok && v != "" {
			title = v
		} else if md, ok := doc["movie_data"].(map[string]any); ok {
			title, _ = md["name"].(string)
		}
		if title == "" {
			return raw
		}
		mediaType := "movie"
		if action == "get_series_info" {
			mediaType = "series"
		}
		meta, _, err := s.metadataSvc.Lookup(ctx, title, mediaType, 0, false)
		if err != nil || meta == nil {
			return raw
		}
		applyMetadataToXCDetailInfo(info, *meta)
		doc["info"] = info
		out, err := json.Marshal(doc)
		if err != nil {
			return raw
		}
		return out
	}
	return raw
}

func applyMetadataToXCListItem(it map[string]any, m metadata.MediaMetadata, mediaType string) {
	if m.PosterURL != "" {
		if mediaType == "series" {
			it["cover"] = m.PosterURL
		} else {
			it["stream_icon"] = m.PosterURL
		}
	}
	rating := m.IMDbRating
	if rating == 0 {
		rating = m.TMDBRating
	}
	if rating > 0 {
		it["rating"] = fmt.Sprintf("%.1f", rating)
		it["rating_5based"] = float64(int((rating/2.0)*10+0.5)) / 10.0
	}
	if m.Overview != "" {
		it["plot"] = m.Overview
	}
	if len(m.Genres) > 0 {
		it["genre"] = strings.Join(m.Genres, ", ")
	}
	if len(m.CastNames) > 0 {
		it["cast"] = strings.Join(m.CastNames, ", ")
	}
	if m.Director != "" {
		it["director"] = m.Director
	}
	if m.ReleaseYear > 0 {
		it["releaseDate"] = strconv.Itoa(m.ReleaseYear)
	}
	if m.TrailerURL != "" {
		it["youtube_trailer"] = extractYouTubeID(m.TrailerURL)
	}
	if m.BackdropURL != "" {
		it["backdrop_path"] = []string{m.BackdropURL}
	}
	if m.TMDBID > 0 {
		it["tmdb_id"] = strconv.Itoa(m.TMDBID)
	}
	if m.IMDbID != "" {
		it["imdb_id"] = m.IMDbID
	}
}

func applyMetadataToXCDetailInfo(info map[string]any, m metadata.MediaMetadata) {
	if m.PosterURL != "" {
		info["movie_image"] = m.PosterURL
		info["cover_big"] = m.PosterURL
		info["cover"] = m.PosterURL
	}
	if m.BackdropURL != "" {
		info["backdrop_path"] = []string{m.BackdropURL}
	}
	if m.Overview != "" {
		info["plot"] = m.Overview
		info["description"] = m.Overview
	}
	if len(m.Genres) > 0 {
		info["genre"] = strings.Join(m.Genres, ", ")
	}
	if len(m.CastNames) > 0 {
		info["cast"] = strings.Join(m.CastNames, ", ")
		info["actors"] = strings.Join(m.CastNames, ", ")
	}
	if m.Director != "" {
		info["director"] = m.Director
	}
	if m.ReleaseYear > 0 {
		info["releasedate"] = strconv.Itoa(m.ReleaseYear)
		info["releaseDate"] = strconv.Itoa(m.ReleaseYear)
	}
	rating := m.IMDbRating
	if rating == 0 {
		rating = m.TMDBRating
	}
	if rating > 0 {
		info["rating"] = fmt.Sprintf("%.1f", rating)
		info["rating_5based"] = float64(int((rating/2.0)*10+0.5)) / 10.0
	}
	if m.TrailerURL != "" {
		info["youtube_trailer"] = extractYouTubeID(m.TrailerURL)
	}
	if m.TMDBID > 0 {
		info["tmdb_id"] = strconv.Itoa(m.TMDBID)
	}
	if m.IMDbID != "" {
		info["imdb_id"] = m.IMDbID
	}
}

func extractYouTubeID(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		if v := u.Query().Get("v"); v != "" {
			return v
		}
	}
	return raw
}

func filterByCategoryID(raw []byte, allowed []string) []byte {
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, c := range allowed {
		allowedSet[strings.TrimSpace(c)] = struct{}{}
	}

	var items []map[string]any
	if err := json.Unmarshal(raw, &items); err != nil {
		return raw
	}
	filtered := make([]map[string]any, 0, len(items))
	for _, item := range items {
		catVal, ok := item["category_id"]
		if !ok {
			continue
		}
		catStr := fmt.Sprintf("%v", catVal)
		if _, match := allowedSet[catStr]; match {
			filtered = append(filtered, item)
		}
	}
	out, err := json.Marshal(filtered)
	if err != nil {
		return raw
	}
	return out
}
