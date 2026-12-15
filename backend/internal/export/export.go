package export

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/streamforge/backend/internal/crypto"
)

// M3UChannelRow holds the resolved fields required to write one M3U entry.
type M3UChannelRow struct {
	CustomName    string
	GroupName     string
	ChannelNumber *int
	TvgID         string
	LogoURL       string
	StreamURL     string
	CatchupAttrs  map[string]string
}

// XMLTVChannelRow holds one trimmed XMLTV <channel> entry.
type XMLTVChannelRow struct {
	XMLTVID     string
	DisplayName string
	IconURL     string
}

// XMLTVProgrammeRow holds one trimmed XMLTV <programme> entry.
type XMLTVProgrammeRow struct {
	ChannelXMLTVID string
	StartTime      time.Time
	StopTime       time.Time
	Title          string
	SubTitle       string
	Description    string
	Category       string
	EpisodeNum     string
	IconURL        string
	Rating         string
	IsLive         bool
	IsNew          bool
}

// EPGFormatConfig controls XMLTV title/tag rendering.
type EPGFormatConfig struct {
	TwoLineTitle       bool   `json:"two_line_title"`
	TitleTemplate      string `json:"title_template"`
	SecondLineTemplate string `json:"second_line_template"`
	PrependLiveTag     bool   `json:"prepend_live_tag"`
	PrependNewTag      bool   `json:"prepend_new_tag"`
}

// Service streams trimmed M3U8 and XMLTV (.xml / .xml.gz) outputs directly from PostgreSQL.
type Service struct {
	pool   *pgxpool.Pool
	cipher *crypto.Cipher
}

// NewService constructs a streaming export Service.
func NewService(pool *pgxpool.Pool, cipher *crypto.Cipher) *Service {
	return &Service{pool: pool, cipher: cipher}
}

// StreamLayoutM3U writes a trimmed M3U8 playlist containing only visible groups and channels.
func (s *Service) StreamLayoutM3U(ctx context.Context, layoutID uuid.UUID, w io.Writer) (int, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT
			lc.custom_name,
			lg.name,
			lc.channel_number,
			COALESCE(ec.xmltv_id, pc.tvg_id, ''),
			COALESCE(NULLIF(lc.custom_logo_url, ''), pc.tvg_logo, ''),
			pc.stream_url_enc,
			COALESCE(pc.catchup_attrs, '{}'::jsonb)
		FROM layout_channels lc
		JOIN layout_groups lg ON lg.id = lc.layout_group_id
		JOIN provider_channels pc ON pc.id = lc.provider_channel_id
		LEFT JOIN epg_channels ec ON ec.id = lc.epg_channel_id
		WHERE lc.layout_id = $1
		  AND lc.is_hidden = FALSE
		  AND lg.is_hidden = FALSE
		  AND pc.is_active = TRUE
		ORDER BY lg.sort_order ASC, lc.sort_order ASC, lc.xc_stream_id ASC
	`, layoutID)
	if err != nil {
		return 0, fmt.Errorf("querying layout channels for m3u: %w", err)
	}
	defer rows.Close()

	bw := bufio.NewWriterSize(w, 64*1024)
	if _, err := bw.WriteString("#EXTM3U\n"); err != nil {
		return 0, err
	}

	count := 0
	for rows.Next() {
		var (
			row        M3UChannelRow
			urlEnc     []byte
			catchupRaw []byte
		)
		if err := rows.Scan(
			&row.CustomName,
			&row.GroupName,
			&row.ChannelNumber,
			&row.TvgID,
			&row.LogoURL,
			&urlEnc,
			&catchupRaw,
		); err != nil {
			return count, err
		}
		streamURL, err := s.cipher.DecryptString(urlEnc)
		if err != nil {
			return count, fmt.Errorf("decrypting stream url: %w", err)
		}
		row.StreamURL = streamURL
		if len(catchupRaw) > 0 {
			_ = json.Unmarshal(catchupRaw, &row.CatchupAttrs)
		}

		if err := WriteM3UEntry(bw, row); err != nil {
			return count, err
		}
		count++
	}
	if err := rows.Err(); err != nil {
		return count, err
	}
	return count, bw.Flush()
}

// WriteM3UEntry writes a single #EXTINF + URL entry to w.
func WriteM3UEntry(w io.Writer, ch M3UChannelRow) error {
	var b strings.Builder
	b.WriteString("#EXTINF:-1")
	if ch.TvgID != "" {
		b.WriteString(` tvg-id="`)
		b.WriteString(escapeM3UAttr(ch.TvgID))
		b.WriteByte('"')
	}
	if ch.ChannelNumber != nil {
		b.WriteString(fmt.Sprintf(` tvg-chno="%d"`, *ch.ChannelNumber))
	}
	b.WriteString(` tvg-name="`)
	b.WriteString(escapeM3UAttr(ch.CustomName))
	b.WriteByte('"')
	if ch.LogoURL != "" {
		b.WriteString(` tvg-logo="`)
		b.WriteString(escapeM3UAttr(ch.LogoURL))
		b.WriteByte('"')
	}
	if ch.GroupName != "" {
		b.WriteString(` group-title="`)
		b.WriteString(escapeM3UAttr(ch.GroupName))
		b.WriteByte('"')
	}
	if len(ch.CatchupAttrs) > 0 {
		keys := make([]string, 0, len(ch.CatchupAttrs))
		for k := range ch.CatchupAttrs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if v := ch.CatchupAttrs[k]; v != "" {
				b.WriteByte(' ')
				b.WriteString(k)
				b.WriteString(`="`)
				b.WriteString(escapeM3UAttr(v))
				b.WriteByte('"')
			}
		}
	}
	b.WriteByte(',')
	b.WriteString(ch.CustomName)
	b.WriteByte('\n')
	b.WriteString(ch.StreamURL)
	b.WriteByte('\n')

	_, err := io.WriteString(w, b.String())
	return err
}

func escapeM3UAttr(s string) string {
	s = strings.ReplaceAll(s, `"`, `'`)
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}

// StreamLayoutXMLTV streams a trimmed XMLTV guide containing ONLY <channel> and <programme>
// entries referenced by visible channels in the layout, within the configured day window.
func (s *Service) StreamLayoutXMLTV(ctx context.Context, layoutID uuid.UUID, w io.Writer, useGzip bool) (int, int, error) {
	var (
		daysPast       int
		daysFuture     int
		fmtRaw         []byte
		fillGaps       bool
		gapFillerTitle string
	)
	err := s.pool.QueryRow(ctx, `
		SELECT epg_days_past, epg_days_future, epg_format_config,
		       COALESCE(fill_epg_gaps, FALSE), COALESCE(NULLIF(gap_filler_title, ''), 'Programming Info Unavailable')
		FROM layouts WHERE id = $1
	`, layoutID).Scan(&daysPast, &daysFuture, &fmtRaw, &fillGaps, &gapFillerTitle)
	if err != nil {
		return 0, 0, fmt.Errorf("loading layout %s: %w", layoutID, err)
	}

	var fmtCfg EPGFormatConfig
	_ = json.Unmarshal(fmtRaw, &fmtCfg)
	if fmtCfg.TitleTemplate == "" {
		fmtCfg.TitleTemplate = "{{title}}"
	}

	// Collect distinct EPG channels used by visible channels in visible groups (including optional fallback EPG).
	type mappedEPGChannel struct {
		EPGChannelID         uuid.UUID
		FallbackEPGChannelID *uuid.UUID
		XMLTVID              string
		DisplayName          string
		IconURL              string
		OffsetMin            int
	}

	chRows, err := s.pool.Query(ctx, `
		SELECT DISTINCT ON (ec.xmltv_id)
			ec.id,
			CASE WHEN lc.epg_channel_id IS NOT NULL THEN lc.fallback_epg_channel_id ELSE NULL END,
			ec.xmltv_id,
			lc.custom_name,
			COALESCE(NULLIF(lc.custom_logo_url, ''), pc.tvg_logo, ec.icon_url, ''),
			lc.epg_time_offset_min
		FROM layout_channels lc
		JOIN layout_groups lg ON lg.id = lc.layout_group_id
		JOIN provider_channels pc ON pc.id = lc.provider_channel_id
		JOIN epg_channels ec ON ec.id = COALESCE(lc.epg_channel_id, lc.fallback_epg_channel_id)
		WHERE lc.layout_id = $1
		  AND lc.is_hidden = FALSE
		  AND lg.is_hidden = FALSE
		  AND pc.is_active = TRUE
		ORDER BY ec.xmltv_id, lg.sort_order ASC, lc.sort_order ASC
	`, layoutID)
	if err != nil {
		return 0, 0, fmt.Errorf("querying distinct layout epg channels: %w", err)
	}

	epgChannels := make([]mappedEPGChannel, 0)
	for chRows.Next() {
		var m mappedEPGChannel
		if err := chRows.Scan(&m.EPGChannelID, &m.FallbackEPGChannelID, &m.XMLTVID, &m.DisplayName, &m.IconURL, &m.OffsetMin); err != nil {
			chRows.Close()
			return 0, 0, err
		}
		epgChannels = append(epgChannels, m)
	}
	chRows.Close()
	if err := chRows.Err(); err != nil {
		return 0, 0, err
	}

	var targetWriter io.Writer = w
	var gzw *gzip.Writer
	if useGzip {
		gzw = gzip.NewWriter(w)
		targetWriter = gzw
	}
	bw := bufio.NewWriterSize(targetWriter, 64*1024)

	if _, err := bw.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<tv generator-info-name="StreamForge">` + "\n"); err != nil {
		return 0, 0, err
	}

	for _, ch := range epgChannels {
		if err := WriteXMLTVChannel(bw, XMLTVChannelRow{
			XMLTVID:     ch.XMLTVID,
			DisplayName: ch.DisplayName,
			IconURL:     ch.IconURL,
		}); err != nil {
			return 0, 0, err
		}
	}

	// Stream programmes in bounded chunks of 50 channels at a time so peak RAM stays <2 MB
	// even when exporting 10,000+ channels with 7 days of EPG data.
	progCount := 0
	if len(epgChannels) > 0 {
		now := time.Now().UTC()
		winStart := now.AddDate(0, 0, -daysPast)
		winStop := now.AddDate(0, 0, daysFuture)

		const chunkSize = 50
		for startIdx := 0; startIdx < len(epgChannels); startIdx += chunkSize {
			endIdx := startIdx + chunkSize
			if endIdx > len(epgChannels) {
				endIdx = len(epgChannels)
			}
			chunk := epgChannels[startIdx:endIdx]

			idSet := make(map[uuid.UUID]struct{}, len(chunk)*2)
			chunkIDs := make([]uuid.UUID, 0, len(chunk)*2)
			for _, ch := range chunk {
				if _, ok := idSet[ch.EPGChannelID]; !ok {
					idSet[ch.EPGChannelID] = struct{}{}
					chunkIDs = append(chunkIDs, ch.EPGChannelID)
				}
				if ch.FallbackEPGChannelID != nil {
					if _, ok := idSet[*ch.FallbackEPGChannelID]; !ok {
						idSet[*ch.FallbackEPGChannelID] = struct{}{}
						chunkIDs = append(chunkIDs, *ch.FallbackEPGChannelID)
					}
				}
			}

			pRows, err := s.pool.Query(ctx, `
				SELECT
					epg_channel_id, start_time, stop_time, title,
					COALESCE(sub_title, ''), COALESCE(description, ''),
					COALESCE(category, ''), COALESCE(episode_num, ''),
					COALESCE(icon_url, ''), COALESCE(rating, ''),
					is_live, is_new
				FROM epg_programmes
				WHERE epg_channel_id = ANY($1)
				  AND stop_time >= $2
				  AND start_time <= $3
				ORDER BY epg_channel_id, start_time ASC
			`, chunkIDs, winStart, winStop)
			if err != nil {
				return len(epgChannels), progCount, fmt.Errorf("querying trimmed epg programmes: %w", err)
			}

			progsByChan := make(map[uuid.UUID][]XMLTVProgrammeRow, len(chunkIDs))
			for pRows.Next() {
				var (
					chUUID uuid.UUID
					p      XMLTVProgrammeRow
				)
				if err := pRows.Scan(
					&chUUID, &p.StartTime, &p.StopTime, &p.Title,
					&p.SubTitle, &p.Description, &p.Category, &p.EpisodeNum,
					&p.IconURL, &p.Rating, &p.IsLive, &p.IsNew,
				); err != nil {
					pRows.Close()
					return len(epgChannels), progCount, err
				}
				progsByChan[chUUID] = append(progsByChan[chUUID], p)
			}
			pRows.Close()
			if err := pRows.Err(); err != nil {
				return len(epgChannels), progCount, err
			}

			for _, ch := range chunk {
				delta := time.Duration(ch.OffsetMin) * time.Minute
				shift := func(list []XMLTVProgrammeRow) []XMLTVProgrammeRow {
					if len(list) == 0 {
						return nil
					}
					out := make([]XMLTVProgrammeRow, len(list))
					for i, p := range list {
						p.ChannelXMLTVID = ch.XMLTVID
						if delta != 0 {
							p.StartTime = p.StartTime.Add(delta)
							p.StopTime = p.StopTime.Add(delta)
						}
						out[i] = p
					}
					return out
				}
				primary := shift(progsByChan[ch.EPGChannelID])
				var fallback []XMLTVProgrammeRow
				if ch.FallbackEPGChannelID != nil {
					fallback = shift(progsByChan[*ch.FallbackEPGChannelID])
				}

				merged := MergeFallbackAndFillGaps(primary, fallback, ch.XMLTVID, winStart, winStop, fillGaps, gapFillerTitle)
				for _, p := range merged {
					if err := WriteXMLTVProgramme(bw, p, fmtCfg); err != nil {
						return len(epgChannels), progCount, err
					}
					progCount++
				}
			}
		}
	}

	if _, err := bw.WriteString("</tv>\n"); err != nil {
		return len(epgChannels), progCount, err
	}
	if err := bw.Flush(); err != nil {
		return len(epgChannels), progCount, err
	}
	if gzw != nil {
		if err := gzw.Close(); err != nil {
			return len(epgChannels), progCount, err
		}
	}
	return len(epgChannels), progCount, nil
}

// WriteXMLTVChannel writes one <channel> element.
func WriteXMLTVChannel(w io.Writer, ch XMLTVChannelRow) error {
	var b strings.Builder
	b.WriteString(`  <channel id="`)
	b.WriteString(xmlEscape(ch.XMLTVID))
	b.WriteString("\">\n")
	b.WriteString("    <display-name>")
	b.WriteString(xmlEscape(ch.DisplayName))
	b.WriteString("</display-name>\n")
	if ch.IconURL != "" {
		b.WriteString(`    <icon src="`)
		b.WriteString(xmlEscape(ch.IconURL))
		b.WriteString("\" />\n")
	}
	b.WriteString("  </channel>\n")
	_, err := io.WriteString(w, b.String())
	return err
}

// WriteXMLTVProgramme formats and writes one <programme> element.
func WriteXMLTVProgramme(w io.Writer, p XMLTVProgrammeRow, cfg EPGFormatConfig) error {
	titleText := formatTitle(p, cfg)

	var b strings.Builder
	b.WriteString(`  <programme start="`)
	b.WriteString(p.StartTime.UTC().Format("20060102150405 +0000"))
	b.WriteString(`" stop="`)
	b.WriteString(p.StopTime.UTC().Format("20060102150405 +0000"))
	b.WriteString(`" channel="`)
	b.WriteString(xmlEscape(p.ChannelXMLTVID))
	b.WriteString("\">\n")

	b.WriteString(`    <title lang="en">`)
	b.WriteString(titleText)
	b.WriteString("</title>\n")

	if p.SubTitle != "" && !cfg.TwoLineTitle {
		b.WriteString(`    <sub-title lang="en">`)
		b.WriteString(xmlEscape(p.SubTitle))
		b.WriteString("</sub-title>\n")
	}
	if p.Description != "" {
		b.WriteString(`    <desc lang="en">`)
		b.WriteString(xmlEscape(p.Description))
		b.WriteString("</desc>\n")
	}
	if p.Category != "" {
		b.WriteString(`    <category lang="en">`)
		b.WriteString(xmlEscape(p.Category))
		b.WriteString("</category>\n")
	}
	if p.EpisodeNum != "" {
		b.WriteString(`    <episode-num system="onscreen">`)
		b.WriteString(xmlEscape(p.EpisodeNum))
		b.WriteString("</episode-num>\n")
	}
	if p.IconURL != "" {
		b.WriteString(`    <icon src="`)
		b.WriteString(xmlEscape(p.IconURL))
		b.WriteString("\" />\n")
	}
	if p.Rating != "" {
		rTrim := strings.TrimSpace(p.Rating)
		if strings.HasPrefix(strings.ToUpper(rTrim), "IMDB ") {
			val := strings.TrimSpace(rTrim[5:])
			b.WriteString(`    <star-rating system="IMDb"><value>`)
			b.WriteString(xmlEscape(val))
			b.WriteString("</value></star-rating>\n")
		} else if strings.Contains(rTrim, "/10") {
			b.WriteString("    <star-rating><value>")
			b.WriteString(xmlEscape(rTrim))
			b.WriteString("</value></star-rating>\n")
		} else {
			b.WriteString("    <rating><value>")
			b.WriteString(xmlEscape(rTrim))
			b.WriteString("</value></rating>\n")
		}
	}
	if p.IsLive {
		b.WriteString("    <live />\n")
	}
	if p.IsNew {
		b.WriteString("    <new />\n")
	}
	b.WriteString("  </programme>\n")

	_, err := io.WriteString(w, b.String())
	return err
}

// FormatProgrammeLines renders line1 and optional line2 for a programme according to EPGFormatConfig.
func FormatProgrammeLines(p XMLTVProgrammeRow, cfg EPGFormatConfig) (string, string) {
	tmpl1 := cfg.TitleTemplate
	if tmpl1 == "" {
		tmpl1 = "{{title}}"
	}
	line1 := renderTemplate(tmpl1, p)
	if cfg.PrependLiveTag && p.IsLive && !strings.Contains(line1, "[LIVE]") {
		line1 = "[LIVE] " + line1
	}
	if cfg.PrependNewTag && p.IsNew && !strings.Contains(line1, "[NEW]") {
		line1 = "[NEW] " + line1
	}

	line2 := ""
	if cfg.TwoLineTitle && cfg.SecondLineTemplate != "" {
		line2 = strings.TrimSpace(renderTemplate(cfg.SecondLineTemplate, p))
		// Strip dangling separators when one or both template fields (e.g. "{{episode_num}} - {{sub_title}}") were empty
		line2 = strings.TrimSpace(strings.Trim(line2, "-•|:–—"))
	}
	return line1, line2
}

func formatTitle(p XMLTVProgrammeRow, cfg EPGFormatConfig) string {
	line1, line2 := FormatProgrammeLines(p, cfg)
	if line2 != "" {
		return xmlEscape(line1) + "&#10;" + xmlEscape(line2)
	}
	return xmlEscape(line1)
}

func renderTemplate(tmpl string, p XMLTVProgrammeRow) string {
	liveTag := ""
	if p.IsLive {
		liveTag = "[LIVE]"
	}
	newTag := ""
	if p.IsNew {
		newTag = "[NEW]"
	}
	r := strings.NewReplacer(
		"{{title}}", p.Title,
		"{{sub_title}}", p.SubTitle,
		"{{episode_num}}", p.EpisodeNum,
		"{{category}}", p.Category,
		"{{rating}}", p.Rating,
		"{{live_tag}}", liveTag,
		"{{new_tag}}", newTag,
	)
	return strings.TrimSpace(r.Replace(tmpl))
}

func xmlEscape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// MergeFallbackAndFillGaps merges non-overlapping programmes from a secondary fallback EPG into
// the primary schedule and optionally fills remaining uncovered gaps (>= 15m) with 2-hour filler blocks.
func MergeFallbackAndFillGaps(
	primary []XMLTVProgrammeRow,
	fallback []XMLTVProgrammeRow,
	channelXMLTVID string,
	winStart, winStop time.Time,
	fillGaps bool,
	fillerTitle string,
) []XMLTVProgrammeRow {
	merged := make([]XMLTVProgrammeRow, 0, len(primary)+len(fallback))
	merged = append(merged, primary...)

	for _, fb := range fallback {
		overlaps := false
		for _, pr := range primary {
			if fb.StartTime.Before(pr.StopTime) && fb.StopTime.After(pr.StartTime) {
				overlaps = true
				break
			}
		}
		if !overlaps {
			merged = append(merged, fb)
		}
	}

	sort.Slice(merged, func(i, j int) bool {
		return merged[i].StartTime.Before(merged[j].StartTime)
	})

	if !fillGaps || !winStop.After(winStart) {
		return merged
	}
	if strings.TrimSpace(fillerTitle) == "" {
		fillerTitle = "Programming Info Unavailable"
	}

	const minGap = 15 * time.Minute
	const chunk = 2 * time.Hour

	emitGap := func(out *[]XMLTVProgrammeRow, from, to time.Time) {
		for cur := from; to.Sub(cur) >= minGap; {
			next := cur.Add(chunk)
			if next.After(to) {
				next = to
			}
			*out = append(*out, XMLTVProgrammeRow{
				ChannelXMLTVID: channelXMLTVID,
				StartTime:      cur,
				StopTime:       next,
				Title:          fillerTitle,
				Description:    "Automatic gap filler generated by StreamForge.",
				Category:       "Filler",
			})
			cur = next
		}
	}

	withGaps := make([]XMLTVProgrammeRow, 0, len(merged)+8)
	cursor := winStart.Truncate(30 * time.Minute)
	for _, p := range merged {
		if p.StartTime.After(cursor) {
			emitGap(&withGaps, cursor, p.StartTime)
		}
		withGaps = append(withGaps, p)
		if p.StopTime.After(cursor) {
			cursor = p.StopTime
		}
	}
	if winStop.After(cursor) {
		emitGap(&withGaps, cursor, winStop)
	}
	return withGaps
}
