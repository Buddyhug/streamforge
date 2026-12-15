package api

import (
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type qualityCandidateDTO struct {
	LayoutChannelID   uuid.UUID `json:"layout_channel_id"`
	ProviderChannelID uuid.UUID `json:"provider_channel_id"`
	CustomName        string    `json:"custom_name"`
	SourceName        string    `json:"source_name"`
	GroupName         string    `json:"group_name"`
	Status            string    `json:"status"` // online | degraded | unknown | offline
	Resolution        string    `json:"resolution"`
	HeightPx          int       `json:"height_px"`
	BitrateKbps       int       `json:"bitrate_kbps"`
	FPS               float64   `json:"fps"`
	LatencyMs         int       `json:"latency_ms"`
	QualityScore      int       `json:"quality_score"`
	Outcome           string    `json:"outcome"` // keep | backup_and_hide | backup_and_delete | hide | delete
}

type qualityClusterDTO struct {
	ClusterKey string                `json:"cluster_key"`
	Winner     qualityCandidateDTO   `json:"winner"`
	Demoted    []qualityCandidateDTO `json:"demoted"`
}

var (
	name4KRegex    = regexp.MustCompile(`(?i)\b(4k|uhd|2160p?)\b`)
	name1080Regex  = regexp.MustCompile(`(?i)\b(fhd|1080p?|full\s*hd)\b`)
	name720Regex   = regexp.MustCompile(`(?i)\b(hd|720p?)\b`)
	nameSDRegex    = regexp.MustCompile(`(?i)\b(sd|480p?|576p?)\b`)
	name60FPSRegex = regexp.MustCompile(`(?i)\b(60\s*fps|60hz)\b`)
	name50FPSRegex = regexp.MustCompile(`(?i)\b(50\s*fps|50hz)\b`)
)

func inferQualityFromNameAndStored(name, storedRes string, storedBitrate int, storedFPS float64) (resLabel string, height int, bitrate int, fps float64) {
	resLabel = storedRes
	bitrate = storedBitrate
	fps = storedFPS

	lowerRes := strings.ToLower(storedRes)
	switch {
	case strings.Contains(lowerRes, "4k") || strings.Contains(lowerRes, "2160"):
		height = 2160
	case strings.Contains(lowerRes, "1080"):
		height = 1080
	case strings.Contains(lowerRes, "720"):
		height = 720
	case strings.Contains(lowerRes, "576"):
		height = 576
	case strings.Contains(lowerRes, "480"):
		height = 480
	}

	// If stream didn't expose HLS master resolution (e.g., raw MPEG-TS), infer from channel name quality tags
	if height == 0 {
		switch {
		case name4KRegex.MatchString(name):
			height = 2160
			resLabel = "4K (tag)"
		case name1080Regex.MatchString(name):
			height = 1080
			resLabel = "1080p (tag)"
		case name720Regex.MatchString(name):
			height = 720
			resLabel = "720p (tag)"
		case nameSDRegex.MatchString(name):
			height = 480
			resLabel = "480p (tag)"
		}
	}
	if fps == 0 {
		switch {
		case name60FPSRegex.MatchString(name):
			fps = 60
		case name50FPSRegex.MatchString(name):
			fps = 50
		}
	}
	return resLabel, height, bitrate, fps
}

func computeQualityScore(status string, heightPx, bitrateKbps int, fps float64, latencyMs int) int {
	score := 0
	switch status {
	case "online":
		score += 100000
	case "degraded":
		score += 50000
	case "unknown":
		score += 25000
	default: // offline
		score += 0
	}
	score += heightPx * 10
	score += int(fps * 10)
	brBonus := bitrateKbps / 10
	if brBonus > 2000 {
		brBonus = 2000
	}
	score += brBonus
	latPenalty := latencyMs / 10
	if latPenalty > 500 {
		latPenalty = 500
	}
	score -= latPenalty
	return score
}

// handleQualityDeduplicate probes duplicate streams in a layout, ranks them by live status,
// resolution (4K > 1080p > 720p > SD), FPS, bitrate, and latency, keeps only the #1 highest-quality
// stream per channel, and optionally demotes lower-quality working duplicates into failover backups.
func (s *Server) handleQualityDeduplicate(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}

	var req struct {
		DryRun             bool       `json:"dry_run"`
		ProbeStreams       *bool      `json:"probe_streams"`
		GroupID            *uuid.UUID `json:"group_id"`
		Action             string     `json:"action"` // hide (default) | delete
		DemoteToBackups    bool       `json:"demote_to_backups"`
		HideOfflineSingles bool       `json:"hide_offline_singles"`
		SDOnlyWhenHDExists bool       `json:"sd_only_when_hd_exists"`
		MaxProbes          int        `json:"max_probes"`
	}
	if err := decodeJSON(r, &req); err != nil {
		req.DryRun = true
	}
	probeStreams := true
	if req.ProbeStreams != nil {
		probeStreams = *req.ProbeStreams
	}
	if req.Action != "delete" {
		req.Action = "hide"
	}
	if req.MaxProbes <= 0 || req.MaxProbes > 200 {
		req.MaxProbes = 80
	}

	ctx := r.Context()
	rows, err := s.pool.Query(ctx, `
		SELECT
			lc.id, pc.id, lc.custom_name, src.name, lg.name,
			pc.stream_url_enc,
			lc.epg_channel_id,
			COALESCE(pc.health_status, 'unknown'),
			COALESCE(pc.health_resolution, ''),
			COALESCE(pc.health_bitrate_kbps, 0),
			COALESCE(pc.health_fps, 0),
			COALESCE(pc.health_latency_ms, 0),
			COALESCE(lc.backup_channel_ids, '{}')
		FROM layout_channels lc
		JOIN layout_groups lg ON lg.id = lc.layout_group_id
		JOIN provider_channels pc ON pc.id = lc.provider_channel_id
		JOIN sources src ON src.id = pc.source_id
		WHERE lc.layout_id = $1
		  AND lc.is_hidden = FALSE
		  AND lg.is_hidden = FALSE
		  AND ($2::uuid IS NULL OR lc.layout_group_id = $2)
		ORDER BY lg.sort_order ASC, lc.sort_order ASC
	`, layoutID, req.GroupID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to load layout channels")
		return
	}

	type rawCand struct {
		lcID       uuid.UUID
		pcID       uuid.UUID
		customName string
		sourceName string
		groupName  string
		streamURL  string
		epgChanID  *uuid.UUID
		status     string
		resolution string
		heightPx   int
		bitrate    int
		fps        float64
		latencyMs  int
		backups    []uuid.UUID
		clusterKey string
	}

	var all []*rawCand
	for rows.Next() {
		var c rawCand
		var urlEnc []byte
		if rows.Scan(
			&c.lcID, &c.pcID, &c.customName, &c.sourceName, &c.groupName,
			&urlEnc, &c.epgChanID, &c.status, &c.resolution,
			&c.bitrate, &c.fps, &c.latencyMs, &c.backups,
		) == nil {
			if plain, decErr := s.cipher.DecryptString(urlEnc); decErr == nil {
				c.streamURL = plain
			}
			// Cluster key: normalized channel name (strips 4K/FHD/HD/SD/60FPS/US|/UK:),
			// falling back to EPG channel ID if name reduces to empty.
			norm := normalizeForLogoMatch(c.customName)
			if norm != "" {
				c.clusterKey = norm
			} else if c.epgChanID != nil {
				c.clusterKey = "epg:" + c.epgChanID.String()
			} else {
				c.clusterKey = strings.ToLower(strings.TrimSpace(c.customName))
			}
			all = append(all, &c)
		}
	}
	rows.Close()

	// Group into clusters
	clusterMap := make(map[string][]*rawCand)
	clusterOrder := make([]string, 0)
	for _, c := range all {
		if _, exists := clusterMap[c.clusterKey]; !exists {
			clusterOrder = append(clusterOrder, c.clusterKey)
		}
		clusterMap[c.clusterKey] = append(clusterMap[c.clusterKey], c)
	}

	// Determine which channels to live-probe (all candidates inside duplicate clusters, plus singles if hide_offline_singles)
	var toProbe []*rawCand
	for _, key := range clusterOrder {
		members := clusterMap[key]
		if len(members) > 1 || req.HideOfflineSingles {
			for _, m := range members {
				if len(toProbe) < req.MaxProbes && m.streamURL != "" {
					toProbe = append(toProbe, m)
				}
			}
		}
	}

	probedCount := 0
	if probeStreams && len(toProbe) > 0 {
		const workers = 8
		jobs := make(chan *rawCand, len(toProbe))
		probeClient := &http.Client{Timeout: 6 * time.Second}
		var wg sync.WaitGroup
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for c := range jobs {
					res := probeStream(ctx, probeClient, c.lcID, c.pcID, c.customName, c.streamURL)
					c.status = res.Status
					c.latencyMs = res.LatencyMs
					if res.Resolution != "" {
						c.resolution = res.Resolution
					}
					if res.HeightPx > 0 {
						c.heightPx = res.HeightPx
					}
					if res.BitrateKbps > 0 {
						c.bitrate = res.BitrateKbps
					}
					if res.FPS > 0 {
						c.fps = res.FPS
					}

					var resPtr *string
					if c.resolution != "" {
						rv := c.resolution
						resPtr = &rv
					}
					var brPtr *int
					if c.bitrate > 0 {
						bv := c.bitrate
						brPtr = &bv
					}
					var fpsPtr *float64
					if c.fps > 0 {
						fv := c.fps
						fpsPtr = &fv
					}
					_, _ = s.pool.Exec(ctx, `
						UPDATE provider_channels
						SET health_status = $2, health_http_code = $3, health_latency_ms = $4,
						    health_resolution = COALESCE($5, health_resolution),
						    health_bitrate_kbps = COALESCE($6, health_bitrate_kbps),
						    health_fps = COALESCE($7, health_fps),
						    health_checked_at = NOW()
						WHERE id = $1
					`, c.pcID, res.Status, res.HTTPCode, res.LatencyMs, resPtr, brPtr, fpsPtr)
				}
			}()
		}
		for _, c := range toProbe {
			jobs <- c
		}
		close(jobs)
		wg.Wait()
		probedCount = len(toProbe)
	}

	clusters := make([]qualityClusterDTO, 0)
	duplicatesAffected := 0
	backupsDemoted := 0
	offlineSinglesHidden := 0

	for _, key := range clusterOrder {
		members := clusterMap[key]

		if len(members) == 1 {
			m := members[0]
			if req.HideOfflineSingles && m.status == "offline" {
				if !req.DryRun {
					_, _ = s.pool.Exec(ctx, `UPDATE layout_channels SET is_hidden = TRUE WHERE id = $1 AND layout_id = $2`, m.lcID, layoutID)
				}
				offlineSinglesHidden++
			}
			continue
		}

		// Score and rank all duplicates in this cluster
		dtos := make([]qualityCandidateDTO, len(members))
		for i, m := range members {
			resLabel, hPx, br, fps := inferQualityFromNameAndStored(m.customName, m.resolution, m.bitrate, m.fps)
			if m.heightPx > hPx {
				hPx = m.heightPx
			}
			score := computeQualityScore(m.status, hPx, br, fps, m.latencyMs)
			dtos[i] = qualityCandidateDTO{
				LayoutChannelID:   m.lcID,
				ProviderChannelID: m.pcID,
				CustomName:        m.customName,
				SourceName:        m.sourceName,
				GroupName:         m.groupName,
				Status:            m.status,
				Resolution:        resLabel,
				HeightPx:          hPx,
				BitrateKbps:       br,
				FPS:               fps,
				LatencyMs:         m.latencyMs,
				QualityScore:      score,
			}
		}

		sort.SliceStable(dtos, func(i, j int) bool {
			return dtos[i].QualityScore > dtos[j].QualityScore
		})

		winner := dtos[0]
		winner.Outcome = "keep"

		// In "Hide/Remove SD only when HD/FHD/4K exists" mode:
		// Skip the entire cluster if the best working stream isn't at least HD (>= 720p).
		if req.SDOnlyWhenHDExists && (winner.Status == "offline" || winner.HeightPx < 720) {
			continue
		}

		// Find winner's existing backups
		var winnerBackups []uuid.UUID
		seenBackup := map[uuid.UUID]bool{winner.ProviderChannelID: true}
		for _, m := range members {
			if m.lcID == winner.LayoutChannelID {
				for _, bid := range m.backups {
					if !seenBackup[bid] {
						seenBackup[bid] = true
						winnerBackups = append(winnerBackups, bid)
					}
				}
				break
			}
		}

		demoted := make([]qualityCandidateDTO, 0, len(dtos)-1)
		for _, dup := range dtos[1:] {
			// In SD-only mode, leave other HD/FHD/4K variants visible and only hide/delete SD streams (< 720p)
			if req.SDOnlyWhenHDExists && dup.HeightPx >= 720 {
				continue
			}
			canDemoteToBackup := req.DemoteToBackups && dup.Status != "offline" && !seenBackup[dup.ProviderChannelID] && len(winnerBackups) < 5
			if canDemoteToBackup {
				seenBackup[dup.ProviderChannelID] = true
				winnerBackups = append(winnerBackups, dup.ProviderChannelID)
				backupsDemoted++
				if req.Action == "delete" {
					dup.Outcome = "backup_and_delete"
				} else {
					dup.Outcome = "backup_and_hide"
				}
			} else {
				dup.Outcome = req.Action
			}
			demoted = append(demoted, dup)
			duplicatesAffected++

			if !req.DryRun {
				if req.Action == "delete" {
					_, _ = s.pool.Exec(ctx, `DELETE FROM layout_channels WHERE id = $1 AND layout_id = $2`, dup.LayoutChannelID, layoutID)
				} else {
					_, _ = s.pool.Exec(ctx, `UPDATE layout_channels SET is_hidden = TRUE WHERE id = $1 AND layout_id = $2`, dup.LayoutChannelID, layoutID)
				}
			}
		}

		if len(demoted) == 0 {
			continue
		}

		if !req.DryRun && req.DemoteToBackups && len(winnerBackups) > 0 {
			_, _ = s.pool.Exec(ctx, `
				UPDATE layout_channels SET backup_channel_ids = $2 WHERE id = $1 AND layout_id = $3
			`, winner.LayoutChannelID, winnerBackups, layoutID)
		}

		clusters = append(clusters, qualityClusterDTO{
			ClusterKey: key,
			Winner:     winner,
			Demoted:    demoted,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"dry_run":                req.DryRun,
		"probed_streams":         probedCount,
		"duplicate_clusters":     len(clusters),
		"duplicates_affected":    duplicatesAffected,
		"backups_demoted":        backupsDemoted,
		"offline_singles_hidden": offlineSinglesHidden,
		"clusters":               clusters,
	})
}
