package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/metadata"
	"github.com/streamforge/backend/internal/subtitles"
)

// handleWatchCatalog returns the signed-in user's accessible Live TV layouts and XC VOD/Series sources
// for the full-screen Watch Portal (works for both 'admin' and 'user' roles).
func (s *Server) handleWatchCatalog(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims := claimsFromContext(ctx)

	type watchLayout struct {
		ID           uuid.UUID `json:"id"`
		Name         string    `json:"name"`
		ChannelCount int       `json:"channel_count"`
	}
	type watchSource struct {
		ID   uuid.UUID `json:"id"`
		Name string    `json:"name"`
	}

	layouts := make([]watchLayout, 0)
	sources := make([]watchSource, 0)
	catalogThreads := make([]metadata.CatalogThread, 0)
	if s.metadataSvc != nil {
		if listed, err := s.metadataSvc.ListCatalogThreads(ctx); err == nil {
			for _, thread := range listed {
				if thread.IsEnabled {
					catalogThreads = append(catalogThreads, thread)
				}
			}
		}
	}

	if claims != nil && claims.Role == "admin" {
		if rows, err := s.pool.Query(ctx, `
			SELECT l.id, l.name, COUNT(lc.id) FILTER (WHERE lc.is_hidden = FALSE)::int
			FROM layouts l
			LEFT JOIN layout_channels lc ON lc.layout_id = l.id
			GROUP BY l.id
			ORDER BY l.created_at DESC
		`); err == nil {
			for rows.Next() {
				var l watchLayout
				if rows.Scan(&l.ID, &l.Name, &l.ChannelCount) == nil {
					layouts = append(layouts, l)
				}
			}
			rows.Close()
		}
		if rows, err := s.pool.Query(ctx, `
			SELECT id, name FROM sources WHERE source_type = 'xc_api' ORDER BY created_at DESC
		`); err == nil {
			for rows.Next() {
				var src watchSource
				if rows.Scan(&src.ID, &src.Name) == nil {
					sources = append(sources, src)
				}
			}
			rows.Close()
		}
	} else if claims != nil {
		if rows, err := s.pool.Query(ctx, `
			SELECT l.id, l.name, COUNT(lc.id) FILTER (WHERE lc.is_hidden = FALSE)::int
			FROM user_layouts ul
			JOIN layouts l ON l.id = ul.layout_id
			LEFT JOIN layout_channels lc ON lc.layout_id = l.id
			WHERE ul.user_id = $1
			GROUP BY l.id, ul.is_primary_xc
			ORDER BY ul.is_primary_xc DESC, l.name ASC
		`, claims.UserID); err == nil {
			for rows.Next() {
				var l watchLayout
				if rows.Scan(&l.ID, &l.Name, &l.ChannelCount) == nil {
					layouts = append(layouts, l)
				}
			}
			rows.Close()
		}
		if rows, err := s.pool.Query(ctx, `
			SELECT DISTINCT s.id, s.name
			FROM user_layouts ul
			JOIN sources s ON s.id = ul.vod_source_id
			WHERE ul.user_id = $1 AND s.source_type = 'xc_api'
		`, claims.UserID); err == nil {
			for rows.Next() {
				var src watchSource
				if rows.Scan(&src.ID, &src.Name) == nil {
					sources = append(sources, src)
				}
			}
			rows.Close()
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"layouts":         layouts,
		"vod_sources":     sources,
		"catalog_threads": catalogThreads,
	})
}

// handleWatchCatalogThreadItems returns only operator-approved curated items
// for a source the signed-in viewer is allowed to use.
func (s *Server) handleWatchCatalogThreadItems(w http.ResponseWriter, r *http.Request) {
	if s.metadataSvc == nil {
		writeJSON(w, http.StatusOK, map[string]any{"items": []any{}})
		return
	}
	threadID, err := uuid.Parse(chi.URLParam(r, "threadId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid catalog thread id")
		return
	}
	sourceID, err := uuid.Parse(strings.TrimSpace(r.URL.Query().Get("source_id")))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "source_id is required")
		return
	}
	if _, _, _, ok := s.loadXCSourceCredsForWatch(r, sourceID); !ok {
		writeError(w, http.StatusForbidden, "forbidden", "source unavailable for this user")
		return
	}
	limit := 250
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if parsed, parseErr := strconv.Atoi(raw); parseErr == nil {
			limit = parsed
		}
	}
	mediaType := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("media_type")))
	if mediaType != "" && mediaType != "movie" && mediaType != "series" {
		writeError(w, http.StatusBadRequest, "invalid_media_type", "media_type must be movie or series")
		return
	}
	items, err := s.metadataSvc.ListApprovedCatalogItems(r.Context(), threadID, sourceID, mediaType, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to load playable catalog items")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) loadXCSourceCredsForWatch(r *http.Request, sourceID uuid.UUID) (baseURL, username, password string, ok bool) {
	ctx := r.Context()
	claims := claimsFromContext(ctx)
	if claims == nil {
		return "", "", "", false
	}
	if claims.Role != "admin" {
		var allowed bool
		_ = s.pool.QueryRow(ctx, `
			SELECT EXISTS(SELECT 1 FROM user_layouts WHERE user_id = $1 AND vod_source_id = $2)
		`, claims.UserID, sourceID).Scan(&allowed)
		if !allowed {
			return "", "", "", false
		}
	}

	var srcType string
	var baseEnc, uEnc, pEnc []byte
	if err := s.pool.QueryRow(ctx, `
		SELECT source_type, base_url_enc, username_enc, password_enc
		FROM sources WHERE id = $1
	`, sourceID).Scan(&srcType, &baseEnc, &uEnc, &pEnc); err != nil || srcType != "xc_api" {
		return "", "", "", false
	}

	// Prefer per-user upstream credentials if configured
	var ovU, ovP []byte
	if err := s.pool.QueryRow(ctx, `
		SELECT username_enc, password_enc FROM user_source_credentials
		WHERE user_id = $1 AND source_id = $2
	`, claims.UserID, sourceID).Scan(&ovU, &ovP); err == nil {
		uEnc, pEnc = ovU, ovP
	}

	baseURL, _ = s.cipher.DecryptString(baseEnc)
	username, _ = s.cipher.DecryptString(uEnc)
	password, _ = s.cipher.DecryptString(pEnc)
	return strings.TrimRight(strings.TrimSpace(baseURL), "/"), username, password, baseURL != ""
}

// handleWatchListSeries lists TV Series from an XC source with cached IMDb/TMDB metadata enrichment.
func (s *Server) handleWatchListSeries(w http.ResponseWriter, r *http.Request) {
	sourceID, err := uuid.Parse(chi.URLParam(r, "sourceId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid source id")
		return
	}
	baseURL, username, password, ok := s.loadXCSourceCredsForWatch(r, sourceID)
	if !ok {
		writeError(w, http.StatusForbidden, "forbidden", "source unavailable for this user")
		return
	}

	qSearch := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	catFilter := strings.TrimSpace(r.URL.Query().Get("category_id"))

	params := url.Values{}
	params.Set("username", username)
	params.Set("password", password)
	params.Set("action", "get_series")
	if catFilter != "" {
		params.Set("category_id", catFilter)
	}

	client := &http.Client{Timeout: 20 * time.Second}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, baseURL+"/player_api.php?"+params.Encode(), nil)
	if err != nil {
		writeError(w, http.StatusBadGateway, "upstream_error", err.Error())
		return
	}
	req.Header.Set("User-Agent", "TiviMate/4.7.0")
	resp, err := client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			_ = resp.Body.Close()
		}
		writeError(w, http.StatusBadGateway, "upstream_error", "failed to fetch series from provider")
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 25<<20))
	_ = resp.Body.Close()

	var upstream []map[string]any
	if err := json.Unmarshal(raw, &upstream); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"series": []any{}, "total": 0})
		return
	}

	type seriesDTO struct {
		SeriesID   string  `json:"series_id"`
		Name       string  `json:"name"`
		CategoryID string  `json:"category_id"`
		Cover      string  `json:"cover"`
		Plot       string  `json:"plot,omitempty"`
		Genre      string  `json:"genre,omitempty"`
		Rating     string  `json:"rating,omitempty"`
		Year       string  `json:"year,omitempty"`
		IMDbRating float64 `json:"imdb_rating,omitempty"`
	}

	matched := make([]seriesDTO, 0, 120)
	titles := make([]string, 0, 120)
	for _, it := range upstream {
		name := fmt.Sprintf("%v", it["name"])
		if name == "" || name == "<nil>" {
			continue
		}
		if qSearch != "" && !strings.Contains(strings.ToLower(name), qSearch) {
			continue
		}
		dto := seriesDTO{
			SeriesID:   fmt.Sprintf("%v", it["series_id"]),
			Name:       name,
			CategoryID: fmt.Sprintf("%v", it["category_id"]),
		}
		if v, ok := it["cover"].(string); ok {
			dto.Cover = v
		}
		if v, ok := it["plot"].(string); ok {
			dto.Plot = v
		}
		if v, ok := it["genre"].(string); ok {
			dto.Genre = v
		}
		if v := fmt.Sprintf("%v", it["rating"]); v != "" && v != "<nil>" && v != "0" {
			dto.Rating = v
		}
		if v, ok := it["releaseDate"].(string); ok && len(v) >= 4 {
			dto.Year = v[:4]
		}
		matched = append(matched, dto)
		titles = append(titles, name)
		if len(matched) >= 120 {
			break
		}
	}

	// Merge cached IMDb/TMDB metadata in a single fast SQL batch
	if s.metadataSvc != nil && len(titles) > 0 {
		cached := s.metadataSvc.FindCachedBatch(r.Context(), "series", titles)
		for i := range matched {
			p := metadata.ParseTitle(matched[i].Name, "series")
			if m, ok := cached[p.NormalizedTitle]; ok {
				if m.PosterURL != "" {
					matched[i].Cover = m.PosterURL
				}
				if m.Overview != "" && matched[i].Plot == "" {
					matched[i].Plot = m.Overview
				}
				if m.IMDbRating > 0 {
					matched[i].IMDbRating = m.IMDbRating
					matched[i].Rating = fmt.Sprintf("%.1f", m.IMDbRating)
				}
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"series": matched,
		"total":  len(upstream),
	})
}

// handleWatchSeriesInfo fetches seasons & episodes for one TV Series from an XC source.
func (s *Server) handleWatchSeriesInfo(w http.ResponseWriter, r *http.Request) {
	sourceID, err := uuid.Parse(chi.URLParam(r, "sourceId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid source id")
		return
	}
	seriesID := strings.TrimSpace(chi.URLParam(r, "seriesId"))
	if seriesID == "" {
		writeError(w, http.StatusBadRequest, "invalid_id", "seriesId is required")
		return
	}
	baseURL, username, password, ok := s.loadXCSourceCredsForWatch(r, sourceID)
	if !ok {
		writeError(w, http.StatusForbidden, "forbidden", "source unavailable for this user")
		return
	}

	params := url.Values{}
	params.Set("username", username)
	params.Set("password", password)
	params.Set("action", "get_series_info")
	params.Set("series_id", seriesID)

	client := &http.Client{Timeout: 20 * time.Second}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, baseURL+"/player_api.php?"+params.Encode(), nil)
	if err != nil {
		writeError(w, http.StatusBadGateway, "upstream_error", err.Error())
		return
	}
	req.Header.Set("User-Agent", "TiviMate/4.7.0")
	resp, err := client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			_ = resp.Body.Close()
		}
		writeError(w, http.StatusBadGateway, "upstream_error", "failed to load series episodes")
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 15<<20))
	_ = resp.Body.Close()

	var doc struct {
		Info     map[string]any              `json:"info"`
		Episodes map[string][]map[string]any `json:"episodes"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		writeError(w, http.StatusBadGateway, "parse_error", "invalid upstream series info JSON")
		return
	}

	type episodeDTO struct {
		ID                 string `json:"id"`
		EpisodeNum         int    `json:"episode_num"`
		Season             int    `json:"season"`
		Title              string `json:"title"`
		ContainerExtension string `json:"container_extension"`
		Duration           string `json:"duration,omitempty"`
		Plot               string `json:"plot,omitempty"`
	}
	type seasonDTO struct {
		SeasonNum int          `json:"season_num"`
		Episodes  []episodeDTO `json:"episodes"`
	}

	seasons := make([]seasonDTO, 0, len(doc.Episodes))
	for sKey, epList := range doc.Episodes {
		sNum, _ := strconv.Atoi(sKey)
		eps := make([]episodeDTO, 0, len(epList))
		for _, ep := range epList {
			epNum, _ := strconv.Atoi(fmt.Sprintf("%v", ep["episode_num"]))
			ext := "mp4"
			if v, ok := ep["container_extension"].(string); ok && v != "" {
				ext = v
			}
			dto := episodeDTO{
				ID:                 fmt.Sprintf("%v", ep["id"]),
				EpisodeNum:         epNum,
				Season:             sNum,
				Title:              fmt.Sprintf("%v", ep["title"]),
				ContainerExtension: ext,
			}
			if infoMap, ok := ep["info"].(map[string]any); ok {
				if d, ok := infoMap["duration"].(string); ok {
					dto.Duration = d
				}
				if pl, ok := infoMap["plot"].(string); ok {
					dto.Plot = pl
				}
			}
			eps = append(eps, dto)
		}
		sort.Slice(eps, func(i, j int) bool { return eps[i].EpisodeNum < eps[j].EpisodeNum })
		seasons = append(seasons, seasonDTO{SeasonNum: sNum, Episodes: eps})
	}
	sort.Slice(seasons, func(i, j int) bool { return seasons[i].SeasonNum < seasons[j].SeasonNum })

	writeJSON(w, http.StatusOK, map[string]any{
		"info":    doc.Info,
		"seasons": seasons,
	})
}

// handleWatchPlayVOD returns a signed stream proxy URL + attached subtitles for a Movie or Series Episode.
func (s *Server) handleWatchPlayVOD(w http.ResponseWriter, r *http.Request) {
	sourceID, err := uuid.Parse(chi.URLParam(r, "sourceId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid source id")
		return
	}
	mediaType := strings.ToLower(strings.TrimSpace(chi.URLParam(r, "mediaType")))
	if mediaType != "movie" && mediaType != "series" {
		writeError(w, http.StatusBadRequest, "invalid_media_type", "mediaType must be movie or series")
		return
	}
	itemID := strings.TrimSpace(chi.URLParam(r, "itemId"))
	if itemID == "" {
		writeError(w, http.StatusBadRequest, "invalid_id", "itemId is required")
		return
	}
	ext := strings.TrimSpace(r.URL.Query().Get("ext"))
	if ext == "" {
		ext = "mp4"
	}

	baseURL, username, password, ok := s.loadXCSourceCredsForWatch(r, sourceID)
	if !ok {
		writeError(w, http.StatusForbidden, "forbidden", "source unavailable for this user")
		return
	}

	upstreamURL := fmt.Sprintf("%s/%s/%s/%s/%s.%s",
		baseURL,
		mediaType,
		url.PathEscape(username),
		url.PathEscape(password),
		url.PathEscape(itemID),
		url.PathEscape(ext),
	)

	subMediaType := "movie"
	if mediaType == "series" {
		subMediaType = "episode"
	}
	proxyURL, err := s.signStreamProxyURLWithMedia(upstreamURL, subMediaType, itemID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "crypto_error", "failed to sign stream url")
		return
	}

	subs := make([]subtitles.SubtitleDTO, 0)
	if s.subtitlesSvc != nil {
		if list, subErr := s.subtitlesSvc.ListSubtitles(r.Context(), subMediaType, itemID, "", ""); subErr == nil {
			subs = list
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"stream_url": proxyURL,
		"is_hls":     strings.EqualFold(ext, "m3u8"),
		"subtitles":  subs,
	})
}

// handleWatchListMovies exposes VOD movie browsing to the Watch Portal (available to both user & admin).
func (s *Server) handleWatchListMovies(w http.ResponseWriter, r *http.Request) {
	sourceID, err := uuid.Parse(chi.URLParam(r, "sourceId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid source id")
		return
	}
	baseURL, username, password, ok := s.loadXCSourceCredsForWatch(r, sourceID)
	if !ok {
		writeError(w, http.StatusForbidden, "forbidden", "source unavailable for this user")
		return
	}

	qSearch := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	catFilter := strings.TrimSpace(r.URL.Query().Get("category_id"))

	params := url.Values{}
	params.Set("username", username)
	params.Set("password", password)
	params.Set("action", "get_vod_streams")
	if catFilter != "" {
		params.Set("category_id", catFilter)
	}

	client := &http.Client{Timeout: 20 * time.Second}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, baseURL+"/player_api.php?"+params.Encode(), nil)
	if err != nil {
		writeError(w, http.StatusBadGateway, "upstream_error", err.Error())
		return
	}
	req.Header.Set("User-Agent", "TiviMate/4.7.0")
	resp, err := client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			_ = resp.Body.Close()
		}
		writeError(w, http.StatusBadGateway, "upstream_error", "failed to fetch movies from provider")
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 25<<20))
	_ = resp.Body.Close()

	var upstream []map[string]any
	if err := json.Unmarshal(raw, &upstream); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"movies": []any{}, "total": 0})
		return
	}

	type movieDTO struct {
		StreamID           string                  `json:"stream_id"`
		Name               string                  `json:"name"`
		CategoryID         string                  `json:"category_id"`
		StreamIcon         string                  `json:"stream_icon"`
		Rating             string                  `json:"rating"`
		IMDbRating         float64                 `json:"imdb_rating,omitempty"`
		Overview           string                  `json:"overview,omitempty"`
		ContainerExtension string                  `json:"container_extension"`
		Parsed             subtitles.ParsedMedia   `json:"parsed"`
		Subtitles          []subtitles.SubtitleDTO `json:"subtitles"`
	}

	matched := make([]movieDTO, 0, 120)
	titles := make([]string, 0, 120)
	for _, it := range upstream {
		name := fmt.Sprintf("%v", it["name"])
		if name == "" || name == "<nil>" {
			continue
		}
		if qSearch != "" && !strings.Contains(strings.ToLower(name), qSearch) {
			continue
		}
		ext := "mp4"
		if v, ok := it["container_extension"].(string); ok && v != "" {
			ext = v
		}
		dto := movieDTO{
			StreamID:           fmt.Sprintf("%v", it["stream_id"]),
			Name:               name,
			CategoryID:         fmt.Sprintf("%v", it["category_id"]),
			ContainerExtension: ext,
			Parsed:             subtitles.ParseMediaTitle(name),
			Subtitles:          []subtitles.SubtitleDTO{},
		}
		if v, ok := it["stream_icon"].(string); ok {
			dto.StreamIcon = v
		}
		if v := fmt.Sprintf("%v", it["rating"]); v != "" && v != "<nil>" && v != "0" {
			dto.Rating = v
		}
		matched = append(matched, dto)
		titles = append(titles, name)
		if len(matched) >= 120 {
			break
		}
	}

	if s.metadataSvc != nil && len(titles) > 0 {
		cached := s.metadataSvc.FindCachedBatch(r.Context(), "movie", titles)
		for i := range matched {
			p := metadata.ParseTitle(matched[i].Name, "movie")
			if m, ok := cached[p.NormalizedTitle]; ok {
				if m.PosterURL != "" {
					matched[i].StreamIcon = m.PosterURL
				}
				if m.Overview != "" {
					matched[i].Overview = m.Overview
				}
				if m.IMDbRating > 0 {
					matched[i].IMDbRating = m.IMDbRating
					matched[i].Rating = fmt.Sprintf("%.1f", m.IMDbRating)
				}
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"movies": matched,
		"total":  len(upstream),
	})
}

// handleWatchCategories exposes VOD & Series category lists to the Watch Portal.
func (s *Server) handleWatchCategories(w http.ResponseWriter, r *http.Request) {
	sourceID, err := uuid.Parse(chi.URLParam(r, "sourceId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid source id")
		return
	}
	baseURL, username, password, ok := s.loadXCSourceCredsForWatch(r, sourceID)
	if !ok {
		writeError(w, http.StatusForbidden, "forbidden", "source unavailable for this user")
		return
	}
	fetchCats := func(action string) []map[string]any {
		p := url.Values{}
		p.Set("username", username)
		p.Set("password", password)
		p.Set("action", action)
		client := &http.Client{Timeout: 15 * time.Second}
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, baseURL+"/player_api.php?"+p.Encode(), nil)
		if err != nil {
			return []map[string]any{}
		}
		req.Header.Set("User-Agent", "TiviMate/4.7.0")
		resp, err := client.Do(req)
		if err != nil || resp.StatusCode != http.StatusOK {
			if resp != nil {
				_ = resp.Body.Close()
			}
			return []map[string]any{}
		}
		defer resp.Body.Close()
		var out []map[string]any
		if json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out) != nil {
			return []map[string]any{}
		}
		return out
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"vod_categories":    fetchCats("get_vod_categories"),
		"series_categories": fetchCats("get_series_categories"),
	})
}
