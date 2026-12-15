package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/users"
)

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	items, err := s.usersSvc.ListUsers(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to list users")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": items})
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req users.CreateUserInput
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	u, err := s.usersSvc.CreateUser(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "create_user_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, u)
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid user id")
		return
	}
	var req users.UpdateUserInput
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	if err := s.usersSvc.UpdateUser(r.Context(), id, req); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to update user")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": true})
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid user id")
		return
	}
	if err := s.usersSvc.DeleteUser(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to delete user")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleAssignUserLayout(w http.ResponseWriter, r *http.Request) {
	userID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid user id")
		return
	}
	var req users.AssignLayoutInput
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	if req.LayoutID == uuid.Nil {
		writeError(w, http.StatusBadRequest, "validation_error", "layout_id is required")
		return
	}
	if err := s.usersSvc.AssignLayout(r.Context(), userID, req); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to assign layout")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"assigned": true})
}

func (s *Server) handleUnassignUserLayout(w http.ResponseWriter, r *http.Request) {
	userID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid user id")
		return
	}
	layoutID, err := uuid.Parse(chi.URLParam(r, "layoutId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	if err := s.usersSvc.UnassignLayout(r.Context(), userID, layoutID); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to remove layout assignment")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": true})
}

func (s *Server) handleUpsertUserCredential(w http.ResponseWriter, r *http.Request) {
	userID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid user id")
		return
	}
	var req struct {
		SourceID uuid.UUID `json:"source_id"`
		Username string    `json:"username"`
		Password string    `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	if req.SourceID == uuid.Nil {
		writeError(w, http.StatusBadRequest, "validation_error", "source_id is required")
		return
	}
	if err := s.usersSvc.UpsertSourceCredential(r.Context(), userID, req.SourceID, req.Username, req.Password); err != nil {
		writeError(w, http.StatusBadRequest, "credential_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": true})
}

func (s *Server) handleDeleteUserCredential(w http.ResponseWriter, r *http.Request) {
	userID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid user id")
		return
	}
	sourceID, err := uuid.Parse(chi.URLParam(r, "sourceId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid source id")
		return
	}
	if err := s.usersSvc.DeleteSourceCredential(r.Context(), userID, sourceID); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to delete credential")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}
