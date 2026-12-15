package layout

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Layout represents a top-level custom playlist layout.
type Layout struct {
	ID              uuid.UUID       `json:"id"`
	Name            string          `json:"name"`
	Description     *string         `json:"description"`
	EPGDaysPast     int             `json:"epg_days_past"`
	EPGDaysFuture   int             `json:"epg_days_future"`
	EPGFormatConfig json.RawMessage `json:"epg_format_config"`
	FillEPGGaps     bool            `json:"fill_epg_gaps"`
	GapFillerTitle  string          `json:"gap_filler_title"`
	ChannelCount    int             `json:"channel_count"`
	GroupCount      int             `json:"group_count"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

// LayoutUpdate carries mutable layout-level fields including two-line EPG formatting config.
type LayoutUpdate struct {
	Name            *string          `json:"name"`
	Description     *string          `json:"description"`
	EPGDaysPast     *int             `json:"epg_days_past"`
	EPGDaysFuture   *int             `json:"epg_days_future"`
	EPGFormatConfig *json.RawMessage `json:"epg_format_config"`
	FillEPGGaps     *bool            `json:"fill_epg_gaps"`
	GapFillerTitle  *string          `json:"gap_filler_title"`
}

// Group represents a custom category inside a layout.
type Group struct {
	ID                 uuid.UUID       `json:"id"`
	LayoutID           uuid.UUID       `json:"layout_id"`
	Name               string          `json:"name"`
	SortOrder          int             `json:"sort_order"`
	IsHidden           bool            `json:"is_hidden"`
	StartingNumber     *int            `json:"starting_number"`
	AutoSyncEnabled    bool            `json:"auto_sync_enabled"`
	LinkedCategoryIDs  []uuid.UUID     `json:"linked_category_ids"`
	SyncIncludeRegex   *string         `json:"sync_include_regex"`
	SyncExcludeRegex   *string         `json:"sync_exclude_regex"`
	DefaultFormatRules json.RawMessage `json:"default_format_rules"`
	ChannelCount       int             `json:"channel_count"`
	ExclusionCount     int             `json:"exclusion_count"`
	CreatedAt          time.Time       `json:"created_at"`
}

// GroupUpdate carries mutable fields for updating a layout_group including auto-sync config.
type GroupUpdate struct {
	Name               *string          `json:"name"`
	IsHidden           *bool            `json:"is_hidden"`
	StartingNumber     *int             `json:"starting_number"`
	AutoSyncEnabled    *bool            `json:"auto_sync_enabled"`
	LinkedCategoryIDs  *[]uuid.UUID     `json:"linked_category_ids"`
	SyncIncludeRegex   *string          `json:"sync_include_regex"`
	SyncExcludeRegex   *string          `json:"sync_exclude_regex"`
	DefaultFormatRules *json.RawMessage `json:"default_format_rules"`
}

// Channel represents a customized channel entry inside a layout group.
type Channel struct {
	ID                uuid.UUID  `json:"id"`
	LayoutID          uuid.UUID  `json:"layout_id"`
	LayoutGroupID     uuid.UUID  `json:"layout_group_id"`
	GroupName         string     `json:"group_name"`
	ProviderChannelID uuid.UUID  `json:"provider_channel_id"`
	SourceID          uuid.UUID  `json:"source_id"`
	SourceName        string     `json:"source_name"`
	XCStreamID        int        `json:"xc_stream_id"`
	CustomName        string     `json:"custom_name"`
	ProviderRawName   string     `json:"provider_raw_name"`
	ProviderActive    bool       `json:"provider_active"`
	ChannelNumber     *int       `json:"channel_number"`
	SortOrder         int        `json:"sort_order"`
	IsHidden          bool       `json:"is_hidden"`
	CustomLogoURL     *string    `json:"custom_logo_url"`
	ProviderLogoURL   *string    `json:"provider_logo_url"`
	EPGChannelID         *uuid.UUID  `json:"epg_channel_id"`
	EPGXMLTVID           *string     `json:"epg_xmltv_id"`
	EPGDisplayName       *string     `json:"epg_display_name"`
	FallbackEPGChannelID *uuid.UUID  `json:"fallback_epg_channel_id"`
	FallbackEPGXMLTVID   *string     `json:"fallback_epg_xmltv_id"`
	AEDProfileID         *uuid.UUID  `json:"aed_profile_id"`
	AEDProfileName    *string     `json:"aed_profile_name"`
	EPGMappingLocked  bool        `json:"epg_mapping_locked"`
	EPGTimeOffsetMin  int         `json:"epg_time_offset_min"`
	BackupChannelIDs  []uuid.UUID `json:"backup_channel_ids"`
	HealthStatus      string      `json:"health_status"`
	HealthLatencyMs   *int        `json:"health_latency_ms"`
	HealthResolution  *string     `json:"health_resolution"`
}

// ChannelUpdate carries mutable fields for updating a layout_channel.
type ChannelUpdate struct {
	CustomName       *string      `json:"custom_name"`
	LayoutGroupID    *uuid.UUID   `json:"layout_group_id"`
	ChannelNumber    *int         `json:"channel_number"`
	SortOrder        *int         `json:"sort_order"`
	IsHidden         *bool        `json:"is_hidden"`
	CustomLogoURL    *string      `json:"custom_logo_url"`
	EPGChannelID         *uuid.UUID   `json:"epg_channel_id"`
	ClearEPG             bool         `json:"clear_epg"`
	FallbackEPGChannelID *uuid.UUID   `json:"fallback_epg_channel_id"`
	ClearFallbackEPG     bool         `json:"clear_fallback_epg"`
	AEDProfileID         *uuid.UUID   `json:"aed_profile_id"`
	ClearAED         bool         `json:"clear_aed"`
	EPGTimeOffsetMin *int         `json:"epg_time_offset_min"`
	BackupChannelIDs *[]uuid.UUID `json:"backup_channel_ids"`
}

// Service provides CRUD, bulk editing, and auto-sync operations for layouts, groups, and channels.
type Service struct {
	pool *pgxpool.Pool
}

// NewService constructs a layout Service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func (s *Service) ListLayouts(ctx context.Context) ([]Layout, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT
			l.id, l.name, l.description, l.epg_days_past, l.epg_days_future,
			l.epg_format_config, l.fill_epg_gaps, l.gap_filler_title,
			l.created_at, l.updated_at,
			(SELECT COUNT(*) FROM layout_groups lg WHERE lg.layout_id = l.id) AS group_count,
			(SELECT COUNT(*) FROM layout_channels lc WHERE lc.layout_id = l.id) AS channel_count
		FROM layouts l
		ORDER BY l.created_at DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("listing layouts: %w", err)
	}
	defer rows.Close()

	out := make([]Layout, 0)
	for rows.Next() {
		var item Layout
		if err := rows.Scan(
			&item.ID, &item.Name, &item.Description, &item.EPGDaysPast, &item.EPGDaysFuture,
			&item.EPGFormatConfig, &item.FillEPGGaps, &item.GapFillerTitle,
			&item.CreatedAt, &item.UpdatedAt, &item.GroupCount, &item.ChannelCount,
		); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Service) CreateLayout(ctx context.Context, name string, description *string, daysPast, daysFuture int) (*Layout, error) {
	if daysPast <= 0 {
		daysPast = 1
	}
	if daysFuture <= 0 {
		daysFuture = 7
	}
	var item Layout
	err := s.pool.QueryRow(ctx, `
		INSERT INTO layouts (name, description, epg_days_past, epg_days_future)
		VALUES ($1, $2, $3, $4)
		RETURNING id, name, description, epg_days_past, epg_days_future, epg_format_config, fill_epg_gaps, gap_filler_title, created_at, updated_at
	`, name, description, daysPast, daysFuture).Scan(
		&item.ID, &item.Name, &item.Description, &item.EPGDaysPast, &item.EPGDaysFuture,
		&item.EPGFormatConfig, &item.FillEPGGaps, &item.GapFillerTitle, &item.CreatedAt, &item.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("creating layout: %w", err)
	}
	return &item, nil
}

func (s *Service) UpdateLayout(ctx context.Context, id uuid.UUID, u LayoutUpdate) (*Layout, error) {
	var fmtJSON []byte
	if u.EPGFormatConfig != nil {
		fmtJSON = *u.EPGFormatConfig
	}
	var item Layout
	err := s.pool.QueryRow(ctx, `
		UPDATE layouts
		SET
			name              = COALESCE($2, name),
			description       = COALESCE($3, description),
			epg_days_past     = COALESCE($4, epg_days_past),
			epg_days_future   = COALESCE($5, epg_days_future),
			epg_format_config = COALESCE($6::jsonb, epg_format_config),
			fill_epg_gaps     = COALESCE($7, fill_epg_gaps),
			gap_filler_title  = COALESCE($8, gap_filler_title),
			updated_at        = NOW()
		WHERE id = $1
		RETURNING id, name, description, epg_days_past, epg_days_future, epg_format_config, fill_epg_gaps, gap_filler_title, created_at, updated_at
	`, id, u.Name, u.Description, u.EPGDaysPast, u.EPGDaysFuture, nullableJSON(fmtJSON), u.FillEPGGaps, u.GapFillerTitle).Scan(
		&item.ID, &item.Name, &item.Description, &item.EPGDaysPast, &item.EPGDaysFuture,
		&item.EPGFormatConfig, &item.FillEPGGaps, &item.GapFillerTitle, &item.CreatedAt, &item.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("updating layout: %w", err)
	}
	return &item, nil
}

func (s *Service) DeleteLayout(ctx context.Context, id uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM layouts WHERE id = $1`, id)
	return err
}

func (s *Service) ListGroups(ctx context.Context, layoutID uuid.UUID) ([]Group, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT
			g.id, g.layout_id, g.name, g.sort_order, g.is_hidden, g.starting_number,
			g.auto_sync_enabled, g.linked_category_ids, g.sync_include_regex, g.sync_exclude_regex,
			COALESCE(g.default_format_rules, '[]'::jsonb), g.created_at,
			(SELECT COUNT(*) FROM layout_channels lc WHERE lc.layout_group_id = g.id) AS channel_count,
			(SELECT COUNT(*) FROM layout_exclusions le WHERE le.layout_group_id = g.id) AS exclusion_count
		FROM layout_groups g
		WHERE g.layout_id = $1
		ORDER BY g.sort_order ASC, g.created_at ASC
	`, layoutID)
	if err != nil {
		return nil, fmt.Errorf("listing layout groups: %w", err)
	}
	defer rows.Close()

	out := make([]Group, 0)
	for rows.Next() {
		var g Group
		if err := rows.Scan(
			&g.ID, &g.LayoutID, &g.Name, &g.SortOrder, &g.IsHidden, &g.StartingNumber,
			&g.AutoSyncEnabled, &g.LinkedCategoryIDs, &g.SyncIncludeRegex, &g.SyncExcludeRegex,
			&g.DefaultFormatRules, &g.CreatedAt, &g.ChannelCount, &g.ExclusionCount,
		); err != nil {
			return nil, err
		}
		if g.LinkedCategoryIDs == nil {
			g.LinkedCategoryIDs = []uuid.UUID{}
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Service) CreateGroup(ctx context.Context, layoutID uuid.UUID, name string, startingNumber *int) (*Group, error) {
	var nextOrder int
	_ = s.pool.QueryRow(ctx, `SELECT COALESCE(MAX(sort_order) + 1, 0) FROM layout_groups WHERE layout_id = $1`, layoutID).Scan(&nextOrder)

	var g Group
	err := s.pool.QueryRow(ctx, `
		INSERT INTO layout_groups (layout_id, name, sort_order, starting_number)
		VALUES ($1, $2, $3, $4)
		RETURNING id, layout_id, name, sort_order, is_hidden, starting_number,
			auto_sync_enabled, linked_category_ids, sync_include_regex, sync_exclude_regex,
			COALESCE(default_format_rules, '[]'::jsonb), created_at
	`, layoutID, name, nextOrder, startingNumber).Scan(
		&g.ID, &g.LayoutID, &g.Name, &g.SortOrder, &g.IsHidden, &g.StartingNumber,
		&g.AutoSyncEnabled, &g.LinkedCategoryIDs, &g.SyncIncludeRegex, &g.SyncExcludeRegex,
		&g.DefaultFormatRules, &g.CreatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("creating layout group: %w", err)
	}
	if g.LinkedCategoryIDs == nil {
		g.LinkedCategoryIDs = []uuid.UUID{}
	}
	return &g, nil
}

func (s *Service) UpdateGroup(ctx context.Context, layoutID, groupID uuid.UUID, u GroupUpdate) (*Group, error) {
	var linkedIDs []uuid.UUID
	updateLinked := false
	if u.LinkedCategoryIDs != nil {
		linkedIDs = *u.LinkedCategoryIDs
		updateLinked = true
	}
	var rulesRaw []byte
	if u.DefaultFormatRules != nil {
		rulesRaw = *u.DefaultFormatRules
	}

	var g Group
	err := s.pool.QueryRow(ctx, `
		UPDATE layout_groups
		SET
			name                 = COALESCE($3, name),
			is_hidden            = COALESCE($4, is_hidden),
			starting_number      = COALESCE($5, starting_number),
			auto_sync_enabled    = COALESCE($6, auto_sync_enabled),
			linked_category_ids  = CASE WHEN $7 THEN $8::uuid[] ELSE linked_category_ids END,
			sync_include_regex   = COALESCE($9, sync_include_regex),
			sync_exclude_regex   = COALESCE($10, sync_exclude_regex),
			default_format_rules = COALESCE($11::jsonb, default_format_rules)
		WHERE id = $2 AND layout_id = $1
		RETURNING id, layout_id, name, sort_order, is_hidden, starting_number,
			auto_sync_enabled, linked_category_ids, sync_include_regex, sync_exclude_regex,
			COALESCE(default_format_rules, '[]'::jsonb), created_at
	`, layoutID, groupID, u.Name, u.IsHidden, u.StartingNumber, u.AutoSyncEnabled,
		updateLinked, linkedIDs, u.SyncIncludeRegex, u.SyncExcludeRegex, nullableJSON(rulesRaw),
	).Scan(
		&g.ID, &g.LayoutID, &g.Name, &g.SortOrder, &g.IsHidden, &g.StartingNumber,
		&g.AutoSyncEnabled, &g.LinkedCategoryIDs, &g.SyncIncludeRegex, &g.SyncExcludeRegex,
		&g.DefaultFormatRules, &g.CreatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("updating layout group: %w", err)
	}
	if g.LinkedCategoryIDs == nil {
		g.LinkedCategoryIDs = []uuid.UUID{}
	}
	return &g, nil
}

func (s *Service) DeleteGroup(ctx context.Context, layoutID, groupID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM layout_groups WHERE id = $2 AND layout_id = $1`, layoutID, groupID)
	return err
}

func (s *Service) ClearGroupExclusions(ctx context.Context, groupID uuid.UUID) (int, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM layout_exclusions WHERE layout_group_id = $1`, groupID)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

func (s *Service) ReorderGroups(ctx context.Context, layoutID uuid.UUID, groupIDs []uuid.UUID) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	for idx, gid := range groupIDs {
		if _, err := tx.Exec(ctx, `
			UPDATE layout_groups SET sort_order = $1 WHERE id = $2 AND layout_id = $3
		`, idx, gid, layoutID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Service) ListChannels(ctx context.Context, layoutID uuid.UUID, groupID *uuid.UUID, query string, hiddenFilter *bool) ([]Channel, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT
			lc.id, lc.layout_id, lc.layout_group_id, lg.name,
			lc.provider_channel_id, pc.source_id, src.name,
			lc.xc_stream_id, lc.custom_name, pc.raw_name, pc.is_active,
			lc.channel_number, lc.sort_order, lc.is_hidden,
			lc.custom_logo_url, pc.tvg_logo,
			lc.epg_channel_id, ec.xmltv_id, ec.display_name,
			lc.fallback_epg_channel_id, fec.xmltv_id,
			lc.aed_profile_id, ap.name,
			lc.epg_mapping_locked, lc.epg_time_offset_min, lc.backup_channel_ids,
			COALESCE(pc.health_status, 'unknown'), pc.health_latency_ms, pc.health_resolution
		FROM layout_channels lc
		JOIN layout_groups lg ON lg.id = lc.layout_group_id
		JOIN provider_channels pc ON pc.id = lc.provider_channel_id
		JOIN sources src ON src.id = pc.source_id
		LEFT JOIN epg_channels ec ON ec.id = lc.epg_channel_id
		LEFT JOIN epg_channels fec ON fec.id = lc.fallback_epg_channel_id
		LEFT JOIN aed_profiles ap ON ap.id = lc.aed_profile_id
		WHERE lc.layout_id = $1
		  AND ($2::uuid IS NULL OR lc.layout_group_id = $2)
		  AND ($3 = '' OR lc.custom_name ILIKE '%' || $3 || '%' OR pc.raw_name ILIKE '%' || $3 || '%')
		  AND ($4::bool IS NULL OR lc.is_hidden = $4)
		ORDER BY lg.sort_order ASC, lc.sort_order ASC, lc.xc_stream_id ASC
	`, layoutID, groupID, query, hiddenFilter)
	if err != nil {
		return nil, fmt.Errorf("listing layout channels: %w", err)
	}
	defer rows.Close()

	out := make([]Channel, 0)
	for rows.Next() {
		var c Channel
		if err := rows.Scan(
			&c.ID, &c.LayoutID, &c.LayoutGroupID, &c.GroupName,
			&c.ProviderChannelID, &c.SourceID, &c.SourceName,
			&c.XCStreamID, &c.CustomName, &c.ProviderRawName, &c.ProviderActive,
			&c.ChannelNumber, &c.SortOrder, &c.IsHidden,
			&c.CustomLogoURL, &c.ProviderLogoURL,
			&c.EPGChannelID, &c.EPGXMLTVID, &c.EPGDisplayName,
			&c.FallbackEPGChannelID, &c.FallbackEPGXMLTVID,
			&c.AEDProfileID, &c.AEDProfileName,
			&c.EPGMappingLocked, &c.EPGTimeOffsetMin, &c.BackupChannelIDs,
			&c.HealthStatus, &c.HealthLatencyMs, &c.HealthResolution,
		); err != nil {
			return nil, err
		}
		if c.BackupChannelIDs == nil {
			c.BackupChannelIDs = []uuid.UUID{}
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// BulkAddChannels adds provider_channels into a layout_group without mutating provider data.
// Also removes any previous tombstone exclusion if the user explicitly re-adds a channel.
func (s *Service) BulkAddChannels(ctx context.Context, layoutID, groupID uuid.UUID, providerChannelIDs []uuid.UUID) (int, error) {
	if len(providerChannelIDs) == 0 {
		return 0, nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var nextOrder int
	_ = tx.QueryRow(ctx, `SELECT COALESCE(MAX(sort_order) + 1, 0) FROM layout_channels WHERE layout_group_id = $1`, groupID).Scan(&nextOrder)

	added := 0
	for _, pcID := range providerChannelIDs {
		var rawName string
		var tvgID *string
		if err := tx.QueryRow(ctx, `SELECT raw_name, tvg_id FROM provider_channels WHERE id = $1`, pcID).Scan(&rawName, &tvgID); err != nil {
			continue
		}

		// Clear tombstone if the user is explicitly re-adding this channel to this group.
		_, _ = tx.Exec(ctx, `DELETE FROM layout_exclusions WHERE layout_group_id = $1 AND provider_channel_id = $2`, groupID, pcID)

		var epgChannelID *uuid.UUID
		if tvgID != nil && *tvgID != "" {
			var matchedID uuid.UUID
			err := tx.QueryRow(ctx, `
				SELECT ec.id
				FROM epg_channels ec
				JOIN epg_sources es ON es.id = ec.epg_source_id
				WHERE es.is_enabled = TRUE AND LOWER(ec.xmltv_id) = LOWER($1)
				ORDER BY es.priority ASC
				LIMIT 1
			`, *tvgID).Scan(&matchedID)
			if err == nil {
				epgChannelID = &matchedID
			}
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO layout_channels (
				layout_id, layout_group_id, provider_channel_id, custom_name, sort_order, epg_channel_id
			)
			VALUES ($1, $2, $3, $4, $5, $6)
		`, layoutID, groupID, pcID, rawName, nextOrder, epgChannelID); err != nil {
			return added, fmt.Errorf("inserting layout channel: %w", err)
		}
		nextOrder++
		added++
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return added, nil
}

func (s *Service) UpdateChannel(ctx context.Context, layoutID, channelID uuid.UUID, u ChannelUpdate) error {
	if u.ClearEPG {
		_, err := s.pool.Exec(ctx, `
			UPDATE layout_channels
			SET epg_channel_id = NULL, epg_mapping_locked = TRUE
			WHERE id = $2 AND layout_id = $1
		`, layoutID, channelID)
		if err != nil {
			return err
		}
	}

	if u.ClearFallbackEPG {
		_, err := s.pool.Exec(ctx, `
			UPDATE layout_channels
			SET fallback_epg_channel_id = NULL
			WHERE id = $2 AND layout_id = $1
		`, layoutID, channelID)
		if err != nil {
			return err
		}
	}

	if u.ClearAED {
		_, err := s.pool.Exec(ctx, `
			UPDATE layout_channels
			SET aed_profile_id = NULL
			WHERE id = $2 AND layout_id = $1
		`, layoutID, channelID)
		if err != nil {
			return err
		}
	}

	var backups []uuid.UUID
	updateBackups := false
	if u.BackupChannelIDs != nil {
		backups = *u.BackupChannelIDs
		updateBackups = true
	}

	epgLocked := u.EPGChannelID != nil || u.ClearEPG
	_, err := s.pool.Exec(ctx, `
		UPDATE layout_channels
		SET
			custom_name             = COALESCE($3, custom_name),
			layout_group_id         = COALESCE($4, layout_group_id),
			channel_number          = COALESCE($5, channel_number),
			sort_order              = COALESCE($6, sort_order),
			is_hidden               = COALESCE($7, is_hidden),
			custom_logo_url         = COALESCE($8, custom_logo_url),
			epg_channel_id          = CASE WHEN $9::uuid IS NOT NULL THEN $9 ELSE epg_channel_id END,
			epg_mapping_locked      = CASE WHEN $10 THEN TRUE ELSE epg_mapping_locked END,
			epg_time_offset_min     = COALESCE($11, epg_time_offset_min),
			aed_profile_id          = COALESCE($12, aed_profile_id),
			backup_channel_ids      = CASE WHEN $13 THEN $14::uuid[] ELSE backup_channel_ids END,
			fallback_epg_channel_id = CASE WHEN $15::uuid IS NOT NULL THEN $15 ELSE fallback_epg_channel_id END
		WHERE id = $2 AND layout_id = $1
	`, layoutID, channelID, u.CustomName, u.LayoutGroupID, u.ChannelNumber, u.SortOrder,
		u.IsHidden, u.CustomLogoURL, u.EPGChannelID, epgLocked, u.EPGTimeOffsetMin,
		u.AEDProfileID, updateBackups, backups, u.FallbackEPGChannelID)
	return err
}

func (s *Service) ReorderChannels(ctx context.Context, layoutID, groupID uuid.UUID, channelIDs []uuid.UUID) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	for idx, cid := range channelIDs {
		if _, err := tx.Exec(ctx, `
			UPDATE layout_channels
			SET sort_order = $1, layout_group_id = $2
			WHERE id = $3 AND layout_id = $4
		`, idx, groupID, cid, layoutID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// DeleteChannel deletes a channel from a layout group and inserts a tombstone in layout_exclusions
// so auto-sync will not resurrect explicitly removed channels.
func (s *Service) DeleteChannel(ctx context.Context, layoutID, channelID uuid.UUID) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var groupID, provChanID uuid.UUID
	err = tx.QueryRow(ctx, `
		DELETE FROM layout_channels
		WHERE id = $2 AND layout_id = $1
		RETURNING layout_group_id, provider_channel_id
	`, layoutID, channelID).Scan(&groupID, &provChanID)
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO layout_exclusions (layout_group_id, provider_channel_id)
		VALUES ($1, $2)
		ON CONFLICT DO NOTHING
	`, groupID, provChanID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func nullableJSON(b []byte) *string {
	if len(b) == 0 {
		return nil
	}
	s := string(b)
	return &s
}
