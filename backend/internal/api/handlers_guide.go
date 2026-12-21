package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/export"
)

type guideGroupDTO struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type guideProgrammeDTO struct {
	ID            int64     `json:"id"`
	StartTime     time.Time `json:"start_time"`
	StopTime      time.Time `json:"stop_time"`
	Title         string    `json:"title"`
	DisplayTitle  string    `json:"display_title"`
	SecondLine    string    `json:"second_line,omitempty"`
	SubTitle      string    `json:"sub_title,omitempty"`
	Description   string    `json:"description,omitempty"`
	Category      string    `json:"category,omitempty"`
	EpisodeNum    string    `json:"episode_num,omitempty"`
	IconURL       string    `json:"icon_url,omitempty"`
	Rating        string    `json:"rating,omitempty"`
	IsLive        bool      `json:"is_live"`
	IsNew         bool      `json:"is_new"`
	IsAED         bool      `json:"is_aed_generated"`
	IsFallback    bool      `json:"is_fallback,omitempty"`
	IsGapFiller   bool      `json:"is_gap_filler,omitempty"`
}

type guideChannelDTO struct {
	ID                   uuid.UUID           `json:"id"`
	GroupID              uuid.UUID           `json:"group_id"`
	GroupName            string              `json:"group_name"`
	CustomName           string              `json:"custom_name"`
	ChannelNumber        *int                `json:"channel_number"`
	LogoURL              string              `json:"logo_url"`
	EPGChannelID         *uuid.UUID          `json:"epg_channel_id"`
	EPGXMLTVID           *string             `json:"epg_xmltv_id"`
	FallbackEPGChannelID *uuid.UUID          `json:"fallback_epg_channel_id"`
	EPGTimeOffsetMin     int                 `json:"epg_time_offset_min"`
	AEDProfileName   *string             `json:"aed_profile_name"`
	HealthStatus     string              `json:"health_status"`
	HealthResolution *string             `json:"health_resolution"`
	CatchupEnabled   bool                `json:"catchup_enabled"`
	CatchupDays      int                 `json:"catchup_days"`
	CatchupType      string              `json:"catchup_type,omitempty"`
	Programmes       []guideProgrammeDTO `json:"programmes"`
}

// handleLayoutGuide returns a TiviMate-style horizontal TV Guide payload for a layout,
// applying per-channel time-shift offsets and the layout's two-line EPG formatting rules.
func (s *Server) handleLayoutGuide(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}

	hours := 6
	if hStr := strings.TrimSpace(r.URL.Query().Get("hours")); hStr != "" {
		if parsed, parseErr := strconv.Atoi(hStr); parseErr == nil {
			if parsed < 1 {
				parsed = 1
			}
			if parsed > 48 {
				parsed = 48
			}
			hours = parsed
		}
	}

	offsetHours := 0
	if oStr := strings.TrimSpace(r.URL.Query().Get("offset_hours")); oStr != "" {
		if parsed, parseErr := strconv.Atoi(oStr); parseErr == nil {
			if parsed < -168 {
				parsed = -168
			}
			if parsed > 48 {
				parsed = 48
			}
			offsetHours = parsed
		}
	}

	var groupFilter *uuid.UUID
	if gStr := strings.TrimSpace(r.URL.Query().Get("group_id")); gStr != "" {
		gid, parseErr := uuid.Parse(gStr)
		if parseErr != nil {
			writeError(w, http.StatusBadRequest, "invalid_group_id", "invalid group_id")
			return
		}
		groupFilter = &gid
	}

	langCode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("lang")))
	langOpt, hasLang := lookupLanguage(langCode)
	page := 1
	if n, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && n > 0 && n <= 100000 {
		page = n
	}
	pageSize := 250
	if n, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && n > 0 && n <= 250 {
		pageSize = n
	}
	search := strings.TrimSpace(r.URL.Query().Get("q"))

	ctx := r.Context()

	// Load layout formatting config + gap-filling settings
	var (
		layoutName     string
		formatCfgRaw   []byte
		fillGaps       bool
		gapFillerTitle string
	)
	if err := s.pool.QueryRow(ctx, `
		SELECT name, COALESCE(epg_format_config, '{}'::jsonb),
		       COALESCE(fill_epg_gaps, FALSE), COALESCE(NULLIF(gap_filler_title, ''), 'Programming Info Unavailable')
		FROM layouts
		WHERE id = $1
	`, layoutID).Scan(&layoutName, &formatCfgRaw, &fillGaps, &gapFillerTitle); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "layout not found")
		return
	}
	var fmtCfg export.EPGFormatConfig
	_ = json.Unmarshal(formatCfgRaw, &fmtCfg)

	// Load visible groups
	gRows, err := s.pool.Query(ctx, `
		SELECT id, name
		FROM layout_groups
		WHERE layout_id = $1 AND is_hidden = FALSE
		ORDER BY sort_order ASC, created_at ASC
	`, layoutID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to load layout groups")
		return
	}
	defer gRows.Close()

	groups := make([]guideGroupDTO, 0)
	for gRows.Next() {
		var g guideGroupDTO
		if scanErr := gRows.Scan(&g.ID, &g.Name); scanErr != nil {
			writeError(w, http.StatusInternalServerError, "db_error", "failed to scan layout groups")
			return
		}
		groups = append(groups, g)
	}

	// Fetch one extra row to indicate whether another page exists.
	chRows, err := s.pool.Query(ctx, `
		SELECT
			lc.id,
			lc.layout_group_id,
			lg.name,
			lc.custom_name,
			lc.channel_number,
			COALESCE(NULLIF(lc.custom_logo_url, ''), pc.tvg_logo, ''),
			lc.epg_channel_id,
			ec.xmltv_id,
			lc.fallback_epg_channel_id,
			lc.epg_time_offset_min,
			ap.name,
			COALESCE(pc.health_status, 'unknown'),
			pc.health_resolution,
			COALESCE(pc.catchup_attrs, '{}'::jsonb),
			src.source_type
		FROM layout_channels lc
		JOIN layout_groups lg ON lg.id = lc.layout_group_id
		JOIN provider_channels pc ON pc.id = lc.provider_channel_id
		JOIN sources src ON src.id = pc.source_id
		LEFT JOIN epg_channels ec ON ec.id = lc.epg_channel_id
		LEFT JOIN aed_profiles ap ON ap.id = lc.aed_profile_id
		WHERE lc.layout_id = $1
		  AND lc.is_hidden = FALSE
		  AND lg.is_hidden = FALSE
		  AND ($2::uuid IS NULL OR lc.layout_group_id = $2)
		  AND (
		      $3 = FALSE
		      OR LOWER(COALESCE(ec.language, pc.language, '')) = $4
		      OR UPPER(COALESCE(ec.country_code, '')) = ANY($5)
		      OR LOWER(COALESCE(ec.xmltv_id, pc.tvg_id, '')) ~ $6
		      OR LOWER(lc.custom_name || ' ' || lg.name || ' ' || pc.raw_name) ~ $7
		  )
		  AND ($8 = '' OR POSITION(LOWER($8) IN LOWER(lc.custom_name || ' ' || lg.name || ' ' || pc.raw_name)) > 0
		       OR EXISTS (SELECT 1 FROM epg_programmes p
		           WHERE p.epg_channel_id IN (lc.epg_channel_id, lc.fallback_epg_channel_id)
		             AND p.start_time + lc.epg_time_offset_min * INTERVAL '1 minute' <= NOW()
		             AND p.stop_time + lc.epg_time_offset_min * INTERVAL '1 minute' > NOW()
		             AND POSITION(LOWER($8) IN LOWER(p.title)) > 0))
		ORDER BY lg.sort_order ASC, lc.sort_order ASC, lc.channel_number ASC NULLS LAST, lc.xc_stream_id ASC, lc.id ASC
		LIMIT $9 OFFSET $10
	`, layoutID, groupFilter, hasLang, langOpt.Code, langOpt.Countries, langOpt.IDSuffix, langOpt.TagRegex, search, pageSize+1, (page-1)*pageSize)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to load guide channels")
		return
	}
	defer chRows.Close()

	channels := make([]guideChannelDTO, 0)
	epgIDSet := make(map[uuid.UUID]struct{})
	minOffset := 0
	maxOffset := 0
	hasMore := false

	for chRows.Next() {
		if len(channels) == pageSize {
			hasMore = true
			break
		}
		var ch guideChannelDTO
		var catchupRaw []byte
		var srcType string
		if scanErr := chRows.Scan(
			&ch.ID,
			&ch.GroupID,
			&ch.GroupName,
			&ch.CustomName,
			&ch.ChannelNumber,
			&ch.LogoURL,
			&ch.EPGChannelID,
			&ch.EPGXMLTVID,
			&ch.FallbackEPGChannelID,
			&ch.EPGTimeOffsetMin,
			&ch.AEDProfileName,
			&ch.HealthStatus,
			&ch.HealthResolution,
			&catchupRaw,
			&srcType,
		); scanErr != nil {
			writeError(w, http.StatusInternalServerError, "db_error", "failed to scan guide channels")
			return
		}
		var catchupMap map[string]string
		if len(catchupRaw) > 0 {
			_ = json.Unmarshal(catchupRaw, &catchupMap)
		}
		if daysStr := catchupMap["catchup-days"]; daysStr != "" {
			if d, err := strconv.Atoi(daysStr); err == nil && d > 0 {
				ch.CatchupEnabled = true
				ch.CatchupDays = d
			}
		}
		if cType := catchupMap["catchup"]; cType != "" {
			ch.CatchupEnabled = true
			ch.CatchupType = cType
			if ch.CatchupDays == 0 {
				ch.CatchupDays = 3
			}
		}
		if catchupMap["catchup-source"] != "" {
			ch.CatchupEnabled = true
			if ch.CatchupType == "" {
				ch.CatchupType = "template"
			}
			if ch.CatchupDays == 0 {
				ch.CatchupDays = 3
			}
		}
		if srcType == "xc_api" && ch.CatchupEnabled && ch.CatchupType == "" {
			ch.CatchupType = "xc_timeshift"
		}
		ch.Programmes = make([]guideProgrammeDTO, 0)
		if ch.EPGChannelID != nil {
			epgIDSet[*ch.EPGChannelID] = struct{}{}
		}
		if ch.FallbackEPGChannelID != nil {
			epgIDSet[*ch.FallbackEPGChannelID] = struct{}{}
		}
		if ch.EPGTimeOffsetMin < minOffset {
			minOffset = ch.EPGTimeOffsetMin
		}
		if ch.EPGTimeOffsetMin > maxOffset {
			maxOffset = ch.EPGTimeOffsetMin
		}
		channels = append(channels, ch)
	}
	if err := chRows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to read guide channels")
		return
	}

	now := time.Now().UTC()
	// Align windowStart to the nearest previous 30-minute boundary, shifted by offsetHours for catch-up browsing
	windowStart := now.Truncate(30 * time.Minute).Add(time.Duration(offsetHours) * time.Hour)
	windowEnd := windowStart.Add(time.Duration(hours) * time.Hour)

	// Expand DB query window to account for per-channel time-shift offsets
	queryStart := windowStart.Add(-time.Duration(maxOffset+60) * time.Minute)
	queryEnd := windowEnd.Add(-time.Duration(minOffset-60) * time.Minute)

	type rawProg struct {
		ID          int64
		EPGChanID   uuid.UUID
		StartTime   time.Time
		StopTime    time.Time
		Title       string
		SubTitle    string
		Description string
		Category    string
		EpisodeNum  string
		IconURL     string
		Rating      string
		IsLive      bool
		IsNew       bool
		IsAED       bool
	}

	progsByEPG := make(map[uuid.UUID][]rawProg)
	if len(epgIDSet) > 0 {
		epgIDs := make([]uuid.UUID, 0, len(epgIDSet))
		for id := range epgIDSet {
			epgIDs = append(epgIDs, id)
		}

		pRows, err := s.pool.Query(ctx, `
			SELECT
				id, epg_channel_id, start_time, stop_time,
				title, COALESCE(sub_title, ''), COALESCE(description, ''),
				COALESCE(category, ''), COALESCE(episode_num, ''), COALESCE(icon_url, ''), COALESCE(rating, ''),
				is_live, is_new, is_aed_generated
			FROM epg_programmes
			WHERE epg_channel_id = ANY($1)
			  AND stop_time > $2
			  AND start_time < $3
			ORDER BY start_time ASC
		`, epgIDs, queryStart, queryEnd)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", "failed to load guide programmes")
			return
		}
		defer pRows.Close()

		for pRows.Next() {
			var p rawProg
			if scanErr := pRows.Scan(
				&p.ID, &p.EPGChanID, &p.StartTime, &p.StopTime,
				&p.Title, &p.SubTitle, &p.Description,
				&p.Category, &p.EpisodeNum, &p.IconURL, &p.Rating,
				&p.IsLive, &p.IsNew, &p.IsAED,
			); scanErr != nil {
				writeError(w, http.StatusInternalServerError, "db_error", "failed to scan guide programmes")
				return
			}
			progsByEPG[p.EPGChanID] = append(progsByEPG[p.EPGChanID], p)
		}
	}

	for i := range channels {
		if channels[i].EPGChannelID == nil && channels[i].FallbackEPGChannelID == nil {
			continue
		}
		offset := time.Duration(channels[i].EPGTimeOffsetMin) * time.Minute
		toExportRows := func(list []rawProg) ([]export.XMLTVProgrammeRow, map[string]rawProg) {
			out := make([]export.XMLTVProgrammeRow, 0, len(list))
			meta := make(map[string]rawProg, len(list))
			for _, rp := range list {
				st := rp.StartTime.Add(offset)
				et := rp.StopTime.Add(offset)
				if !et.After(windowStart) || !st.Before(windowEnd) {
					continue
				}
				row := export.XMLTVProgrammeRow{
					StartTime:   st,
					StopTime:    et,
					Title:       rp.Title,
					SubTitle:    rp.SubTitle,
					Description: rp.Description,
					Category:    rp.Category,
					EpisodeNum:  rp.EpisodeNum,
					IconURL:     rp.IconURL,
					Rating:      rp.Rating,
					IsLive:      rp.IsLive,
					IsNew:       rp.IsNew,
				}
				out = append(out, row)
				meta[st.UTC().Format(time.RFC3339)+"|"+rp.Title] = rp
			}
			return out, meta
		}

		var primaryRows, fallbackRows []export.XMLTVProgrammeRow
		primaryMeta := map[string]rawProg{}
		fallbackMeta := map[string]rawProg{}
		if channels[i].EPGChannelID != nil {
			primaryRows, primaryMeta = toExportRows(progsByEPG[*channels[i].EPGChannelID])
		}
		if channels[i].FallbackEPGChannelID != nil {
			fallbackRows, fallbackMeta = toExportRows(progsByEPG[*channels[i].FallbackEPGChannelID])
		}

		merged := export.MergeFallbackAndFillGaps(primaryRows, fallbackRows, "", windowStart, windowEnd, fillGaps, gapFillerTitle)
		var synthID int64 = -1
		for _, mp := range merged {
			line1, line2 := export.FormatProgrammeLines(mp, fmtCfg)
			key := mp.StartTime.UTC().Format(time.RFC3339) + "|" + mp.Title
			var progID int64
			isAED := false
			isFallback := false
			isGapFiller := false
			if rp, ok := primaryMeta[key]; ok {
				progID = rp.ID
				isAED = rp.IsAED
			} else if rp, ok := fallbackMeta[key]; ok {
				progID = rp.ID
				isAED = rp.IsAED
				isFallback = true
			} else {
				progID = synthID
				synthID--
				isGapFiller = true
			}
			channels[i].Programmes = append(channels[i].Programmes, guideProgrammeDTO{
				ID:           progID,
				StartTime:    mp.StartTime,
				StopTime:     mp.StopTime,
				Title:        mp.Title,
				DisplayTitle: line1,
				SecondLine:   line2,
				SubTitle:     mp.SubTitle,
				Description:  mp.Description,
				Category:     mp.Category,
				EpisodeNum:   mp.EpisodeNum,
				IconURL:      mp.IconURL,
				Rating:       mp.Rating,
				IsLive:       mp.IsLive,
				IsNew:        mp.IsNew,
				IsAED:        isAED,
				IsFallback:   isFallback,
				IsGapFiller:  isGapFiller,
			})
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"layout_id":         layoutID,
		"layout_name":       layoutName,
		"now":               now,
		"window_start":      windowStart,
		"window_end":        windowEnd,
		"hours":             hours,
		"offset_hours":      offsetHours,
		"fill_epg_gaps":     fillGaps,
		"gap_filler_title":  gapFillerTitle,
		"epg_format_config": fmtCfg,
		"groups":            groups,
		"channels":          channels,
		"page":              page,
		"has_more":          hasMore,
	})
}
