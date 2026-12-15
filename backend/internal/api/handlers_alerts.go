package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/notify"
)

func (s *Server) handleListAlertWebhooks(w http.ResponseWriter, r *http.Request) {
	if s.notifySvc == nil {
		writeJSON(w, http.StatusOK, map[string]any{"webhooks": []any{}})
		return
	}
	list, err := s.notifySvc.ListWebhooks(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to list alert webhooks")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"webhooks": list})
}

func (s *Server) handleCreateAlertWebhook(w http.ResponseWriter, r *http.Request) {
	if s.notifySvc == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "notification service unavailable")
		return
	}
	var req notify.CreateWebhookInput
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	dto, err := s.notifySvc.CreateWebhook(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, dto)
}

func (s *Server) handleUpdateAlertWebhook(w http.ResponseWriter, r *http.Request) {
	if s.notifySvc == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "notification service unavailable")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid webhook id")
		return
	}
	var req notify.UpdateWebhookInput
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	dto, err := s.notifySvc.UpdateWebhook(r.Context(), id, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "update_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, dto)
}

func (s *Server) handleDeleteAlertWebhook(w http.ResponseWriter, r *http.Request) {
	if s.notifySvc == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "notification service unavailable")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid webhook id")
		return
	}
	if err := s.notifySvc.DeleteWebhook(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to delete webhook")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleTestAlertWebhook(w http.ResponseWriter, r *http.Request) {
	if s.notifySvc == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "notification service unavailable")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid webhook id")
		return
	}
	if err := s.notifySvc.SendTest(r.Context(), id); err != nil {
		writeError(w, http.StatusBadGateway, "delivery_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Test alert sent!"})
}
