package api

import (
	"net/http"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type failoverBackupCandidateDTO struct {
	ProviderChannelID uuid.UUID `json:"provider_channel_id"`
	RawName           string    `json:"raw_name"`
	SourceName        string    `json:"source_name"`
	HealthStatus      string    `json:"health_status"`
	LatencyMs         *int      `json:"latency_ms,omitempty"`
	MatchReason       string    `json:"match_reason"` // exact_tvg_id | normalized_name
}

type failoverMatchDTO struct {
	LayoutChannelID uuid.UUID                    `json:"layout_channel_id"`
	ChannelName     string                       `json:"channel_name"`
	PrimarySource   string                       `json:"primary_source"`
	ExistingCount   int                          `json:"existing_count"`
	Backups         []failoverBackupCandidateDTO `json:"backups"`
	Applied         bool                         `json:"applied"`
}

// handleAutoLinkFailover scans layout channels and automatically pairs each channel with matching
// backup streams from OTHER connected IPTV providers (matching by exact tvg_id or normalized name,
// preferring online & lowest-latency streams). Supports dry_run preview before writing to DB.
func (s *Server) handleAutoLinkFailover(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}

	var req struct {
		DryRun               bool `json:"dry_run"`
		MaxBackupsPerChannel int  `json:"max_backups_per_channel"`
		PreferOnline         bool `json:"prefer_online"`
		OverwriteExisting    bool `json:"overwrite_existing"`
	}
	if err := decodeJSON(r, &req); err != nil {
		req.DryRun = true
	}
	if req.MaxBackupsPerChannel <= 0 {
		req.MaxBackupsPerChannel = 2
	}
	if req.MaxBackupsPerChannel > 5 {
		req.MaxBackupsPerChannel = 5
	}

	ctx := r.Context()

	type lcItem struct {
		id         uuid.UUID
		customName string
		provChanID uuid.UUID
		sourceID   uuid.UUID
		sourceName string
		tvgID      string
		existing   []uuid.UUID
	}
	lcRows, err := s.pool.Query(ctx, `
		SELECT
			lc.id, lc.custom_name, pc.id, pc.source_id, src.name,
			COALESCE(ec.xmltv_id, pc.tvg_id, ''),
			COALESCE(lc.backup_channel_ids, '{}')
		FROM layout_channels lc
		JOIN provider_channels pc ON pc.id = lc.provider_channel_id
		JOIN sources src ON src.id = pc.source_id
		LEFT JOIN epg_channels ec ON ec.id = lc.epg_channel_id
		WHERE lc.layout_id = $1 AND lc.is_hidden = FALSE
		ORDER BY lc.sort_order ASC
	`, layoutID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to load layout channels")
		return
	}
	var layoutChannels []lcItem
	for lcRows.Next() {
		var c lcItem
		if lcRows.Scan(&c.id, &c.customName, &c.provChanID, &c.sourceID, &c.sourceName, &c.tvgID, &c.existing) == nil {
			layoutChannels = append(layoutChannels, c)
		}
	}
	lcRows.Close()

	// Load all active provider channels across all sources to index by tvg_id and normalized name
	type pcCand struct {
		id         uuid.UUID
		sourceID   uuid.UUID
		sourceName string
		rawName    string
		tvgID      string
		normName   string
		health     string
		latencyMs  *int
	}
	pcRows, err := s.pool.Query(ctx, `
		SELECT pc.id, pc.source_id, src.name, pc.raw_name, COALESCE(pc.tvg_id, ''), COALESCE(pc.health_status, 'unknown'), pc.health_latency_ms
		FROM provider_channels pc
		JOIN sources src ON src.id = pc.source_id
		WHERE pc.is_active = TRUE
	`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to load provider channels")
		return
	}

	byTvgID := make(map[string][]pcCand)
	byNormName := make(map[string][]pcCand)
	for pcRows.Next() {
		var c pcCand
		if pcRows.Scan(&c.id, &c.sourceID, &c.sourceName, &c.rawName, &c.tvgID, &c.health, &c.latencyMs) == nil {
			c.normName = normalizeForLogoMatch(c.rawName)
			if tid := strings.ToLower(strings.TrimSpace(c.tvgID)); tid != "" {
				byTvgID[tid] = append(byTvgID[tid], c)
			}
			if c.normName != "" {
				byNormName[c.normName] = append(byNormName[c.normName], c)
			}
		}
	}
	pcRows.Close()

	healthScore := func(status string) int {
		switch status {
		case "online":
			return 3
		case "unknown":
			return 2
		case "degraded":
			return 1
		default: // offline
			return 0
		}
	}

	matches := make([]failoverMatchDTO, 0)
	linked := 0
	totalAttached := 0

	for _, ch := range layoutChannels {
		if !req.OverwriteExisting && len(ch.existing) >= req.MaxBackupsPerChannel {
			continue
		}

		type scoredCand struct {
			pcCand
			reason string
			score  int
		}
		seenPC := make(map[uuid.UUID]bool)
		seenPC[ch.provChanID] = true
		for _, ex := range ch.existing {
			if !req.OverwriteExisting {
				seenPC[ex] = true
			}
		}

		var cands []scoredCand
		addCandidates := func(list []pcCand, reason string, baseScore int) {
			for _, c := range list {
				// Must come from a DIFFERENT provider source for genuine failover!
				if c.sourceID == ch.sourceID || seenPC[c.id] {
					continue
				}
				if req.PreferOnline && c.health == "offline" {
					continue
				}
				seenPC[c.id] = true
				sc := baseScore + healthScore(c.health)*10
				cands = append(cands, scoredCand{pcCand: c, reason: reason, score: sc})
			}
		}

		if tid := strings.ToLower(strings.TrimSpace(ch.tvgID)); tid != "" {
			addCandidates(byTvgID[tid], "exact_tvg_id", 100)
		}
		if norm := normalizeForLogoMatch(ch.customName); norm != "" {
			addCandidates(byNormName[norm], "normalized_name", 50)
		}

		if len(cands) == 0 {
			continue
		}

		sort.Slice(cands, func(i, j int) bool {
			if cands[i].score != cands[j].score {
				return cands[i].score > cands[j].score
			}
			li := 999999
			if cands[i].latencyMs != nil {
				li = *cands[i].latencyMs
			}
			lj := 999999
			if cands[j].latencyMs != nil {
				lj = *cands[j].latencyMs
			}
			return li < lj
		})

		slots := req.MaxBackupsPerChannel
		if !req.OverwriteExisting {
			slots = req.MaxBackupsPerChannel - len(ch.existing)
		}
		if slots <= 0 {
			continue
		}
		if len(cands) > slots {
			cands = cands[:slots]
		}

		chosenDTOs := make([]failoverBackupCandidateDTO, 0, len(cands))
		var finalIDs []uuid.UUID
		if !req.OverwriteExisting {
			finalIDs = append(finalIDs, ch.existing...)
		}
		for _, c := range cands {
			chosenDTOs = append(chosenDTOs, failoverBackupCandidateDTO{
				ProviderChannelID: c.id,
				RawName:           c.rawName,
				SourceName:        c.sourceName,
				HealthStatus:      c.health,
				LatencyMs:         c.latencyMs,
				MatchReason:       c.reason,
			})
			finalIDs = append(finalIDs, c.id)
		}

		applied := false
		if !req.DryRun {
			if _, err := s.pool.Exec(ctx, `
				UPDATE layout_channels
				SET backup_channel_ids = $2
				WHERE id = $1 AND layout_id = $3
			`, ch.id, finalIDs, layoutID); err == nil {
				applied = true
			}
		}

		linked++
		totalAttached += len(chosenDTOs)
		matches = append(matches, failoverMatchDTO{
			LayoutChannelID: ch.id,
			ChannelName:     ch.customName,
			PrimarySource:   ch.sourceName,
			ExistingCount:   len(ch.existing),
			Backups:         chosenDTOs,
			Applied:         applied,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"dry_run":                req.DryRun,
		"scanned":                len(layoutChannels),
		"linked":                 linked,
		"total_backups_attached": totalAttached,
		"matches":                matches,
	})
}
