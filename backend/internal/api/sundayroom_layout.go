package api

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/sundayroom"
)

const (
	defaultSundayRoomGuideHours = 24
	maxSundayRoomGuideHours     = 168
)

type sundayRoomLayoutChannel struct {
	id          uuid.UUID
	name        string
	logo        string
	position    int
	primaryEPG  *uuid.UUID
	fallbackEPG *uuid.UUID
	offset      time.Duration
}

type sundayRoomProgramme struct {
	id          int64
	start       time.Time
	stop        time.Time
	title       string
	description string
	icon        string
}

// buildSundayRoomLayoutManifest builds the publish payload from the complete
// layout instead of reusing the interactive guide endpoint, whose 250-channel
// cap is intentional for browser rendering. Playback URLs are deliberately not
// included: SundayRoom owns playback/session resolution and receives metadata
// only from this publishing boundary.
func (s *Server) buildSundayRoomLayoutManifest(ctx context.Context, layoutID uuid.UUID, publishedAt time.Time, hours int) (sundayroom.Manifest, int, error) {
	if hours <= 0 {
		hours = defaultSundayRoomGuideHours
	}
	if hours > maxSundayRoomGuideHours {
		hours = maxSundayRoomGuideHours
	}
	if publishedAt.IsZero() {
		publishedAt = time.Now().UTC()
	}
	publishedAt = publishedAt.UTC()
	windowStart := publishedAt.Truncate(30 * time.Minute)
	windowEnd := windowStart.Add(time.Duration(hours) * time.Hour)

	rows, err := s.pool.Query(ctx, `
		SELECT
			lc.id,
			lc.custom_name,
			COALESCE(NULLIF(lc.custom_logo_url, ''), pc.tvg_logo, ''),
			COALESCE(ec.xmltv_id, pc.tvg_id, ''),
			lc.epg_channel_id,
			lc.fallback_epg_channel_id,
			lc.epg_time_offset_min
		FROM layout_channels lc
		JOIN layout_groups lg ON lg.id = lc.layout_group_id
		JOIN provider_channels pc ON pc.id = lc.provider_channel_id
		LEFT JOIN epg_channels ec ON ec.id = lc.epg_channel_id
		WHERE lc.layout_id = $1
		  AND lc.is_hidden = FALSE
		  AND lg.is_hidden = FALSE
		  AND pc.is_active = TRUE
		ORDER BY lg.sort_order ASC, lc.sort_order ASC, lc.channel_number ASC NULLS LAST, lc.xc_stream_id ASC
	`, layoutID)
	if err != nil {
		return sundayroom.Manifest{}, 0, fmt.Errorf("load SundayRoom layout channels: %w", err)
	}
	defer rows.Close()

	channels := make([]sundayRoomLayoutChannel, 0)
	epglIDs := make(map[uuid.UUID]struct{})
	for rows.Next() {
		var (
			channel                 sundayRoomLayoutChannel
			customName, tvgID, logo string
			offsetMinutes           int
		)
		if err := rows.Scan(
			&channel.id,
			&customName,
			&logo,
			&tvgID,
			&channel.primaryEPG,
			&channel.fallbackEPG,
			&offsetMinutes,
		); err != nil {
			return sundayroom.Manifest{}, 0, fmt.Errorf("scan SundayRoom layout channel: %w", err)
		}
		channel.position = len(channels) + 1
		channel.name = firstNonEmpty(customName, tvgID, fmt.Sprintf("Channel %d", channel.position))
		channel.logo = strings.TrimSpace(logo)
		channel.offset = time.Duration(offsetMinutes) * time.Minute
		if channel.primaryEPG != nil {
			epglIDs[*channel.primaryEPG] = struct{}{}
		}
		if channel.fallbackEPG != nil {
			epglIDs[*channel.fallbackEPG] = struct{}{}
		}
		channels = append(channels, channel)
	}
	if err := rows.Err(); err != nil {
		return sundayroom.Manifest{}, 0, fmt.Errorf("iterate SundayRoom layout channels: %w", err)
	}
	if len(channels) == 0 {
		return sundayroom.Manifest{}, 0, fmt.Errorf("layout has no visible active channels")
	}

	programmesByEPG := make(map[uuid.UUID][]sundayRoomProgramme, len(epglIDs))
	if len(epglIDs) > 0 {
		epglIDsList := make([]uuid.UUID, 0, len(epglIDs))
		for id := range epglIDs {
			epglIDsList = append(epglIDsList, id)
		}
		programRows, err := s.pool.Query(ctx, `
			SELECT epg_channel_id, id, start_time, stop_time,
			       title, COALESCE(description, ''), COALESCE(icon_url, '')
			FROM epg_programmes
			WHERE epg_channel_id = ANY($1)
			  AND stop_time > $2
			  AND start_time < $3
			ORDER BY epg_channel_id, start_time ASC, id ASC
		`, epglIDsList, windowStart, windowEnd)
		if err != nil {
			return sundayroom.Manifest{}, 0, fmt.Errorf("load SundayRoom programmes: %w", err)
		}
		for programRows.Next() {
			var (
				epgID   uuid.UUID
				program sundayRoomProgramme
			)
			if err := programRows.Scan(&epgID, &program.id, &program.start, &program.stop, &program.title, &program.description, &program.icon); err != nil {
				programRows.Close()
				return sundayroom.Manifest{}, 0, fmt.Errorf("scan SundayRoom programme: %w", err)
			}
			programmesByEPG[epgID] = append(programmesByEPG[epgID], program)
		}
		if err := programRows.Err(); err != nil {
			programRows.Close()
			return sundayroom.Manifest{}, 0, fmt.Errorf("iterate SundayRoom programmes: %w", err)
		}
		programRows.Close()
	}

	manifestChannels := make([]sundayroom.Channel, 0, len(channels))
	for _, channel := range channels {
		programmes := programmesByEPGValue(programmesByEPG, channel.primaryEPG)
		if len(programmes) == 0 {
			programmes = programmesByEPGValue(programmesByEPG, channel.fallbackEPG)
		}
		mapped := make([]sundayroom.Program, 0, len(programmes))
		for _, program := range programmes {
			start := program.start.Add(channel.offset)
			stop := program.stop.Add(channel.offset)
			if !stop.After(windowStart) || !start.Before(windowEnd) {
				continue
			}
			mapped = append(mapped, sundayroom.Program{
				ID:          strconv.FormatInt(program.id, 10),
				Title:       firstNonEmpty(program.title, "Programming Info Unavailable"),
				Description: program.description,
				StartsAt:    start.UTC(),
				EndsAt:      stop.UTC(),
				Artwork:     program.icon,
			})
		}
		manifestChannels = append(manifestChannels, sundayroom.Channel{
			ID:       channel.id.String(),
			Name:     channel.name,
			Logo:     channel.logo,
			Position: channel.position,
			Programs: mapped,
		})
	}

	manifest, err := sundayroom.BuildManifest(publishedAt, manifestChannels)
	if err != nil {
		return sundayroom.Manifest{}, 0, fmt.Errorf("build SundayRoom layout manifest: %w", err)
	}
	return manifest, len(manifestChannels), nil
}

func programmesByEPGValue(programmes map[uuid.UUID][]sundayRoomProgramme, id *uuid.UUID) []sundayRoomProgramme {
	if id == nil {
		return nil
	}
	programmesForChannel := programmes[*id]
	if len(programmesForChannel) < 2 {
		return programmesForChannel
	}
	sort.SliceStable(programmesForChannel, func(i, j int) bool {
		return programmesForChannel[i].start.Before(programmesForChannel[j].start)
	})
	return programmesForChannel
}
