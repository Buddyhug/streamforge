package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/ai"
)

func (s *Server) handleGetAISettings(w http.ResponseWriter, r *http.Request) {
	dto, err := s.aiSvc.GetSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to load AI settings")
		return
	}
	writeJSON(w, http.StatusOK, dto)
}

func (s *Server) handleUpdateAISettings(w http.ResponseWriter, r *http.Request) {
	var req ai.UpdateSettingsInput
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	dto, err := s.aiSvc.UpdateSettings(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, dto)
}

func (s *Server) handleTestAIConnection(w http.ResponseWriter, r *http.Request) {
	provider, reply, latencyMs, err := s.aiSvc.TestConnection(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "ai_connection_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"provider":   provider,
		"reply":      reply,
		"latency_ms": latencyMs,
	})
}

func (s *Server) handleAISmartMapEPG(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	var req ai.SmartMapRequest
	if err := decodeJSON(r, &req); err != nil {
		// Allow empty body with sensible dry_run defaults.
		req = ai.SmartMapRequest{DryRun: true, MinConfidence: 0.70, Limit: 30}
	}
	res, err := s.aiSvc.SmartMapLayout(r.Context(), layoutID, req)
	if err != nil {
		writeError(w, http.StatusBadGateway, "ai_map_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleApplyAIMapEPG(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	var req struct {
		Matches      []ai.ApprovedMatch `json:"matches"`
		LockMappings bool               `json:"lock_mappings"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	applied, err := s.aiSvc.ApplyMatches(r.Context(), layoutID, req.Matches, req.LockMappings)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"applied": applied})
}

func (s *Server) handleAIEnrichEPG(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	var req ai.EnrichRequest
	if err := decodeJSON(r, &req); err != nil {
		req = ai.EnrichRequest{DryRun: true, FillMissingDescriptions: true, Limit: 30}
	}
	res, err := s.aiSvc.EnrichLayoutGuide(r.Context(), layoutID, req)
	if err != nil {
		writeError(w, http.StatusBadGateway, "ai_enrich_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleApplyAIEnrichEPG(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Updates []ai.ApprovedEnrichment `json:"updates"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	applied, err := s.aiSvc.ApplyEnrichments(r.Context(), req.Updates)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"applied": applied})
}
