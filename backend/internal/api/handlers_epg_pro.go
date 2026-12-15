package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// EPGPreset describes a curated free public regional XMLTV feed that users can install in 1 click.
type EPGPreset struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Region       string `json:"region"`
	CountryCode  string `json:"country_code"`
	Language     string `json:"language"`
	LanguageName string `json:"language_name"`
	Description  string `json:"description"`
	URL          string `json:"url"`
	AlreadyAdded bool   `json:"already_added"`
}

var publicEPGPresets = []EPGPreset{
	{
		ID:           "epgshare01-us",
		Name:         "EPGShare01 — United States",
		Region:       "North America",
		CountryCode:  "US",
		Language:     "en",
		LanguageName: "English",
		Description:  "Comprehensive US broadcast, cable, news, and sports XMLTV guide (.xml.gz).",
		URL:          "https://epgshare01.online/epgshare01/epg_ripper_US1.xml.gz",
	},
	{
		ID:           "epgshare01-us-locals",
		Name:         "EPGShare01 — US Locals",
		Region:       "North America",
		CountryCode:  "US",
		Language:     "en",
		LanguageName: "English",
		Description:  "US local ABC, CBS, NBC, FOX, and PBS affiliates across major DMAs.",
		URL:          "https://epgshare01.online/epgshare01/epg_ripper_US_LOCALS2.xml.gz",
	},
	{
		ID:           "epgshare01-us-sports",
		Name:         "EPGShare01 — US Sports",
		Region:       "Sports",
		CountryCode:  "US",
		Language:     "en",
		LanguageName: "English",
		Description:  "Dedicated sports networks, regional sports (RSNs), and league channels.",
		URL:          "https://epgshare01.online/epgshare01/epg_ripper_US_SPORTS1.xml.gz",
	},
	{
		ID:           "epgshare01-uk",
		Name:         "EPGShare01 — United Kingdom",
		Region:       "Europe",
		CountryCode:  "UK",
		Language:     "en",
		LanguageName: "English",
		Description:  "UK Freeview, Sky, TNT Sports, BBC, ITV, and Channel 4 listings.",
		URL:          "https://epgshare01.online/epgshare01/epg_ripper_UK1.xml.gz",
	},
	{
		ID:           "epgshare01-ca",
		Name:         "EPGShare01 — Canada",
		Region:       "North America",
		CountryCode:  "CA",
		Language:     "en",
		LanguageName: "English",
		Description:  "Canadian national & regional channels including TSN, Sportsnet, CBC, and CTV.",
		URL:          "https://epgshare01.online/epgshare01/epg_ripper_CA1.xml.gz",
	},
	{
		ID:           "epgshare01-au",
		Name:         "EPGShare01 — Australia",
		Region:       "Oceania",
		CountryCode:  "AU",
		Language:     "en",
		LanguageName: "English",
		Description:  "Australian free-to-air and Foxtel / Kayo sports and entertainment guides.",
		URL:          "https://epgshare01.online/epgshare01/epg_ripper_AU1.xml.gz",
	},
	{
		ID:           "epgshare01-es",
		Name:         "EPGShare01 — Spain",
		Region:       "Europe",
		CountryCode:  "ES",
		Language:     "es",
		LanguageName: "Spanish",
		Description:  "Spanish TDT, Movistar+, and LaLiga TV channel listings.",
		URL:          "https://epgshare01.online/epgshare01/epg_ripper_ES1.xml.gz",
	},
	{
		ID:           "epgshare01-mx",
		Name:         "EPGShare01 — Mexico",
		Region:       "Latin America",
		CountryCode:  "MX",
		Language:     "es",
		LanguageName: "Spanish",
		Description:  "Mexican national, sports, and cable XMLTV listings.",
		URL:          "https://epgshare01.online/epgshare01/epg_ripper_MX1.xml.gz",
	},
	{
		ID:           "epgshare01-ar",
		Name:         "EPGShare01 — Argentina / LATAM",
		Region:       "Latin America",
		CountryCode:  "AR",
		Language:     "es",
		LanguageName: "Spanish",
		Description:  "Argentine and Latin American Spanish-language sports, news, and entertainment.",
		URL:          "https://epgshare01.online/epgshare01/epg_ripper_AR1.xml.gz",
	},
	{
		ID:           "epgshare01-fr",
		Name:         "EPGShare01 — France",
		Region:       "Europe",
		CountryCode:  "FR",
		Language:     "fr",
		LanguageName: "French",
		Description:  "French TNT, Canal+, and beIN Sports FR XMLTV schedules.",
		URL:          "https://epgshare01.online/epgshare01/epg_ripper_FR1.xml.gz",
	},
	{
		ID:           "epgshare01-de",
		Name:         "EPGShare01 — Germany",
		Region:       "Europe",
		CountryCode:  "DE",
		Language:     "de",
		LanguageName: "German",
		Description:  "German ARD, ZDF, RTL, Sky DE, and DAZN guide schedules.",
		URL:          "https://epgshare01.online/epgshare01/epg_ripper_DE1.xml.gz",
	},
	{
		ID:           "epgshare01-it",
		Name:         "EPGShare01 — Italy",
		Region:       "Europe",
		CountryCode:  "IT",
		Language:     "it",
		LanguageName: "Italian",
		Description:  "Italian RAI, Mediaset, Sky Italia, and DAZN IT listings.",
		URL:          "https://epgshare01.online/epgshare01/epg_ripper_IT1.xml.gz",
	},
	{
		ID:           "epgshare01-br",
		Name:         "EPGShare01 — Brazil",
		Region:       "Latin America",
		CountryCode:  "BR",
		Language:     "pt",
		LanguageName: "Portuguese",
		Description:  "Brazilian Globo, SporTV, ESPN Brasil, and Premiere channels.",
		URL:          "https://epgshare01.online/epgshare01/epg_ripper_BR1.xml.gz",
	},
	{
		ID:           "epgshare01-pt",
		Name:         "EPGShare01 — Portugal",
		Region:       "Europe",
		CountryCode:  "PT",
		Language:     "pt",
		LanguageName: "Portuguese",
		Description:  "Portuguese RTP, SIC, TVI, and Sport TV listings.",
		URL:          "https://epgshare01.online/epgshare01/epg_ripper_PT1.xml.gz",
	},
	{
		ID:           "epgshare01-nl",
		Name:         "EPGShare01 — Netherlands",
		Region:       "Europe",
		CountryCode:  "NL",
		Language:     "nl",
		LanguageName: "Dutch",
		Description:  "Dutch NPO, RTL, Ziggo Sport, and ESPN NL listings.",
		URL:          "https://epgshare01.online/epgshare01/epg_ripper_NL1.xml.gz",
	},
}

func (s *Server) handleListEPGPresets(w http.ResponseWriter, r *http.Request) {
	langFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("lang")))
	existing := make(map[string]bool)
	if rows, err := s.pool.Query(r.Context(), `SELECT name FROM epg_sources`); err == nil {
		for rows.Next() {
			var n string
			if rows.Scan(&n) == nil {
				existing[strings.ToLower(n)] = true
			}
		}
		rows.Close()
	}

	out := make([]EPGPreset, 0, len(publicEPGPresets))
	for _, p := range publicEPGPresets {
		if langFilter != "" && p.Language != langFilter {
			continue
		}
		p.AlreadyAdded = existing[strings.ToLower(p.Name)]
		out = append(out, p)
	}
	writeJSON(w, http.StatusOK, map[string]any{"presets": out})
}

func (s *Server) handleInstallEPGPreset(w http.ResponseWriter, r *http.Request) {
	presetID := chi.URLParam(r, "presetId")
	var chosen *EPGPreset
	for i := range publicEPGPresets {
		if publicEPGPresets[i].ID == presetID {
			chosen = &publicEPGPresets[i]
			break
		}
	}
	if chosen == nil {
		writeError(w, http.StatusNotFound, "not_found", "unknown EPG preset")
		return
	}

	urlEnc, err := s.cipher.EncryptString(chosen.URL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "crypto_error", "failed to encrypt preset url")
		return
	}

	var id uuid.UUID
	created := false
	err = s.pool.QueryRow(r.Context(), `
		SELECT id FROM epg_sources WHERE name = $1 LIMIT 1
	`, chosen.Name).Scan(&id)
	if err != nil {
		err = s.pool.QueryRow(r.Context(), `
			INSERT INTO epg_sources (name, epg_type, url_enc, priority, is_enabled)
			VALUES ($1, 'xmltv_url', $2, 80, TRUE)
			RETURNING id
		`, chosen.Name, urlEnc).Scan(&id)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", "failed to install EPG preset")
			return
		}
		created = true
	}

	syncQueued := false
	if s.workerEng != nil {
		if _, err := s.workerEng.EnqueueEPGSync(r.Context(), id); err == nil {
			syncQueued = true
		}
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"epg_source_id": id,
		"name":          chosen.Name,
		"created":       created,
		"sync_queued":   syncQueued,
	})
}

// ============================================================================
// 2. EPG HEALTH & INLINE "FIX MISSING GUIDES" QUEUE
// ============================================================================

type epgSuggestionDTO struct {
	EPGChannelID  uuid.UUID `json:"epg_channel_id"`
	XMLTVID       string    `json:"xmltv_id"`
	DisplayName   string    `json:"display_name"`
	EPGSourceName string    `json:"epg_source_name"`
	CountryCode   *string   `json:"country_code"`
	Score         float64   `json:"score"`
	UpcomingCount int       `json:"upcoming_count"`
}

type epgHealthChannelDTO struct {
	LayoutChannelID      uuid.UUID          `json:"layout_channel_id"`
	CustomName           string             `json:"custom_name"`
	GroupName            string             `json:"group_name"`
	ChannelNumber        *int               `json:"channel_number"`
	EPGChannelID         *uuid.UUID         `json:"epg_channel_id"`
	EPGXMLTVID           *string            `json:"epg_xmltv_id"`
	FallbackEPGChannelID *uuid.UUID         `json:"fallback_epg_channel_id"`
	FallbackEPGXMLTVID   *string            `json:"fallback_epg_xmltv_id"`
	AEDProfileName       *string            `json:"aed_profile_name"`
	Status               string             `json:"status"` // healthy | expiring | empty | unmapped
	UpcomingCount        int                `json:"upcoming_count"`
	HoursRemaining       float64            `json:"hours_remaining"`
	Suggestions          []epgSuggestionDTO `json:"suggestions"`
}

func (s *Server) handleLayoutEPGHealth(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}

	ctx := r.Context()
	rows, err := s.pool.Query(ctx, `
		SELECT
			lc.id, lc.custom_name, lg.name, lc.channel_number,
			lc.epg_channel_id, ec.xmltv_id,
			lc.fallback_epg_channel_id, fec.xmltv_id,
			ap.name,
			COALESCE(pc.tvg_id, ''),
			COALESCE((
				SELECT COUNT(*) FROM epg_programmes ep
				WHERE (ep.epg_channel_id = lc.epg_channel_id OR ep.epg_channel_id = lc.fallback_epg_channel_id)
				  AND ep.stop_time > NOW()
			), 0) AS upcoming_count,
			(
				SELECT MAX(ep.stop_time) FROM epg_programmes ep
				WHERE (ep.epg_channel_id = lc.epg_channel_id OR ep.epg_channel_id = lc.fallback_epg_channel_id)
				  AND ep.stop_time > NOW()
			) AS max_stop_time
		FROM layout_channels lc
		JOIN layout_groups lg ON lg.id = lc.layout_group_id
		JOIN provider_channels pc ON pc.id = lc.provider_channel_id
		LEFT JOIN epg_channels ec ON ec.id = lc.epg_channel_id
		LEFT JOIN epg_channels fec ON fec.id = lc.fallback_epg_channel_id
		LEFT JOIN aed_profiles ap ON ap.id = lc.aed_profile_id
		WHERE lc.layout_id = $1 AND lc.is_hidden = FALSE AND lg.is_hidden = FALSE
		ORDER BY lg.sort_order ASC, lc.sort_order ASC
		LIMIT 300
	`, layoutID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to inspect layout EPG health")
		return
	}

	type rawItem struct {
		dto     epgHealthChannelDTO
		tvgID   string
		maxStop *time.Time
	}
	var items []rawItem
	for rows.Next() {
		var rItem rawItem
		if err := rows.Scan(
			&rItem.dto.LayoutChannelID, &rItem.dto.CustomName, &rItem.dto.GroupName, &rItem.dto.ChannelNumber,
			&rItem.dto.EPGChannelID, &rItem.dto.EPGXMLTVID,
			&rItem.dto.FallbackEPGChannelID, &rItem.dto.FallbackEPGXMLTVID,
			&rItem.dto.AEDProfileName, &rItem.tvgID, &rItem.dto.UpcomingCount, &rItem.maxStop,
		); err == nil {
			rItem.dto.Suggestions = make([]epgSuggestionDTO, 0)
			items = append(items, rItem)
		}
	}
	rows.Close()

	now := time.Now().UTC()
	healthy, expiring, empty, unmapped := 0, 0, 0, 0
	suggestionsBudget := 40

	out := make([]epgHealthChannelDTO, 0, len(items))
	for _, it := range items {
		d := it.dto
		if it.maxStop != nil && it.maxStop.After(now) {
			d.HoursRemaining = float64(int(it.maxStop.Sub(now).Hours()*10)) / 10.0
		}

		switch {
		case d.EPGChannelID == nil && d.FallbackEPGChannelID == nil && d.AEDProfileName == nil:
			d.Status = "unmapped"
			unmapped++
		case d.UpcomingCount == 0:
			d.Status = "empty"
			empty++
		case d.HoursRemaining < 24:
			d.Status = "expiring"
			expiring++
		default:
			d.Status = "healthy"
			healthy++
		}

		// Compute inline top-3 pg_trgm suggestions for channels needing attention
		if (d.Status == "unmapped" || d.Status == "empty") && suggestionsBudget > 0 {
			suggestionsBudget--
			norm := normalizeForLogoMatch(d.CustomName)
			if norm == "" {
				norm = strings.ToLower(strings.TrimSpace(d.CustomName))
			}
			sRows, sErr := s.pool.Query(ctx, `
				SELECT
					ec.id, ec.xmltv_id, ec.display_name, es.name, ec.country_code,
					GREATEST(
						similarity(ec.normalized_name, $1),
						CASE WHEN $2 <> '' AND LOWER(ec.xmltv_id) = LOWER($2) THEN 1.0 ELSE 0.0 END
					)::float8 AS score,
					(SELECT COUNT(*) FROM epg_programmes ep WHERE ep.epg_channel_id = ec.id AND ep.stop_time > NOW()) AS upcoming_count
				FROM epg_channels ec
				JOIN epg_sources es ON es.id = ec.epg_source_id
				WHERE es.is_enabled = TRUE
				  AND ($3::uuid IS NULL OR ec.id <> $3)
				  AND (
				      similarity(ec.normalized_name, $1) >= 0.25
				      OR ($2 <> '' AND LOWER(ec.xmltv_id) = LOWER($2))
				  )
				ORDER BY (CASE WHEN EXISTS(SELECT 1 FROM epg_programmes ep WHERE ep.epg_channel_id = ec.id AND ep.stop_time > NOW()) THEN 1 ELSE 0 END) DESC,
				         score DESC, es.priority ASC
				LIMIT 3
			`, norm, it.tvgID, d.EPGChannelID)
			if sErr == nil {
				for sRows.Next() {
					var sug epgSuggestionDTO
					if sRows.Scan(
						&sug.EPGChannelID, &sug.XMLTVID, &sug.DisplayName,
						&sug.EPGSourceName, &sug.CountryCode, &sug.Score, &sug.UpcomingCount,
					) == nil {
						d.Suggestions = append(d.Suggestions, sug)
					}
				}
				sRows.Close()
			}
		}
		out = append(out, d)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"summary": map[string]int{
			"total":    len(out),
			"healthy":  healthy,
			"expiring": expiring,
			"empty":    empty,
			"unmapped": unmapped,
		},
		"channels": out,
	})
}

// ============================================================================
// 3. GLOBAL "WHAT'S ON" EPG SEARCH ACROSS ALL CHANNELS IN A LAYOUT
// ============================================================================

type guideSearchHitDTO struct {
	ProgrammeID     int64     `json:"programme_id"`
	LayoutChannelID uuid.UUID `json:"layout_channel_id"`
	ChannelName     string    `json:"channel_name"`
	ChannelNumber   *int      `json:"channel_number"`
	ChannelLogo     string    `json:"channel_logo"`
	GroupName       string    `json:"group_name"`
	Title           string    `json:"title"`
	SubTitle        string    `json:"sub_title,omitempty"`
	Description     string    `json:"description,omitempty"`
	Category        string    `json:"category,omitempty"`
	EpisodeNum      string    `json:"episode_num,omitempty"`
	IconURL         string    `json:"icon_url,omitempty"`
	StartTime       time.Time `json:"start_time"`
	StopTime        time.Time `json:"stop_time"`
	IsLive          bool      `json:"is_live"`
	IsNew           bool      `json:"is_new"`
	OnNow           bool      `json:"on_now"`
}

func (s *Server) handleSearchLayoutGuide(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}

	q := strings.TrimSpace(r.URL.Query().Get("q"))
	genre := strings.TrimSpace(r.URL.Query().Get("genre"))
	liveOnly := strings.EqualFold(r.URL.Query().Get("live_only"), "true")
	langCode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("lang")))
	langOpt, hasLang := lookupLanguage(langCode)

	now := time.Now().UTC()
	horizon := now.Add(72 * time.Hour)

	rows, err := s.pool.Query(r.Context(), `
		SELECT
			ep.id, lc.id, lc.custom_name, lc.channel_number,
			COALESCE(NULLIF(lc.custom_logo_url, ''), pc.tvg_logo, ''),
			lg.name,
			ep.title, COALESCE(ep.sub_title, ''), COALESCE(ep.description, ''),
			COALESCE(ep.category, ''), COALESCE(ep.episode_num, ''), COALESCE(ep.icon_url, ''),
			ep.start_time, ep.stop_time, lc.epg_time_offset_min,
			ep.is_live, ep.is_new
		FROM layout_channels lc
		JOIN layout_groups lg ON lg.id = lc.layout_group_id
		JOIN provider_channels pc ON pc.id = lc.provider_channel_id
		LEFT JOIN epg_channels ec ON ec.id = lc.epg_channel_id
		JOIN epg_programmes ep ON (ep.epg_channel_id = lc.epg_channel_id OR ep.epg_channel_id = lc.fallback_epg_channel_id)
		WHERE lc.layout_id = $1
		  AND lc.is_hidden = FALSE
		  AND lg.is_hidden = FALSE
		  AND ep.stop_time > $2
		  AND ep.start_time < $3
		  AND ($4 = '' OR ep.title ILIKE '%' || $4 || '%' OR COALESCE(ep.sub_title, '') ILIKE '%' || $4 || '%' OR COALESCE(ep.description, '') ILIKE '%' || $4 || '%' OR lc.custom_name ILIKE '%' || $4 || '%')
		  AND ($5 = '' OR COALESCE(ep.category, '') ILIKE '%' || $5 || '%')
		  AND ($6 = FALSE OR ep.is_live = TRUE)
		  AND (
		      $7 = FALSE
		      OR LOWER(COALESCE(ec.language, pc.language, '')) = $8
		      OR UPPER(COALESCE(ec.country_code, '')) = ANY($9)
		      OR LOWER(COALESCE(ec.xmltv_id, pc.tvg_id, '')) ~ $10
		      OR LOWER(lc.custom_name || ' ' || lg.name || ' ' || pc.raw_name) ~ $11
		  )
		ORDER BY (CASE WHEN ep.start_time <= $2 AND ep.stop_time > $2 THEN 0 ELSE 1 END), ep.start_time ASC
		LIMIT 60
	`, layoutID, now, horizon, q, genre, liveOnly, hasLang, langOpt.Code, langOpt.Countries, langOpt.IDSuffix, langOpt.TagRegex)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to search guide programmes")
		return
	}
	defer rows.Close()

	hits := make([]guideSearchHitDTO, 0)
	for rows.Next() {
		var h guideSearchHitDTO
		var offsetMin int
		if rows.Scan(
			&h.ProgrammeID, &h.LayoutChannelID, &h.ChannelName, &h.ChannelNumber,
			&h.ChannelLogo, &h.GroupName,
			&h.Title, &h.SubTitle, &h.Description, &h.Category, &h.EpisodeNum, &h.IconURL,
			&h.StartTime, &h.StopTime, &offsetMin, &h.IsLive, &h.IsNew,
		) == nil {
			if offsetMin != 0 {
				delta := time.Duration(offsetMin) * time.Minute
				h.StartTime = h.StartTime.Add(delta)
				h.StopTime = h.StopTime.Add(delta)
			}
			h.OnNow = !h.StartTime.After(now) && h.StopTime.After(now)
			hits = append(hits, h)
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"query":   q,
		"results": hits,
		"total":   len(hits),
	})
}

// ============================================================================
// 4. FREE TVMAZE SHOW POSTER & METADATA ENRICHER (ZERO API KEY REQUIRED)
// ============================================================================

var htmlTagRegex = regexp.MustCompile(`<[^>]+>`)

func (s *Server) handleEnrichLayoutPosters(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}

	var req struct {
		Limit int `json:"limit"`
	}
	_ = decodeJSON(r, &req)
	if req.Limit <= 0 || req.Limit > 30 {
		req.Limit = 15
	}

	ctx := r.Context()
	// Find distinct upcoming show titles missing an icon_url poster in this layout
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT ep.title
		FROM layout_channels lc
		JOIN layout_groups lg ON lg.id = lc.layout_group_id
		JOIN epg_programmes ep ON (ep.epg_channel_id = lc.epg_channel_id OR ep.epg_channel_id = lc.fallback_epg_channel_id)
		WHERE lc.layout_id = $1
		  AND lc.is_hidden = FALSE
		  AND lg.is_hidden = FALSE
		  AND ep.stop_time > NOW()
		  AND COALESCE(ep.icon_url, '') = ''
		  AND ep.is_aed_generated = FALSE
		LIMIT $2
	`, layoutID, req.Limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to load titles for poster enrichment")
		return
	}
	var titles []string
	for rows.Next() {
		var t string
		if rows.Scan(&t) == nil && strings.TrimSpace(t) != "" {
			titles = append(titles, t)
		}
	}
	rows.Close()

	baseURL := s.tvmazeBaseURL
	if baseURL == "" {
		baseURL = "https://api.tvmaze.com"
	}
	client := &http.Client{Timeout: 6 * time.Second}

	titlesMatched := 0
	programmesUpdated := int64(0)

	// Use unified Content Metadata Hub (TMDB + IMDb Ratings + OMDb + TVMaze + iTunes) when available
	// and not explicitly overridden by tvmazeBaseURL test hook.
	if s.metadataSvc != nil && s.tvmazeBaseURL == "" {
		for _, title := range titles {
			meta, _, err := s.metadataSvc.Lookup(ctx, title, "auto", 0, false)
			if err != nil || meta == nil {
				continue
			}
			posterURL := meta.PosterURL
			cleanSummary := meta.Overview
			genre := ""
			if len(meta.Genres) > 0 {
				genre = meta.Genres[0]
			}
			ratingStr := ""
			if meta.IMDbRating > 0 {
				ratingStr = fmt.Sprintf("IMDb %.1f/10", meta.IMDbRating)
			} else if meta.ContentRating != "" {
				ratingStr = meta.ContentRating
			}
			if posterURL == "" && cleanSummary == "" && ratingStr == "" {
				continue
			}

			tag, execErr := s.pool.Exec(ctx, `
				UPDATE epg_programmes ep
				SET
					icon_url    = CASE WHEN $2 <> '' THEN $2 ELSE ep.icon_url END,
					description = CASE WHEN COALESCE(ep.description, '') = '' AND $3 <> '' THEN $3 ELSE ep.description END,
					category    = CASE WHEN COALESCE(ep.category, '') = '' AND $4 <> '' THEN $4 ELSE ep.category END,
					rating      = CASE WHEN COALESCE(ep.rating, '') = '' AND $5 <> '' THEN $5 ELSE ep.rating END
				WHERE ep.title = $1
				  AND ep.epg_channel_id IN (
				      SELECT lc.epg_channel_id FROM layout_channels lc WHERE lc.layout_id = $6 AND lc.epg_channel_id IS NOT NULL
				      UNION
				      SELECT lc.fallback_epg_channel_id FROM layout_channels lc WHERE lc.layout_id = $6 AND lc.fallback_epg_channel_id IS NOT NULL
				  )
			`, title, posterURL, cleanSummary, genre, ratingStr, layoutID)
			if execErr == nil {
				titlesMatched++
				programmesUpdated += tag.RowsAffected()
			}
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"titles_scanned":     len(titles),
			"titles_matched":     titlesMatched,
			"programmes_updated": programmesUpdated,
		})
		return
	}

	type tvMazeShow struct {
		Name    string   `json:"name"`
		Genres  []string `json:"genres"`
		Summary string   `json:"summary"`
		Image   *struct {
			Medium   string `json:"medium"`
			Original string `json:"original"`
		} `json:"image"`
	}

	for _, title := range titles {
		cleanTitle := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(title, "[LIVE] "), "[NEW] "))
		reqURL := fmt.Sprintf("%s/singlesearch/shows?q=%s", strings.TrimRight(baseURL, "/"), url.QueryEscape(cleanTitle))
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
		if err != nil {
			continue
		}
		httpReq.Header.Set("User-Agent", "StreamForge-EPG/1.0")
		resp, err := client.Do(httpReq)
		if err != nil {
			continue
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			continue
		}
		var show tvMazeShow
		decErr := json.NewDecoder(resp.Body).Decode(&show)
		_ = resp.Body.Close()
		if decErr != nil || show.Image == nil {
			continue
		}
		posterURL := show.Image.Medium
		if posterURL == "" {
			posterURL = show.Image.Original
		}
		if posterURL == "" {
			continue
		}

		cleanSummary := strings.TrimSpace(htmlTagRegex.ReplaceAllString(show.Summary, ""))
		genre := ""
		if len(show.Genres) > 0 {
			genre = show.Genres[0]
		}

		tag, execErr := s.pool.Exec(ctx, `
			UPDATE epg_programmes ep
			SET
				icon_url    = $2,
				description = CASE WHEN COALESCE(ep.description, '') = '' AND $3 <> '' THEN $3 ELSE ep.description END,
				category    = CASE WHEN COALESCE(ep.category, '') = '' AND $4 <> '' THEN $4 ELSE ep.category END
			WHERE ep.title = $1
			  AND ep.epg_channel_id IN (
			      SELECT lc.epg_channel_id FROM layout_channels lc WHERE lc.layout_id = $5 AND lc.epg_channel_id IS NOT NULL
			      UNION
			      SELECT lc.fallback_epg_channel_id FROM layout_channels lc WHERE lc.layout_id = $5 AND lc.fallback_epg_channel_id IS NOT NULL
			  )
		`, title, posterURL, cleanSummary, genre, layoutID)
		if execErr == nil {
			titlesMatched++
			programmesUpdated += tag.RowsAffected()
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"titles_scanned":     len(titles),
		"titles_matched":     titlesMatched,
		"programmes_updated": programmesUpdated,
	})
}
