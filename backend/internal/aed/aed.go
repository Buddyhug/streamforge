package aed

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/streamforge/backend/internal/crypto"
	"github.com/streamforge/backend/internal/export"
	"github.com/streamforge/backend/internal/ingest"
)

// Profile mirrors a row in aed_profiles.
type Profile struct {
	ID               uuid.UUID `json:"id"`
	Name             string    `json:"name"`
	Mode             string    `json:"mode"` // regex_only | sports_matcher | static_block
	ChannelNameRegex *string   `json:"channel_name_regex"`
	SportsLeagueID   *string   `json:"sports_league_id"`
	DefaultDurationM int       `json:"default_duration_m"`
	Timezone         string    `json:"timezone"`
	TitleTemplate    string    `json:"title_template"`
	DescTemplate     string    `json:"desc_template"`
	FallbackTitle    string    `json:"fallback_title"`
	FallbackDesc     string    `json:"fallback_desc"`
	CreatedAt        time.Time `json:"created_at"`
}

// SyntheticProgramme represents one generated XMLTV <programme> block.
type SyntheticProgramme struct {
	StartTime   time.Time `json:"start_time"`
	StopTime    time.Time `json:"stop_time"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Category    string    `json:"category"`
	IsLive      bool      `json:"is_live"`
	IsFallback  bool      `json:"is_fallback"`
}

// TestResult is returned by POST /api/v1/aed/test for the interactive AED Studio preview.
type TestResult struct {
	ChannelName    string               `json:"channel_name"`
	MatchedCaptures map[string]string   `json:"matched_captures"`
	MatchedSport   *SportsEvent         `json:"matched_sport,omitempty"`
	MatchScore     float64              `json:"match_score,omitempty"`
	Programmes     []SyntheticProgramme `json:"programmes"`
	XMLTVPreview   string               `json:"xmltv_preview"`
}

// SyncStats summarizes a layout AED regeneration run.
type SyncStats struct {
	ChannelsProcessed  int `json:"channels_processed"`
	ProgrammesCreated  int `json:"programmes_created"`
	SportsMatched      int `json:"sports_matched"`
}

// ParsedAIEvent holds structured broadcast metadata parsed from a messy channel name by an AI provider.
type ParsedAIEvent struct {
	HasEvent    bool      `json:"has_event"`
	Title       string    `json:"title"`
	League      string    `json:"league"`
	Team1       string    `json:"team1"`
	Team2       string    `json:"team2"`
	StartTime   time.Time `json:"start_time"`
	DurationMin int       `json:"duration_min"`
	Venue       string    `json:"venue"`
	Description string    `json:"description"`
	Category    string    `json:"category"`
}

// AIEventParser is a pluggable LLM event parser used by AED mode "ai_parser".
type AIEventParser interface {
	ParseLiveEvent(ctx context.Context, rawChannelName, defaultTimezone, leagueHint string, now time.Time) (*ParsedAIEvent, error)
}

// Service manages AED profiles, regex + sports + AI event generation, and synthetic EPG persistence.
type Service struct {
	pool           *pgxpool.Pool
	cipher         *crypto.Cipher
	sportsProvider SportsDataProvider
	aiParser       AIEventParser
}

// NewService constructs an AED Service.
func NewService(pool *pgxpool.Pool, cipher *crypto.Cipher, sportsProvider SportsDataProvider) *Service {
	return &Service{
		pool:           pool,
		cipher:         cipher,
		sportsProvider: sportsProvider,
	}
}

// SetSportsProvider swaps the pluggable SportsDataProvider (useful in tests).
func (s *Service) SetSportsProvider(p SportsDataProvider) {
	s.sportsProvider = p
}

// SetAIParser wires an AIEventParser for zero-regex "ai_parser" AED profiles.
func (s *Service) SetAIParser(p AIEventParser) {
	s.aiParser = p
}

func (s *Service) ListProfiles(ctx context.Context) ([]Profile, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, mode, channel_name_regex, sports_league_id,
		       default_duration_m, timezone, title_template, desc_template,
		       fallback_title, fallback_desc, created_at
		FROM aed_profiles
		ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Profile, 0)
	for rows.Next() {
		var p Profile
		if err := rows.Scan(
			&p.ID, &p.Name, &p.Mode, &p.ChannelNameRegex, &p.SportsLeagueID,
			&p.DefaultDurationM, &p.Timezone, &p.TitleTemplate, &p.DescTemplate,
			&p.FallbackTitle, &p.FallbackDesc, &p.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Service) CreateProfile(ctx context.Context, p Profile) (*Profile, error) {
	if strings.TrimSpace(p.Name) == "" {
		return nil, fmt.Errorf("name is required")
	}
	if p.Mode != "regex_only" && p.Mode != "sports_matcher" && p.Mode != "static_block" && p.Mode != "ai_parser" {
		return nil, fmt.Errorf("mode must be regex_only, sports_matcher, static_block, or ai_parser")
	}
	if p.ChannelNameRegex != nil && strings.TrimSpace(*p.ChannelNameRegex) != "" {
		if _, err := regexp.Compile(*p.ChannelNameRegex); err != nil {
			return nil, fmt.Errorf("invalid channel_name_regex: %w", err)
		}
	}
	if p.DefaultDurationM <= 0 {
		p.DefaultDurationM = 180
	}
	if strings.TrimSpace(p.Timezone) == "" {
		p.Timezone = "America/New_York"
	}
	if strings.TrimSpace(p.TitleTemplate) == "" {
		p.TitleTemplate = "{{title}}"
	}
	if strings.TrimSpace(p.DescTemplate) == "" {
		p.DescTemplate = "{{league}} - {{team1}} vs {{team2}}"
	}
	if strings.TrimSpace(p.FallbackTitle) == "" {
		p.FallbackTitle = "No Event Scheduled"
	}
	if strings.TrimSpace(p.FallbackDesc) == "" {
		p.FallbackDesc = "Check back later for upcoming live events."
	}

	var out Profile
	err := s.pool.QueryRow(ctx, `
		INSERT INTO aed_profiles (
			name, mode, channel_name_regex, sports_league_id,
			default_duration_m, timezone, title_template, desc_template,
			fallback_title, fallback_desc
		)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		RETURNING id, name, mode, channel_name_regex, sports_league_id,
		          default_duration_m, timezone, title_template, desc_template,
		          fallback_title, fallback_desc, created_at
	`, p.Name, p.Mode, p.ChannelNameRegex, p.SportsLeagueID,
		p.DefaultDurationM, p.Timezone, p.TitleTemplate, p.DescTemplate,
		p.FallbackTitle, p.FallbackDesc,
	).Scan(
		&out.ID, &out.Name, &out.Mode, &out.ChannelNameRegex, &out.SportsLeagueID,
		&out.DefaultDurationM, &out.Timezone, &out.TitleTemplate, &out.DescTemplate,
		&out.FallbackTitle, &out.FallbackDesc, &out.CreatedAt,
	)
	return &out, err
}

func (s *Service) DeleteProfile(ctx context.Context, id uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM aed_profiles WHERE id = $1`, id)
	return err
}

var fallbackVsRegex = regexp.MustCompile(`(?i)(?:^|[:|\-]\s*)(?P<team1>[A-Za-z0-9 .'\-]+?)\s+(?:vs\.?|v\.?|@)\s+(?P<team2>[A-Za-z0-9 .'\-]+?)(?:\s*[\(\|@\-]|$)`)

// EvaluateChannel runs an AED Profile against a channel name and produces gap-filled synthetic programmes.
func (s *Service) EvaluateChannel(
	ctx context.Context,
	p Profile,
	rawChannelName string,
	now time.Time,
	windowPast time.Duration,
	windowFuture time.Duration,
) (*TestResult, error) {
	now = now.UTC()
	winStart := now.Add(-windowPast).Truncate(time.Hour)
	winStop := now.Add(windowFuture).Truncate(time.Hour)
	if !winStop.After(winStart) {
		winStop = winStart.Add(24 * time.Hour)
	}

	loc, err := time.LoadLocation(p.Timezone)
	if err != nil {
		loc = time.UTC
	}

	captures := map[string]string{}
	if p.ChannelNameRegex != nil && strings.TrimSpace(*p.ChannelNameRegex) != "" {
		re, err := regexp.Compile(*p.ChannelNameRegex)
		if err != nil {
			return nil, fmt.Errorf("invalid channel_name_regex: %w", err)
		}
		if match := re.FindStringSubmatch(rawChannelName); match != nil {
			for i, name := range re.SubexpNames() {
				if i > 0 && name != "" && i < len(match) {
					captures[name] = strings.TrimSpace(match[i])
				}
			}
		}
	} else if p.Mode == "sports_matcher" {
		if match := fallbackVsRegex.FindStringSubmatch(rawChannelName); match != nil {
			for i, name := range fallbackVsRegex.SubexpNames() {
				if i > 0 && name != "" && i < len(match) {
					captures[name] = strings.TrimSpace(match[i])
				}
			}
		}
	}

	res := &TestResult{
		ChannelName:     rawChannelName,
		MatchedCaptures: captures,
	}

	var eventStart time.Time
	var eventStop time.Time
	var eventTitle string
	var eventDesc string
	var eventCat = "Live Event"
	hasEvent := false

	// Mode D: Zero-Regex AI PPV & Live Sports Parser (Gemini / OpenAI / Ollama)
	if p.Mode == "ai_parser" {
		if s.aiParser == nil {
			return nil, fmt.Errorf("AI parser is not configured")
		}
		leagueHint := ""
		if p.SportsLeagueID != nil {
			leagueHint = strings.TrimSpace(*p.SportsLeagueID)
		}
		aiEv, err := s.aiParser.ParseLiveEvent(ctx, rawChannelName, p.Timezone, leagueHint, now)
		if err != nil {
			return nil, fmt.Errorf("AI PPV parser failed: %w", err)
		}
		if aiEv != nil && aiEv.HasEvent {
			captures["title"] = aiEv.Title
			captures["league"] = aiEv.League
			captures["team1"] = aiEv.Team1
			captures["team2"] = aiEv.Team2
			captures["venue"] = aiEv.Venue
			captures["desc"] = aiEv.Description

			dur := aiEv.DurationMin
			if dur <= 0 {
				dur = p.DefaultDurationM
			}
			if dur <= 0 {
				dur = 180
			}
			eventStart = aiEv.StartTime.UTC()
			eventStop = eventStart.Add(time.Duration(dur) * time.Minute)
			eventTitle = renderAEDTemplate(p.TitleTemplate, captures, aiEv.Title)
			eventDesc = renderAEDTemplate(p.DescTemplate, captures, aiEv.Description)
			if aiEv.Category != "" {
				eventCat = aiEv.Category
			} else if aiEv.League != "" {
				eventCat = aiEv.League
			}
			hasEvent = true
		}
	}

	// Mode B: Sports / League Schedule Matcher
	if p.Mode == "sports_matcher" && s.sportsProvider != nil {
		league := ""
		if p.SportsLeagueID != nil {
			league = strings.TrimSpace(*p.SportsLeagueID)
		}
		var allEvents []SportsEvent
		for dayOffset := 0; dayOffset <= 1; dayOffset++ {
			evs, err := s.sportsProvider.FetchEvents(ctx, league, now.AddDate(0, 0, dayOffset))
			if err == nil {
				allEvents = append(allEvents, evs...)
			}
		}
		matched, score := MatchBestSportsEvent(captures["team1"], captures["team2"], captures["title"], allEvents)
		if matched != nil {
			res.MatchedSport = matched
			res.MatchScore = score
			if captures["league"] == "" {
				captures["league"] = matched.League
			}
			if captures["team1"] == "" {
				captures["team1"] = matched.HomeTeam
			}
			if captures["team2"] == "" {
				captures["team2"] = matched.AwayTeam
			}
			if captures["title"] == "" {
				captures["title"] = matched.Title
			}
			captures["venue"] = matched.Venue
			captures["desc"] = matched.Description

			dur := p.DefaultDurationM
			if dur <= 0 {
				dur = matched.DurationMin
			}
			if dur <= 0 {
				dur = 180
			}
			eventStart = matched.StartTime.UTC()
			eventStop = eventStart.Add(time.Duration(dur) * time.Minute)
			eventTitle = renderAEDTemplate(p.TitleTemplate, captures, matched.Title)
			eventDesc = renderAEDTemplate(p.DescTemplate, captures, matched.Description)
			if matched.League != "" {
				eventCat = matched.League
			}
			hasEvent = true
		}
	}

	// Mode A (or fallback from Mode B when sports API had no match): Regex event time parser
	if !hasEvent && p.Mode != "static_block" && p.Mode != "ai_parser" && len(captures) > 0 {
		if captures["title"] == "" && captures["team1"] != "" && captures["team2"] != "" {
			if captures["league"] != "" {
				captures["title"] = fmt.Sprintf("%s: %s vs %s", captures["league"], captures["team1"], captures["team2"])
			} else {
				captures["title"] = fmt.Sprintf("%s vs %s", captures["team1"], captures["team2"])
			}
		}
		parsedStart, ok := parseEventTime(captures["date"], captures["time"], loc, now)
		if !ok {
			// Default to current hour if regex matched title/teams without an explicit timestamp.
			parsedStart = now.Truncate(time.Hour)
		}
		dur := p.DefaultDurationM
		if dur <= 0 {
			dur = 180
		}
		eventStart = parsedStart.UTC()
		eventStop = eventStart.Add(time.Duration(dur) * time.Minute)
		eventTitle = renderAEDTemplate(p.TitleTemplate, captures, rawChannelName)
		eventDesc = renderAEDTemplate(p.DescTemplate, captures, rawChannelName)
		if captures["league"] != "" {
			eventCat = captures["league"]
		}
		hasEvent = true
	}

	// Build timeline with 3-hour fallback filler blocks outside the live event window.
	var progs []SyntheticProgramme
	const chunkDur = 3 * time.Hour

	appendFillers := func(from, to time.Time) {
		cur := from
		for cur.Before(to) {
			next := cur.Add(chunkDur)
			if next.After(to) {
				next = to
			}
			if next.Sub(cur) >= time.Minute {
				progs = append(progs, SyntheticProgramme{
					StartTime:   cur,
					StopTime:    next,
					Title:       p.FallbackTitle,
					Description: p.FallbackDesc,
					Category:    "Filler",
					IsLive:      false,
					IsFallback:  true,
				})
			}
			cur = next
		}
	}

	if hasEvent {
		if winStart.Before(eventStart) {
			appendFillers(winStart, eventStart)
		}
		progs = append(progs, SyntheticProgramme{
			StartTime:   eventStart,
			StopTime:    eventStop,
			Title:       eventTitle,
			Description: eventDesc,
			Category:    eventCat,
			IsLive:      true,
			IsFallback:  false,
		})
		if eventStop.Before(winStop) {
			appendFillers(eventStop, winStop)
		}
	} else {
		appendFillers(winStart, winStop)
	}

	res.Programmes = progs

	// Render XMLTV snippet preview (first 5 programmes).
	var xmlBuf bytes.Buffer
	limit := len(progs)
	if limit > 5 {
		limit = 5
	}
	for _, pr := range progs[:limit] {
		_ = export.WriteXMLTVProgramme(&xmlBuf, export.XMLTVProgrammeRow{
			ChannelXMLTVID: "aed.preview",
			StartTime:      pr.StartTime,
			StopTime:       pr.StopTime,
			Title:          pr.Title,
			Description:    pr.Description,
			Category:       pr.Category,
			IsLive:         pr.IsLive,
		}, export.EPGFormatConfig{TitleTemplate: "{{title}}"})
	}
	res.XMLTVPreview = xmlBuf.String()
	return res, nil
}

// SyncLayoutAEDs generates and stores synthetic <programme> rows for every channel in layoutID
// that has an aed_profile_id assigned, linking each to a synthetic epg_channel so both XMLTV
// exports and XC get_short_epg serve them seamlessly.
func (s *Service) SyncLayoutAEDs(ctx context.Context, layoutID uuid.UUID) (*SyncStats, error) {
	aedEPGSourceID, err := s.ensureAEDEPGSource(ctx)
	if err != nil {
		return nil, err
	}

	var daysPast, daysFuture int
	if err := s.pool.QueryRow(ctx, `SELECT epg_days_past, epg_days_future FROM layouts WHERE id = $1`, layoutID).Scan(&daysPast, &daysFuture); err != nil {
		return nil, fmt.Errorf("loading layout %s: %w", layoutID, err)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT
			lc.id, lc.custom_name, pc.raw_name,
			ap.id, ap.name, ap.mode, ap.channel_name_regex, ap.sports_league_id,
			ap.default_duration_m, ap.timezone, ap.title_template, ap.desc_template,
			ap.fallback_title, ap.fallback_desc
		FROM layout_channels lc
		JOIN provider_channels pc ON pc.id = lc.provider_channel_id
		JOIN aed_profiles ap ON ap.id = lc.aed_profile_id
		WHERE lc.layout_id = $1 AND lc.aed_profile_id IS NOT NULL
	`, layoutID)
	if err != nil {
		return nil, err
	}

	type jobItem struct {
		layoutChannelID uuid.UUID
		customName      string
		rawName         string
		profile         Profile
	}
	items := make([]jobItem, 0)
	for rows.Next() {
		var it jobItem
		if err := rows.Scan(
			&it.layoutChannelID, &it.customName, &it.rawName,
			&it.profile.ID, &it.profile.Name, &it.profile.Mode,
			&it.profile.ChannelNameRegex, &it.profile.SportsLeagueID,
			&it.profile.DefaultDurationM, &it.profile.Timezone,
			&it.profile.TitleTemplate, &it.profile.DescTemplate,
			&it.profile.FallbackTitle, &it.profile.FallbackDesc,
		); err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, it)
	}
	rows.Close()

	stats := &SyncStats{}
	now := time.Now().UTC()
	winPast := time.Duration(daysPast) * 24 * time.Hour
	winFuture := time.Duration(daysFuture) * 24 * time.Hour
	if winPast <= 0 {
		winPast = 12 * time.Hour
	}
	if winFuture <= 0 {
		winFuture = 48 * time.Hour
	}

	for _, it := range items {
		eval, err := s.EvaluateChannel(ctx, it.profile, it.rawName, now, winPast, winFuture)
		if err != nil {
			return stats, err
		}
		if eval.MatchedSport != nil {
			stats.SportsMatched++
		}

		xmltvID := fmt.Sprintf("aed.%s", it.layoutChannelID.String()[:12])
		var epgChannelID uuid.UUID
		err = s.pool.QueryRow(ctx, `
			INSERT INTO epg_channels (epg_source_id, xmltv_id, display_name, normalized_name)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (epg_source_id, xmltv_id) DO UPDATE SET
				display_name    = EXCLUDED.display_name,
				normalized_name = EXCLUDED.normalized_name
			RETURNING id
		`, aedEPGSourceID, xmltvID, it.customName, ingest.NormalizeName(it.customName)).Scan(&epgChannelID)
		if err != nil {
			return stats, fmt.Errorf("upserting synthetic aed epg channel: %w", err)
		}

		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return stats, err
		}

		if _, err := tx.Exec(ctx, `DELETE FROM epg_programmes WHERE epg_channel_id = $1 AND is_aed_generated = TRUE`, epgChannelID); err != nil {
			_ = tx.Rollback(ctx)
			return stats, err
		}

		progRows := make([][]any, 0, len(eval.Programmes))
		for _, pr := range eval.Programmes {
			progRows = append(progRows, []any{
				epgChannelID, pr.StartTime, pr.StopTime, pr.Title,
				nil, pr.Description, pr.Category, nil, nil, nil,
				pr.IsLive, false, true,
			})
		}

		if len(progRows) > 0 {
			if _, err := tx.CopyFrom(
				ctx,
				pgx.Identifier{"epg_programmes"},
				[]string{
					"epg_channel_id", "start_time", "stop_time", "title",
					"sub_title", "description", "category", "episode_num",
					"icon_url", "rating", "is_live", "is_new", "is_aed_generated",
				},
				pgx.CopyFromRows(progRows),
			); err != nil {
				_ = tx.Rollback(ctx)
				return stats, err
			}
		}

		if _, err := tx.Exec(ctx, `
			UPDATE layout_channels SET epg_channel_id = $2 WHERE id = $1
		`, it.layoutChannelID, epgChannelID); err != nil {
			_ = tx.Rollback(ctx)
			return stats, err
		}

		if err := tx.Commit(ctx); err != nil {
			return stats, err
		}
		stats.ChannelsProcessed++
		stats.ProgrammesCreated += len(progRows)
	}

	return stats, nil
}

func (s *Service) ensureAEDEPGSource(ctx context.Context) (uuid.UUID, error) {
	var id uuid.UUID
	err := s.pool.QueryRow(ctx, `SELECT id FROM epg_sources WHERE name = 'StreamForge AED Synthetic' LIMIT 1`).Scan(&id)
	if err == nil {
		return id, nil
	}
	urlEnc, err := s.cipher.EncryptString("aed://internal")
	if err != nil {
		return uuid.Nil, err
	}
	err = s.pool.QueryRow(ctx, `
		INSERT INTO epg_sources (name, epg_type, url_enc, priority, is_enabled)
		VALUES ('StreamForge AED Synthetic', 'xmltv_url', $1, 999, FALSE)
		RETURNING id
	`, urlEnc).Scan(&id)
	return id, err
}

func renderAEDTemplate(tmpl string, caps map[string]string, fallback string) string {
	if strings.TrimSpace(tmpl) == "" {
		return fallback
	}
	r := strings.NewReplacer(
		"{{title}}", caps["title"],
		"{{league}}", caps["league"],
		"{{team1}}", caps["team1"],
		"{{team2}}", caps["team2"],
		"{{venue}}", caps["venue"],
		"{{desc}}", caps["desc"],
		"{{date}}", caps["date"],
		"{{time}}", caps["time"],
	)
	out := strings.TrimSpace(r.Replace(tmpl))
	out = strings.Trim(out, "-: ")
	if out == "" {
		return fallback
	}
	return out
}

var tzAbbrevRegex = regexp.MustCompile(`(?i)\b(ET|EST|EDT|CT|CST|CDT|MT|MST|MDT|PT|PST|PDT|UTC|GMT|BST)\b`)
var weekdayPrefixRegex = regexp.MustCompile(`(?i)^(mon|tue|wed|thu|fri|sat|sun)[a-z]*\.?\s+`)

func parseEventTime(datePart, timePart string, defaultLoc *time.Location, now time.Time) (time.Time, bool) {
	combined := strings.TrimSpace(strings.TrimSpace(datePart) + " " + strings.TrimSpace(timePart))
	if combined == "" {
		return time.Time{}, false
	}

	// Adjust location if explicit timezone abbreviation appears in the string.
	loc := defaultLoc
	if m := tzAbbrevRegex.FindString(combined); m != "" {
		switch strings.ToUpper(m) {
		case "ET", "EST", "EDT":
			if l, err := time.LoadLocation("America/New_York"); err == nil {
				loc = l
			}
		case "CT", "CST", "CDT":
			if l, err := time.LoadLocation("America/Chicago"); err == nil {
				loc = l
			}
		case "MT", "MST", "MDT":
			if l, err := time.LoadLocation("America/Denver"); err == nil {
				loc = l
			}
		case "PT", "PST", "PDT":
			if l, err := time.LoadLocation("America/Los_Angeles"); err == nil {
				loc = l
			}
		case "UTC", "GMT":
			loc = time.UTC
		case "BST":
			if l, err := time.LoadLocation("Europe/London"); err == nil {
				loc = l
			}
		}
		combined = strings.TrimSpace(tzAbbrevRegex.ReplaceAllString(combined, ""))
	}

	// Strip optional leading weekday ("Sat 10:00 PM" -> "10:00 PM").
	combined = strings.TrimSpace(weekdayPrefixRegex.ReplaceAllString(combined, ""))
	nowLocal := now.In(loc)

	fullLayouts := []string{
		"2006-01-02 15:04",
		"2006-01-02 3:04 PM",
		"01/02/2006 3:04 PM",
		"Jan 2 2006 3:04 PM",
	}
	for _, layout := range fullLayouts {
		if t, err := time.ParseInLocation(layout, combined, loc); err == nil {
			return t.UTC(), true
		}
	}

	monthDayLayouts := []string{
		"Jan 2 3:04 PM",
		"Jan 2 15:04",
		"01/02 3:04 PM",
		"1/2 3:04 PM",
	}
	for _, layout := range monthDayLayouts {
		if t, err := time.ParseInLocation(layout, combined, loc); err == nil {
			resolved := time.Date(nowLocal.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, loc)
			return resolved.UTC(), true
		}
	}

	timeOnlyLayouts := []string{
		"3:04 PM",
		"3:04PM",
		"3 PM",
		"15:04",
	}
	for _, layout := range timeOnlyLayouts {
		if t, err := time.ParseInLocation(layout, combined, loc); err == nil {
			resolved := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), t.Hour(), t.Minute(), 0, 0, loc)
			return resolved.UTC(), true
		}
	}

	return time.Time{}, false
}
