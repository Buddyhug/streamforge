package layout

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

// AutoSyncStats reports how many groups were evaluated and channels inserted.
type AutoSyncStats struct {
	GroupsProcessed int `json:"groups_processed"`
	ChannelsAdded   int `json:"channels_added"`
	ChannelsSkipped int `json:"channels_skipped"`
}

// RunAutoSyncForSource executes auto-sync rules for all layout_groups linked to any category of sourceID.
func (s *Service) RunAutoSyncForSource(ctx context.Context, sourceID uuid.UUID) (*AutoSyncStats, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT lg.id
		FROM layout_groups lg
		JOIN provider_categories pc ON pc.id = ANY(lg.linked_category_ids)
		WHERE lg.auto_sync_enabled = TRUE
		  AND pc.source_id = $1
	`, sourceID)
	if err != nil {
		return nil, fmt.Errorf("finding auto-sync groups for source: %w", err)
	}
	var groupIDs []uuid.UUID
	for rows.Next() {
		var gid uuid.UUID
		if err := rows.Scan(&gid); err != nil {
			rows.Close()
			return nil, err
		}
		groupIDs = append(groupIDs, gid)
	}
	rows.Close()

	return s.runAutoSyncGroups(ctx, groupIDs)
}

// RunAutoSyncForLayout executes auto-sync rules for all auto-sync enabled groups in a layout.
func (s *Service) RunAutoSyncForLayout(ctx context.Context, layoutID uuid.UUID) (*AutoSyncStats, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id
		FROM layout_groups
		WHERE layout_id = $1
		  AND auto_sync_enabled = TRUE
		  AND cardinality(linked_category_ids) > 0
	`, layoutID)
	if err != nil {
		return nil, fmt.Errorf("finding auto-sync groups for layout: %w", err)
	}
	var groupIDs []uuid.UUID
	for rows.Next() {
		var gid uuid.UUID
		if err := rows.Scan(&gid); err != nil {
			rows.Close()
			return nil, err
		}
		groupIDs = append(groupIDs, gid)
	}
	rows.Close()

	return s.runAutoSyncGroups(ctx, groupIDs)
}

func (s *Service) runAutoSyncGroups(ctx context.Context, groupIDs []uuid.UUID) (*AutoSyncStats, error) {
	stats := &AutoSyncStats{}
	for _, gid := range groupIDs {
		added, skipped, err := s.syncSingleGroup(ctx, gid)
		if err != nil {
			return stats, err
		}
		stats.GroupsProcessed++
		stats.ChannelsAdded += added
		stats.ChannelsSkipped += skipped
	}
	return stats, nil
}

func (s *Service) syncSingleGroup(ctx context.Context, groupID uuid.UUID) (int, int, error) {
	var (
		layoutID        uuid.UUID
		linkedCatIDs    []uuid.UUID
		includeRegexStr *string
		excludeRegexStr *string
		startingNumber  *int
		rulesRaw        []byte
	)
	err := s.pool.QueryRow(ctx, `
		SELECT layout_id, linked_category_ids, sync_include_regex, sync_exclude_regex, starting_number, COALESCE(default_format_rules, '[]'::jsonb)
		FROM layout_groups
		WHERE id = $1
	`, groupID).Scan(&layoutID, &linkedCatIDs, &includeRegexStr, &excludeRegexStr, &startingNumber, &rulesRaw)
	if err != nil {
		return 0, 0, fmt.Errorf("loading auto-sync group %s: %w", groupID, err)
	}
	if len(linkedCatIDs) == 0 {
		return 0, 0, nil
	}

	var incRe, excRe *regexp.Regexp
	if includeRegexStr != nil && strings.TrimSpace(*includeRegexStr) != "" {
		incRe, err = regexp.Compile(strings.TrimSpace(*includeRegexStr))
		if err != nil {
			return 0, 0, fmt.Errorf("invalid sync_include_regex: %w", err)
		}
	}
	if excludeRegexStr != nil && strings.TrimSpace(*excludeRegexStr) != "" {
		excRe, err = regexp.Compile(strings.TrimSpace(*excludeRegexStr))
		if err != nil {
			return 0, 0, fmt.Errorf("invalid sync_exclude_regex: %w", err)
		}
	}

	var rules []FormatRule
	if len(rulesRaw) > 0 {
		_ = json.Unmarshal(rulesRaw, &rules)
	}

	// Find active provider channels in linked categories that are neither already in this group
	// nor tombstoned in layout_exclusions.
	candRows, err := s.pool.Query(ctx, `
		SELECT pc.id, pc.raw_name, pc.normalized_name, pc.tvg_id
		FROM provider_channels pc
		WHERE pc.category_id = ANY($1)
		  AND pc.is_active = TRUE
		  AND NOT EXISTS (
			  SELECT 1 FROM layout_channels lc
			  WHERE lc.layout_group_id = $2 AND lc.provider_channel_id = pc.id
		  )
		  AND NOT EXISTS (
			  SELECT 1 FROM layout_exclusions le
			  WHERE le.layout_group_id = $2 AND le.provider_channel_id = pc.id
		  )
		ORDER BY pc.raw_name ASC
	`, linkedCatIDs, groupID)
	if err != nil {
		return 0, 0, fmt.Errorf("querying auto-sync candidate channels: %w", err)
	}

	type candidate struct {
		id             uuid.UUID
		rawName        string
		normalizedName string
		tvgID          *string
	}
	cands := make([]candidate, 0)
	for candRows.Next() {
		var c candidate
		if err := candRows.Scan(&c.id, &c.rawName, &c.normalizedName, &c.tvgID); err != nil {
			candRows.Close()
			return 0, 0, err
		}
		cands = append(cands, c)
	}
	candRows.Close()

	if len(cands) == 0 {
		return 0, 0, nil
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var nextOrder int
	_ = tx.QueryRow(ctx, `SELECT COALESCE(MAX(sort_order) + 1, 0) FROM layout_channels WHERE layout_group_id = $1`, groupID).Scan(&nextOrder)

	var nextNumber *int
	var maxNum *int
	_ = tx.QueryRow(ctx, `SELECT MAX(channel_number) FROM layout_channels WHERE layout_group_id = $1`, groupID).Scan(&maxNum)
	if maxNum != nil {
		n := *maxNum + 1
		nextNumber = &n
	} else if startingNumber != nil {
		n := *startingNumber
		nextNumber = &n
	}

	added := 0
	skipped := 0
	for _, c := range cands {
		if incRe != nil && !incRe.MatchString(c.rawName) {
			skipped++
			continue
		}
		if excRe != nil && excRe.MatchString(c.rawName) {
			skipped++
			continue
		}

		customName := c.rawName
		if len(rules) > 0 {
			if formatted, err := ApplyFormatRules(c.rawName, rules); err == nil && strings.TrimSpace(formatted) != "" {
				customName = formatted
			}
		}

		// Tiered EPG lookup: exact tvg_id -> exact normalized_name.
		var epgChannelID *uuid.UUID
		if c.tvgID != nil && *c.tvgID != "" {
			var matched uuid.UUID
			if err := tx.QueryRow(ctx, `
				SELECT ec.id
				FROM epg_channels ec
				JOIN epg_sources es ON es.id = ec.epg_source_id
				WHERE es.is_enabled = TRUE AND LOWER(ec.xmltv_id) = LOWER($1)
				ORDER BY es.priority ASC
				LIMIT 1
			`, *c.tvgID).Scan(&matched); err == nil {
				epgChannelID = &matched
			}
		}
		if epgChannelID == nil && c.normalizedName != "" {
			var matched uuid.UUID
			if err := tx.QueryRow(ctx, `
				SELECT ec.id
				FROM epg_channels ec
				JOIN epg_sources es ON es.id = ec.epg_source_id
				WHERE es.is_enabled = TRUE AND ec.normalized_name = $1
				ORDER BY es.priority ASC
				LIMIT 1
			`, c.normalizedName).Scan(&matched); err == nil {
				epgChannelID = &matched
			}
		}

		var chNum *int
		if nextNumber != nil {
			val := *nextNumber
			chNum = &val
			*nextNumber++
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO layout_channels (
				layout_id, layout_group_id, provider_channel_id,
				custom_name, channel_number, sort_order, epg_channel_id
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
		`, layoutID, groupID, c.id, customName, chNum, nextOrder, epgChannelID); err != nil {
			return added, skipped, fmt.Errorf("inserting auto-synced channel: %w", err)
		}
		nextOrder++
		added++
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, 0, err
	}
	return added, skipped, nil
}
