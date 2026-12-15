package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/aed"
)

func (s *Server) handleListAEDProfiles(w http.ResponseWriter, r *http.Request) {
	items, err := s.aedSvc.ListProfiles(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to list AED profiles")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profiles": items})
}

func (s *Server) handleCreateAEDProfile(w http.ResponseWriter, r *http.Request) {
	var req aed.Profile
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	created, err := s.aedSvc.CreateProfile(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleDeleteAEDProfile(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid profile id")
		return
	}
	if err := s.aedSvc.DeleteProfile(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to delete AED profile")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleTestAED(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Profile      aed.Profile `json:"profile"`
		ChannelNames []string    `json:"channel_names"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	if len(req.ChannelNames) == 0 {
		writeError(w, http.StatusBadRequest, "validation_error", "channel_names must contain at least one sample name")
		return
	}
	if req.Profile.Mode == "" {
		req.Profile.Mode = "regex_only"
	}
	if req.Profile.Timezone == "" {
		req.Profile.Timezone = "America/New_York"
	}
	if req.Profile.DefaultDurationM <= 0 {
		req.Profile.DefaultDurationM = 180
	}
	if req.Profile.TitleTemplate == "" {
		req.Profile.TitleTemplate = "{{title}}"
	}
	if req.Profile.FallbackTitle == "" {
		req.Profile.FallbackTitle = "No Event Scheduled"
	}

	results := make([]*aed.TestResult, 0, len(req.ChannelNames))
	now := time.Now().UTC()
	for _, name := range req.ChannelNames {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		res, err := s.aedSvc.EvaluateChannel(r.Context(), req.Profile, name, now, 6*time.Hour, 18*time.Hour)
		if err != nil {
			writeError(w, http.StatusBadRequest, "aed_eval_error", err.Error())
			return
		}
		results = append(results, res)
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

func (s *Server) handleRunLayoutAEDs(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	stats, err := s.aedSvc.SyncLayoutAEDs(r.Context(), layoutID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "aed_sync_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}
