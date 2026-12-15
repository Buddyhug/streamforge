package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/auth"
)

type activeConnectionDTO struct {
	UserID            uuid.UUID `json:"user_id"`
	Username          string    `json:"username"`
	XCUsername        string    `json:"xc_username"`
	ActiveConnections int       `json:"active_connections"`
	MaxConnections    int       `json:"max_connections"`
}

type recentJobDTO struct {
	ID           uuid.UUID       `json:"id"`
	JobType      string          `json:"job_type"`
	TargetID     uuid.UUID       `json:"target_id"`
	Status       string          `json:"status"`
	Stats        json.RawMessage `json:"stats"`
	ErrorMessage *string         `json:"error_message"`
	StartedAt    *time.Time      `json:"started_at"`
	FinishedAt   *time.Time      `json:"finished_at"`
	CreatedAt    time.Time       `json:"created_at"`
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	claims := claimsFromContext(r.Context())
	profile, err := s.authSvc.GetUserProfile(r.Context(), claims.UserID)
	if err != nil {
		// Fall back to JWT claims if profile lookup fails
		writeJSON(w, http.StatusOK, map[string]any{
			"id":       claims.UserID,
			"username": claims.Username,
			"role":     claims.Role,
		})
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	claims := claimsFromContext(r.Context())
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	if strings.TrimSpace(req.CurrentPassword) == "" || strings.TrimSpace(req.NewPassword) == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "current_password and new_password are required")
		return
	}

	if err := s.authSvc.ChangePassword(r.Context(), claims.UserID, req.CurrentPassword, req.NewPassword); err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			writeError(w, http.StatusUnauthorized, "invalid_credentials", "current password is incorrect")
			return
		}
		writeError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "password_updated",
		"message": "Your login password has been updated.",
	})
}

func (s *Server) handleRotateXCPassword(w http.ResponseWriter, r *http.Request) {
	claims := claimsFromContext(r.Context())
	newPass, err := s.authSvc.RotateXCPassword(r.Context(), claims.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "rotate_failed", "failed to rotate Xtream Codes password")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"xc_password": newPass,
		"message":     "Xtream Codes API password rotated. Update your IPTV player login.",
	})
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var (
		sourcesCount       int
		activeChannels     int
		onlineChannels     int
		degradedChannels   int
		offlineChannels    int
		epgSourcesCount    int
		epgChannelsCount   int
		epgProgrammesCount int64
		layoutsCount       int
		layoutChannels     int
		mappedChannels     int
		usersCount         int
		cloudTargetsCount  int
		aedProfilesCount   int
	)

	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM sources`).Scan(&sourcesCount)
	_ = s.pool.QueryRow(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE is_active = TRUE),
			COUNT(*) FILTER (WHERE is_active = TRUE AND health_status = 'online'),
			COUNT(*) FILTER (WHERE is_active = TRUE AND health_status = 'degraded'),
			COUNT(*) FILTER (WHERE is_active = TRUE AND health_status = 'offline')
		FROM provider_channels
	`).Scan(&activeChannels, &onlineChannels, &degradedChannels, &offlineChannels)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM epg_sources`).Scan(&epgSourcesCount)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM epg_channels`).Scan(&epgChannelsCount)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM epg_programmes WHERE stop_time > NOW()`).Scan(&epgProgrammesCount)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM layouts`).Scan(&layoutsCount)
	_ = s.pool.QueryRow(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE is_hidden = FALSE),
			COUNT(*) FILTER (WHERE is_hidden = FALSE AND (epg_channel_id IS NOT NULL OR aed_profile_id IS NOT NULL))
		FROM layout_channels
	`).Scan(&layoutChannels, &mappedChannels)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM users WHERE is_active = TRUE`).Scan(&usersCount)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM cloud_sync_targets WHERE is_enabled = TRUE`).Scan(&cloudTargetsCount)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM aed_profiles`).Scan(&aedProfilesCount)

	// Active XC connections
	activeConnsList := make([]activeConnectionDTO, 0)
	totalActiveConns := 0
	if s.xcSrv != nil {
		snap, total := s.xcSrv.ActiveConnectionsSnapshot()
		totalActiveConns = total
		if len(snap) > 0 {
			uids := make([]uuid.UUID, 0, len(snap))
			for uid := range snap {
				uids = append(uids, uid)
			}
			uRows, err := s.pool.Query(ctx, `
				SELECT id, username, xc_username, max_connections
				FROM users
				WHERE id = ANY($1)
			`, uids)
			if err == nil {
				defer uRows.Close()
				for uRows.Next() {
					var item activeConnectionDTO
					if scanErr := uRows.Scan(&item.UserID, &item.Username, &item.XCUsername, &item.MaxConnections); scanErr == nil {
						item.ActiveConnections = snap[item.UserID]
						activeConnsList = append(activeConnsList, item)
					}
				}
			}
		}
	}

	// Recent background sync jobs
	recentJobs := make([]recentJobDTO, 0)
	jRows, err := s.pool.Query(ctx, `
		SELECT id, job_type, target_id, status, COALESCE(stats, '{}'::jsonb), error_message, started_at, finished_at, created_at
		FROM sync_jobs
		ORDER BY created_at DESC
		LIMIT 10
	`)
	if err == nil {
		defer jRows.Close()
		for jRows.Next() {
			var j recentJobDTO
			if scanErr := jRows.Scan(
				&j.ID, &j.JobType, &j.TargetID, &j.Status,
				&j.Stats, &j.ErrorMessage, &j.StartedAt, &j.FinishedAt, &j.CreatedAt,
			); scanErr == nil {
				recentJobs = append(recentJobs, j)
			}
		}
	}

	var aiSummary any
	if s.aiSvc != nil {
		if dto, aiErr := s.aiSvc.GetSettings(ctx); aiErr == nil {
			aiSummary = dto
		}
	}

	var sharedTuner any
	if s.xcSrv != nil {
		sharedTuner = s.xcSrv.MultiplexerSnapshot()
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"server_time": time.Now().UTC(),
		"metrics": map[string]any{
			"sources":               sourcesCount,
			"active_channels":       activeChannels,
			"online_channels":       onlineChannels,
			"degraded_channels":     degradedChannels,
			"offline_channels":      offlineChannels,
			"epg_sources":           epgSourcesCount,
			"epg_channels":          epgChannelsCount,
			"upcoming_programmes":   epgProgrammesCount,
			"layouts":               layoutsCount,
			"layout_channels":       layoutChannels,
			"mapped_channels":       mappedChannels,
			"active_users":          usersCount,
			"cloud_sync_targets":    cloudTargetsCount,
			"aed_profiles":          aedProfilesCount,
			"active_xc_connections": totalActiveConns,
		},
		"active_connections": activeConnsList,
		"shared_tuner":       sharedTuner,
		"recent_jobs":        recentJobs,
		"ai_settings":        aiSummary,
	})
}
