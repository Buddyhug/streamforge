package layout

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// BackupBundle is a portable JSON snapshot of a layout, its groups, and its channels.
type BackupBundle struct {
	Version         string          `json:"version"`
	ExportedAt      time.Time       `json:"exported_at"`
	Name            string          `json:"name"`
	Description     *string         `json:"description"`
	EPGDaysPast     int             `json:"epg_days_past"`
	EPGDaysFuture   int             `json:"epg_days_future"`
	EPGFormatConfig json.RawMessage `json:"epg_format_config"`
	Groups          []BackupGroup   `json:"groups"`
}

type BackupGroup struct {
	Name               string          `json:"name"`
	SortOrder          int             `json:"sort_order"`
	IsHidden           bool            `json:"is_hidden"`
	StartingNumber     *int            `json:"starting_number"`
	AutoSyncEnabled    bool            `json:"auto_sync_enabled"`
	SyncIncludeRegex   *string         `json:"sync_include_regex"`
	SyncExcludeRegex   *string         `json:"sync_exclude_regex"`
	DefaultFormatRules json.RawMessage `json:"default_format_rules"`
	Channels           []BackupChannel `json:"channels"`
}

type BackupChannel struct {
	SourceName       string  `json:"source_name"`
	ExternalID       string  `json:"external_id"`
	CustomName       string  `json:"custom_name"`
	ChannelNumber    *int    `json:"channel_number"`
	SortOrder        int     `json:"sort_order"`
	IsHidden         bool    `json:"is_hidden"`
	CustomLogoURL    *string `json:"custom_logo_url"`
	EPGXMLTVID       *string `json:"epg_xmltv_id"`
	EPGMappingLocked bool    `json:"epg_mapping_locked"`
	EPGTimeOffsetMin int     `json:"epg_time_offset_min"`
}

// CloneLayout creates a full deep copy of an existing layout, its groups, and its channels.
func (s *Service) CloneLayout(ctx context.Context, sourceLayoutID uuid.UUID, newName string) (*Layout, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var cloned Layout
	err = tx.QueryRow(ctx, `
		INSERT INTO layouts (name, description, epg_days_past, epg_days_future, epg_format_config)
		SELECT COALESCE(NULLIF($2, ''), name || ' (Copy)'), description, epg_days_past, epg_days_future, epg_format_config
		FROM layouts WHERE id = $1
		RETURNING id, name, description, epg_days_past, epg_days_future, epg_format_config, created_at, updated_at
	`, sourceLayoutID, newName).Scan(
		&cloned.ID, &cloned.Name, &cloned.Description, &cloned.EPGDaysPast,
		&cloned.EPGDaysFuture, &cloned.EPGFormatConfig, &cloned.CreatedAt, &cloned.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("cloning layout: %w", err)
	}

	grpRows, err := tx.Query(ctx, `
		SELECT id, name, sort_order, is_hidden, starting_number,
		       auto_sync_enabled, linked_category_ids, sync_include_regex,
		       sync_exclude_regex, default_format_rules
		FROM layout_groups
		WHERE layout_id = $1
		ORDER BY sort_order ASC
	`, sourceLayoutID)
	if err != nil {
		return nil, err
	}
	type oldGroup struct {
		id                 uuid.UUID
		name               string
		sortOrder          int
		isHidden           bool
		startingNumber     *int
		autoSync           bool
		linkedCats         []uuid.UUID
		incRe              *string
		excRe              *string
		defaultFormatRules []byte
	}
	var oldGroups []oldGroup
	for grpRows.Next() {
		var g oldGroup
		if err := grpRows.Scan(
			&g.id, &g.name, &g.sortOrder, &g.isHidden, &g.startingNumber,
			&g.autoSync, &g.linkedCats, &g.incRe, &g.excRe, &g.defaultFormatRules,
		); err != nil {
			grpRows.Close()
			return nil, err
		}
		oldGroups = append(oldGroups, g)
	}
	grpRows.Close()

	for _, og := range oldGroups {
		var newGroupID uuid.UUID
		if err := tx.QueryRow(ctx, `
			INSERT INTO layout_groups (
				layout_id, name, sort_order, is_hidden, starting_number,
				auto_sync_enabled, linked_category_ids, sync_include_regex,
				sync_exclude_regex, default_format_rules
			)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
			RETURNING id
		`, cloned.ID, og.name, og.sortOrder, og.isHidden, og.startingNumber,
			og.autoSync, og.linkedCats, og.incRe, og.excRe, og.defaultFormatRules,
		).Scan(&newGroupID); err != nil {
			return nil, err
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO layout_channels (
				layout_id, layout_group_id, provider_channel_id, custom_name,
				channel_number, sort_order, is_hidden, custom_logo_url,
				epg_channel_id, aed_profile_id, epg_mapping_locked,
				epg_time_offset_min, epg_format_override, backup_channel_ids
			)
			SELECT
				$1, $2, provider_channel_id, custom_name,
				channel_number, sort_order, is_hidden, custom_logo_url,
				epg_channel_id, aed_profile_id, epg_mapping_locked,
				epg_time_offset_min, epg_format_override, backup_channel_ids
			FROM layout_channels
			WHERE layout_group_id = $3
			ORDER BY sort_order ASC
		`, cloned.ID, newGroupID, og.id); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &cloned, nil
}

// ExportBackup exports a layout into a portable JSON BackupBundle.
func (s *Service) ExportBackup(ctx context.Context, layoutID uuid.UUID) (*BackupBundle, error) {
	b := &BackupBundle{
		Version:    "1.0",
		ExportedAt: time.Now().UTC(),
	}
	err := s.pool.QueryRow(ctx, `
		SELECT name, description, epg_days_past, epg_days_future, epg_format_config
		FROM layouts WHERE id = $1
	`, layoutID).Scan(&b.Name, &b.Description, &b.EPGDaysPast, &b.EPGDaysFuture, &b.EPGFormatConfig)
	if err != nil {
		return nil, err
	}

	groups, err := s.ListGroups(ctx, layoutID)
	if err != nil {
		return nil, err
	}

	b.Groups = make([]BackupGroup, 0, len(groups))
	for _, g := range groups {
		bg := BackupGroup{
			Name:               g.Name,
			SortOrder:          g.SortOrder,
			IsHidden:           g.IsHidden,
			StartingNumber:     g.StartingNumber,
			AutoSyncEnabled:    g.AutoSyncEnabled,
			SyncIncludeRegex:   g.SyncIncludeRegex,
			SyncExcludeRegex:   g.SyncExcludeRegex,
			DefaultFormatRules: g.DefaultFormatRules,
			Channels:           []BackupChannel{},
		}

		rows, err := s.pool.Query(ctx, `
			SELECT
				src.name, pc.external_id, lc.custom_name, lc.channel_number,
				lc.sort_order, lc.is_hidden, lc.custom_logo_url,
				ec.xmltv_id, lc.epg_mapping_locked, lc.epg_time_offset_min
			FROM layout_channels lc
			JOIN provider_channels pc ON pc.id = lc.provider_channel_id
			JOIN sources src ON src.id = pc.source_id
			LEFT JOIN epg_channels ec ON ec.id = lc.epg_channel_id
			WHERE lc.layout_group_id = $1
			ORDER BY lc.sort_order ASC
		`, g.ID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var ch BackupChannel
			if err := rows.Scan(
				&ch.SourceName, &ch.ExternalID, &ch.CustomName, &ch.ChannelNumber,
				&ch.SortOrder, &ch.IsHidden, &ch.CustomLogoURL,
				&ch.EPGXMLTVID, &ch.EPGMappingLocked, &ch.EPGTimeOffsetMin,
			); err != nil {
				rows.Close()
				return nil, err
			}
			bg.Channels = append(bg.Channels, ch)
		}
		rows.Close()
		b.Groups = append(b.Groups, bg)
	}
	return b, nil
}

// RestoreBackup imports a BackupBundle as a brand-new layout, matching provider channels by
// (source_name, external_id) and EPG channels by xmltv_id.
func (s *Service) RestoreBackup(ctx context.Context, b BackupBundle) (*Layout, int, error) {
	if b.Name == "" {
		return nil, 0, fmt.Errorf("backup bundle name is required")
	}
	if b.EPGDaysPast <= 0 {
		b.EPGDaysPast = 1
	}
	if b.EPGDaysFuture <= 0 {
		b.EPGDaysFuture = 7
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var lay Layout
	err = tx.QueryRow(ctx, `
		INSERT INTO layouts (name, description, epg_days_past, epg_days_future, epg_format_config)
		VALUES ($1, $2, $3, $4, COALESCE($5::jsonb, '{"two_line_title":false,"title_template":"{{title}}","second_line_template":"{{sub_title}}","prepend_live_tag":false,"prepend_new_tag":false}'::jsonb))
		RETURNING id, name, description, epg_days_past, epg_days_future, epg_format_config, created_at, updated_at
	`, b.Name, b.Description, b.EPGDaysPast, b.EPGDaysFuture, nullableJSON(b.EPGFormatConfig)).Scan(
		&lay.ID, &lay.Name, &lay.Description, &lay.EPGDaysPast, &lay.EPGDaysFuture,
		&lay.EPGFormatConfig, &lay.CreatedAt, &lay.UpdatedAt,
	)
	if err != nil {
		return nil, 0, err
	}

	restoredChannels := 0
	for _, g := range b.Groups {
		var gid uuid.UUID
		if err := tx.QueryRow(ctx, `
			INSERT INTO layout_groups (
				layout_id, name, sort_order, is_hidden, starting_number,
				auto_sync_enabled, sync_include_regex, sync_exclude_regex, default_format_rules
			)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,COALESCE($9::jsonb, '[]'::jsonb))
			RETURNING id
		`, lay.ID, g.Name, g.SortOrder, g.IsHidden, g.StartingNumber,
			g.AutoSyncEnabled, g.SyncIncludeRegex, g.SyncExcludeRegex, nullableJSON(g.DefaultFormatRules),
		).Scan(&gid); err != nil {
			return nil, 0, err
		}

		for _, ch := range g.Channels {
			var provChID uuid.UUID
			err := tx.QueryRow(ctx, `
				SELECT pc.id
				FROM provider_channels pc
				JOIN sources src ON src.id = pc.source_id
				WHERE src.name = $1 AND pc.external_id = $2
				LIMIT 1
			`, ch.SourceName, ch.ExternalID).Scan(&provChID)
			if err != nil {
				// Skip channels whose upstream provider isn't synced in this environment.
				continue
			}

			var epgID *uuid.UUID
			if ch.EPGXMLTVID != nil && *ch.EPGXMLTVID != "" {
				var matched uuid.UUID
				if err := tx.QueryRow(ctx, `
					SELECT id FROM epg_channels WHERE LOWER(xmltv_id) = LOWER($1) LIMIT 1
				`, *ch.EPGXMLTVID).Scan(&matched); err == nil {
					epgID = &matched
				}
			}

			if _, err := tx.Exec(ctx, `
				INSERT INTO layout_channels (
					layout_id, layout_group_id, provider_channel_id, custom_name,
					channel_number, sort_order, is_hidden, custom_logo_url,
					epg_channel_id, epg_mapping_locked, epg_time_offset_min
				)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
			`, lay.ID, gid, provChID, ch.CustomName, ch.ChannelNumber, ch.SortOrder,
				ch.IsHidden, ch.CustomLogoURL, epgID, ch.EPGMappingLocked, ch.EPGTimeOffsetMin,
			); err != nil {
				return nil, restoredChannels, err
			}
			restoredChannels++
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, 0, err
	}
	return &lay, restoredChannels, nil
}
