package epg

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/streamforge/backend/internal/ingest"
)

// AutoMapStats summarizes a tiered waterfall EPG auto-mapping run.
type AutoMapStats struct {
	MatchedExactID    int `json:"matched_exact_id"`
	MatchedNormalized int `json:"matched_normalized"`
	MatchedFuzzy      int `json:"matched_fuzzy"`
	SkippedLocked     int `json:"skipped_locked"`
	Unmatched         int `json:"unmatched"`
}

// Service handles EPG auto-mapping and Curated EPG synchronization.
type Service struct {
	pool              *pgxpool.Pool
	ingestSvc         *ingest.Service
	curatedHTTPClient *http.Client
}

// NewService constructs an EPG service.
func NewService(pool *pgxpool.Pool, ingestSvc *ingest.Service) *Service {
	return &Service{pool: pool, ingestSvc: ingestSvc}
}

// SetCuratedHTTPClientForTests injects a local mock client for deterministic
// curated EPG integration tests. Production code should use NewService's guarded client.
func (s *Service) SetCuratedHTTPClientForTests(client *http.Client) {
	if client != nil {
		s.curatedHTTPClient = client
	}
}

// AutoMapLayout runs the 3-tier waterfall auto-mapper on a layout:
// Tier 1: exact tvg-id == epg_channels.xmltv_id
// Tier 2: exact normalized name match
// Tier 3: PostgreSQL pg_trgm similarity >= 0.55
// Channels with epg_mapping_locked = true are never overwritten.
func (s *Service) AutoMapLayout(ctx context.Context, layoutID uuid.UUID, overwriteUnlocked bool) (*AutoMapStats, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT
			lc.id, lc.custom_name, lc.epg_channel_id, lc.epg_mapping_locked,
			pc.tvg_id, pc.normalized_name
		FROM layout_channels lc
		JOIN provider_channels pc ON pc.id = lc.provider_channel_id
		WHERE lc.layout_id = $1
	`, layoutID)
	if err != nil {
		return nil, fmt.Errorf("loading layout channels for auto-map: %w", err)
	}

	type chanRow struct {
		id             uuid.UUID
		customName     string
		epgChannelID   *uuid.UUID
		locked         bool
		tvgID          *string
		normalizedName string
	}
	items := make([]chanRow, 0)
	for rows.Next() {
		var r chanRow
		if err := rows.Scan(&r.id, &r.customName, &r.epgChannelID, &r.locked, &r.tvgID, &r.normalizedName); err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, r)
	}
	rows.Close()

	stats := &AutoMapStats{}
	for _, ch := range items {
		if ch.locked {
			stats.SkippedLocked++
			continue
		}
		if ch.epgChannelID != nil && !overwriteUnlocked {
			continue
		}

		var matchedID *uuid.UUID
		tier := ""

		// Tier 1: Exact tvg-id match
		if ch.tvgID != nil && *ch.tvgID != "" {
			var id uuid.UUID
			err := s.pool.QueryRow(ctx, `
				SELECT ec.id
				FROM epg_channels ec
				JOIN epg_sources es ON es.id = ec.epg_source_id
				WHERE es.is_enabled = TRUE AND LOWER(ec.xmltv_id) = LOWER($1)
				ORDER BY es.priority ASC
				LIMIT 1
			`, *ch.tvgID).Scan(&id)
			if err == nil {
				matchedID = &id
				tier = "exact_id"
			}
		}

		// Tier 2: Exact normalized name match (checking both provider normalized_name and custom_name)
		customNorm := ingest.NormalizeName(ch.customName)
		if matchedID == nil {
			var id uuid.UUID
			err := s.pool.QueryRow(ctx, `
				SELECT ec.id
				FROM epg_channels ec
				JOIN epg_sources es ON es.id = ec.epg_source_id
				WHERE es.is_enabled = TRUE
				  AND (ec.normalized_name = $1 OR ec.normalized_name = $2)
				ORDER BY es.priority ASC
				LIMIT 1
			`, ch.normalizedName, customNorm).Scan(&id)
			if err == nil {
				matchedID = &id
				tier = "normalized"
			}
		}

		// Tier 3: PostgreSQL pg_trgm fuzzy match (similarity >= 0.55)
		if matchedID == nil && customNorm != "" {
			var id uuid.UUID
			err := s.pool.QueryRow(ctx, `
				SELECT ec.id
				FROM epg_channels ec
				JOIN epg_sources es ON es.id = ec.epg_source_id
				WHERE es.is_enabled = TRUE
				  AND similarity(ec.normalized_name, $1) >= 0.55
				ORDER BY similarity(ec.normalized_name, $1) DESC, es.priority ASC
				LIMIT 1
			`, customNorm).Scan(&id)
			if err == nil {
				matchedID = &id
				tier = "fuzzy"
			}
		}

		if matchedID == nil {
			stats.Unmatched++
			continue
		}

		if _, err := s.pool.Exec(ctx, `
			UPDATE layout_channels
			SET epg_channel_id = $2
			WHERE id = $1 AND epg_mapping_locked = FALSE
		`, ch.id, *matchedID); err != nil {
			return stats, fmt.Errorf("saving auto-mapped epg channel: %w", err)
		}

		switch tier {
		case "exact_id":
			stats.MatchedExactID++
		case "normalized":
			stats.MatchedNormalized++
		case "fuzzy":
			stats.MatchedFuzzy++
		}
	}

	return stats, nil
}
