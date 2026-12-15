package layout

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/google/uuid"
)

// FormatRule represents a single composable text transformation for channel names.
type FormatRule struct {
	Type        string `json:"type"` // replace | regex_replace | strip_prefix | strip_suffix | strip_tags | trim | case
	Find        string `json:"find,omitempty"`
	Replacement string `json:"replacement,omitempty"`
	CaseMode    string `json:"case_mode,omitempty"` // title | upper | lower
}

// BulkEditRequest configures a batch transformation over selected channels, a group, or a whole layout.
type BulkEditRequest struct {
	DryRun           bool         `json:"dry_run"`
	ChannelIDs       []uuid.UUID  `json:"channel_ids,omitempty"`
	GroupID          *uuid.UUID   `json:"group_id,omitempty"`
	FormatRules      []FormatRule `json:"format_rules,omitempty"`
	SetHidden        *bool        `json:"set_hidden,omitempty"`
	AutoRenumber     bool         `json:"auto_renumber,omitempty"`
	StartNumber      int          `json:"start_number,omitempty"`
	NumberStep       int          `json:"number_step,omitempty"`
	SetEPGChannelID  *uuid.UUID   `json:"set_epg_channel_id,omitempty"`
	SetEPGOffsetMin  *int         `json:"set_epg_offset_min,omitempty"`
}

// BulkEditDiffItem shows the before/after preview for a single channel.
type BulkEditDiffItem struct {
	ChannelID    uuid.UUID `json:"channel_id"`
	OldName      string    `json:"old_name"`
	NewName      string    `json:"new_name"`
	OldNumber    *int      `json:"old_number"`
	NewNumber    *int      `json:"new_number"`
	OldHidden    bool      `json:"old_hidden"`
	NewHidden    bool      `json:"new_hidden"`
	Changed      bool      `json:"changed"`
}

// BulkEditResult summarizes a dry-run or committed bulk edit.
type BulkEditResult struct {
	DryRun       bool               `json:"dry_run"`
	TotalScanned int                `json:"total_scanned"`
	TotalChanged int                `json:"total_changed"`
	Preview      []BulkEditDiffItem `json:"preview"`
}

var (
	commonTagStripRegex = regexp.MustCompile(`(?i)(?:^\s*[A-Z]{2,3}\s*[\|:\-]\s*|\b(?:UHD|FHD|HD|SD|4K|8K|HEVC|H\.?265|H\.?264|RAW|60FPS|50FPS|VIP|BACKUP|LOW)\b)`)
	collapseSpaceRegex  = regexp.MustCompile(`\s{2,}`)
)

// ApplyFormatRules runs a pipeline of FormatRules sequentially on a channel name.
func ApplyFormatRules(input string, rules []FormatRule) (string, error) {
	out := input
	for _, rule := range rules {
		switch strings.ToLower(strings.TrimSpace(rule.Type)) {
		case "replace":
			if rule.Find != "" {
				out = strings.ReplaceAll(out, rule.Find, rule.Replacement)
			}
		case "regex_replace":
			if rule.Find != "" {
				re, err := regexp.Compile(rule.Find)
				if err != nil {
					return "", fmt.Errorf("invalid regex %q: %w", rule.Find, err)
				}
				out = re.ReplaceAllString(out, rule.Replacement)
			}
		case "strip_prefix":
			if rule.Find != "" {
				out = strings.TrimPrefix(out, rule.Find)
			}
		case "strip_suffix":
			if rule.Find != "" {
				out = strings.TrimSuffix(out, rule.Find)
			}
		case "strip_tags":
			out = commonTagStripRegex.ReplaceAllString(out, " ")
			out = strings.TrimSpace(collapseSpaceRegex.ReplaceAllString(out, " "))
		case "trim":
			out = strings.TrimSpace(collapseSpaceRegex.ReplaceAllString(out, " "))
		case "case":
			switch strings.ToLower(rule.CaseMode) {
			case "upper":
				out = strings.ToUpper(out)
			case "lower":
				out = strings.ToLower(out)
			case "title":
				out = toTitleCase(out)
			}
		default:
			return "", fmt.Errorf("unsupported format rule type: %q", rule.Type)
		}
	}
	return out, nil
}

func toTitleCase(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		runes := []rune(strings.ToLower(w))
		if len(runes) > 0 {
			runes[0] = unicode.ToUpper(runes[0])
		}
		words[i] = string(runes)
	}
	return strings.Join(words, " ")
}

// BulkEditChannels previews (dry_run=true) or transactionally applies bulk edits across channels.
func (s *Service) BulkEditChannels(ctx context.Context, layoutID uuid.UUID, req BulkEditRequest) (*BulkEditResult, error) {
	// Validate regexes upfront.
	if _, err := ApplyFormatRules("sample", req.FormatRules); err != nil {
		return nil, err
	}

	var rowsQuery string
	var args []any
	if len(req.ChannelIDs) > 0 {
		rowsQuery = `
			SELECT lc.id, lc.custom_name, lc.channel_number, lc.is_hidden
			FROM layout_channels lc
			JOIN layout_groups lg ON lg.id = lc.layout_group_id
			WHERE lc.layout_id = $1 AND lc.id = ANY($2)
			ORDER BY lg.sort_order ASC, lc.sort_order ASC, lc.xc_stream_id ASC
		`
		args = []any{layoutID, req.ChannelIDs}
	} else {
		rowsQuery = `
			SELECT lc.id, lc.custom_name, lc.channel_number, lc.is_hidden
			FROM layout_channels lc
			JOIN layout_groups lg ON lg.id = lc.layout_group_id
			WHERE lc.layout_id = $1 AND ($2::uuid IS NULL OR lc.layout_group_id = $2)
			ORDER BY lg.sort_order ASC, lc.sort_order ASC, lc.xc_stream_id ASC
		`
		args = []any{layoutID, req.GroupID}
	}

	rows, err := s.pool.Query(ctx, rowsQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("loading channels for bulk edit: %w", err)
	}
	defer rows.Close()

	type targetRow struct {
		id     uuid.UUID
		name   string
		number *int
		hidden bool
	}
	targets := make([]targetRow, 0)
	for rows.Next() {
		var r targetRow
		if err := rows.Scan(&r.id, &r.name, &r.number, &r.hidden); err != nil {
			return nil, err
		}
		targets = append(targets, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	step := req.NumberStep
	if step <= 0 {
		step = 1
	}
	nextNum := req.StartNumber
	if nextNum <= 0 {
		nextNum = 1
	}

	diffs := make([]BulkEditDiffItem, 0, len(targets))
	changedCount := 0

	for _, t := range targets {
		newName := t.name
		if len(req.FormatRules) > 0 {
			formatted, err := ApplyFormatRules(t.name, req.FormatRules)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(formatted) != "" {
				newName = formatted
			}
		}

		newNum := t.number
		if req.AutoRenumber {
			n := nextNum
			newNum = &n
			nextNum += step
		}

		newHidden := t.hidden
		if req.SetHidden != nil {
			newHidden = *req.SetHidden
		}

		numChanged := (t.number == nil && newNum != nil) ||
			(t.number != nil && newNum == nil) ||
			(t.number != nil && newNum != nil && *t.number != *newNum)

		changed := newName != t.name ||
			numChanged ||
			newHidden != t.hidden ||
			req.SetEPGChannelID != nil ||
			req.SetEPGOffsetMin != nil

		if changed {
			changedCount++
		}
		diffs = append(diffs, BulkEditDiffItem{
			ChannelID: t.id,
			OldName:   t.name,
			NewName:   newName,
			OldNumber: t.number,
			NewNumber: newNum,
			OldHidden: t.hidden,
			NewHidden: newHidden,
			Changed:   changed,
		})
	}

	if !req.DryRun && changedCount > 0 {
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return nil, err
		}
		defer func() { _ = tx.Rollback(ctx) }()

		for _, d := range diffs {
			if !d.Changed {
				continue
			}
			_, err := tx.Exec(ctx, `
				UPDATE layout_channels
				SET
					custom_name         = $3,
					channel_number      = $4,
					is_hidden           = $5,
					epg_channel_id      = COALESCE($6, epg_channel_id),
					epg_mapping_locked  = CASE WHEN $6::uuid IS NOT NULL THEN TRUE ELSE epg_mapping_locked END,
					epg_time_offset_min = COALESCE($7, epg_time_offset_min)
				WHERE id = $2 AND layout_id = $1
			`, layoutID, d.ChannelID, d.NewName, d.NewNumber, d.NewHidden, req.SetEPGChannelID, req.SetEPGOffsetMin)
			if err != nil {
				return nil, fmt.Errorf("applying bulk edit to channel %s: %w", d.ChannelID, err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}
	}

	previewLimit := len(diffs)
	if previewLimit > 200 {
		previewLimit = 200
	}

	return &BulkEditResult{
		DryRun:       req.DryRun,
		TotalScanned: len(targets),
		TotalChanged: changedCount,
		Preview:      diffs[:previewLimit],
	}, nil
}

// MergeGroups moves all channels from sourceGroupIDs into targetGroupID and removes the merged source groups.
func (s *Service) MergeGroups(ctx context.Context, layoutID uuid.UUID, sourceGroupIDs []uuid.UUID, targetGroupID uuid.UUID) (int, error) {
	if len(sourceGroupIDs) == 0 || targetGroupID == uuid.Nil {
		return 0, fmt.Errorf("source_group_ids and target_group_id are required")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var nextOrder int
	_ = tx.QueryRow(ctx, `SELECT COALESCE(MAX(sort_order) + 1, 0) FROM layout_channels WHERE layout_group_id = $1`, targetGroupID).Scan(&nextOrder)

	moved := 0
	for _, srcID := range sourceGroupIDs {
		if srcID == targetGroupID {
			continue
		}
		rows, err := tx.Query(ctx, `
			SELECT id FROM layout_channels
			WHERE layout_id = $1 AND layout_group_id = $2
			ORDER BY sort_order ASC, xc_stream_id ASC
		`, layoutID, srcID)
		if err != nil {
			return 0, err
		}
		var chanIDs []uuid.UUID
		for rows.Next() {
			var cid uuid.UUID
			if err := rows.Scan(&cid); err != nil {
				rows.Close()
				return 0, err
			}
			chanIDs = append(chanIDs, cid)
		}
		rows.Close()

		for _, cid := range chanIDs {
			if _, err := tx.Exec(ctx, `
				UPDATE layout_channels
				SET layout_group_id = $1, sort_order = $2
				WHERE id = $3 AND layout_id = $4
			`, targetGroupID, nextOrder, cid, layoutID); err != nil {
				return 0, err
			}
			nextOrder++
			moved++
		}

		// Carry over linked_category_ids if any, then remove the merged source group.
		_, _ = tx.Exec(ctx, `
			UPDATE layout_groups dst
			SET linked_category_ids = (
				SELECT ARRAY(SELECT DISTINCT unnest(dst.linked_category_ids || src.linked_category_ids))
				FROM layout_groups src WHERE src.id = $2
			)
			WHERE dst.id = $1
		`, targetGroupID, srcID)

		if _, err := tx.Exec(ctx, `DELETE FROM layout_groups WHERE id = $1 AND layout_id = $2`, srcID, layoutID); err != nil {
			return 0, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return moved, nil
}

// DuplicateChannels copies selected layout_channels into a target group (enabling multi-group presence).
func (s *Service) DuplicateChannels(ctx context.Context, layoutID uuid.UUID, channelIDs []uuid.UUID, targetGroupID uuid.UUID) (int, error) {
	if len(channelIDs) == 0 || targetGroupID == uuid.Nil {
		return 0, fmt.Errorf("channel_ids and target_group_id are required")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var nextOrder int
	_ = tx.QueryRow(ctx, `SELECT COALESCE(MAX(sort_order) + 1, 0) FROM layout_channels WHERE layout_group_id = $1`, targetGroupID).Scan(&nextOrder)

	duplicated := 0
	for _, cid := range channelIDs {
		tag, err := tx.Exec(ctx, `
			INSERT INTO layout_channels (
				layout_id, layout_group_id, provider_channel_id, custom_name,
				channel_number, sort_order, is_hidden, custom_logo_url,
				epg_channel_id, aed_profile_id, epg_mapping_locked,
				epg_time_offset_min, epg_format_override, backup_channel_ids
			)
			SELECT
				layout_id, $2, provider_channel_id, custom_name,
				channel_number, $3, is_hidden, custom_logo_url,
				epg_channel_id, aed_profile_id, epg_mapping_locked,
				epg_time_offset_min, epg_format_override, backup_channel_ids
			FROM layout_channels
			WHERE id = $1 AND layout_id = $4
		`, cid, targetGroupID, nextOrder, layoutID)
		if err != nil {
			return duplicated, fmt.Errorf("duplicating channel %s: %w", cid, err)
		}
		if tag.RowsAffected() > 0 {
			nextOrder++
			duplicated++
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return duplicated, nil
}
