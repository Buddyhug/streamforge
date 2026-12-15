package api

import (
	"net/http"
	"strings"

	"github.com/streamforge/backend/internal/sundayroom"
)

type createSundayRoomDestinationRequest struct {
	Name       string `json:"name"`
	Endpoint   string `json:"endpoint"`
	Credential string `json:"credential"`
}

func (s *Server) handleListSundayRoomDestinations(w http.ResponseWriter, r *http.Request) {
	if s.sundayroomSvc == nil {
		writeError(w, http.StatusNotImplemented, "sundayroom_unconfigured", "SundayRoom publishing is not configured")
		return
	}
	destinations, err := s.sundayroomSvc.ListDestinations(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "destination_list_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, destinations)
}

func (s *Server) handleCreateSundayRoomDestination(w http.ResponseWriter, r *http.Request) {
	if s.sundayroomSvc == nil {
		writeError(w, http.StatusNotImplemented, "sundayroom_unconfigured", "SundayRoom publishing is not configured")
		return
	}
	var req createSundayRoomDestinationRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "request body is invalid")
		return
	}
	if strings.TrimSpace(req.Credential) == "" {
		writeError(w, http.StatusBadRequest, "credential_required", "destination credential is required")
		return
	}
	destination, err := s.sundayroomSvc.CreateDestination(r.Context(), req.Name, req.Endpoint, req.Credential)
	if err != nil {
		writeError(w, http.StatusBadRequest, "destination_create_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, destination)
}
