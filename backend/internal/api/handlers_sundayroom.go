package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/sundayroom"
)

type createSundayRoomDestinationRequest struct {
	Name       string `json:"name"`
	Endpoint   string `json:"endpoint"`
	Credential string `json:"credential"`
}

func (s *Server) handleDeleteSundayRoomDestination(w http.ResponseWriter, r *http.Request) {
	if s.sundayroomSvc == nil {
		writeError(w, http.StatusNotImplemented, "sundayroom_unconfigured", "SundayRoom publishing is not configured")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_destination_id", "destination id is invalid")
		return
	}
	if err := s.sundayroomSvc.DeleteDestination(r.Context(), id); err != nil {
		writeError(w, http.StatusNotFound, "destination_delete_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handlePublishSundayRoomDestination(w http.ResponseWriter, r *http.Request) {
	if s.sundayroomSvc == nil {
		writeError(w, http.StatusNotImplemented, "sundayroom_unconfigured", "SundayRoom publishing is not configured")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_destination_id", "destination id is invalid")
		return
	}
	var manifest sundayroom.Manifest
	if err := decodeJSON(r, &manifest); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_manifest", "manifest body is invalid")
		return
	}
	ack, err := s.sundayroomSvc.Publish(r.Context(), id, manifest, 3, time.Second)
	if err != nil {
		writeError(w, http.StatusBadGateway, "sundayroom_publish_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ack)
}

type publishSundayRoomGuideRequest struct {
	PublishedAt time.Time         `json:"published_at"`
	Channels    []guideChannelDTO `json:"channels"`
}

type publishSundayRoomLayoutRequest struct {
	LayoutID    string    `json:"layout_id"`
	Hours       int       `json:"hours"`
	PublishedAt time.Time `json:"published_at"`
}

type sundayRoomPublishResponse struct {
	sundayroom.Acknowledgement
	ChannelCount int `json:"channel_count"`
}

func (s *Server) handlePublishSundayRoomGuide(w http.ResponseWriter, r *http.Request) {
	if s.sundayroomSvc == nil {
		writeError(w, http.StatusNotImplemented, "sundayroom_unconfigured", "SundayRoom publishing is not configured")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_destination_id", "destination id is invalid")
		return
	}
	var req publishSundayRoomGuideRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_guide", "guide body is invalid")
		return
	}
	if req.PublishedAt.IsZero() {
		req.PublishedAt = time.Now().UTC()
	}
	manifest, err := manifestFromGuide(req.Channels, req.PublishedAt)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_guide", err.Error())
		return
	}
	ack, err := s.sundayroomSvc.Publish(r.Context(), id, manifest, 3, time.Second)
	if err != nil {
		writeError(w, http.StatusBadGateway, "sundayroom_publish_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ack)
}

func (s *Server) handlePublishSundayRoomLayout(w http.ResponseWriter, r *http.Request) {
	if s.sundayroomSvc == nil {
		writeError(w, http.StatusNotImplemented, "sundayroom_unconfigured", "SundayRoom publishing is not configured")
		return
	}
	destinationID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_destination_id", "destination id is invalid")
		return
	}
	var req publishSundayRoomLayoutRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_layout_publish", "request body is invalid")
		return
	}
	layoutID, err := uuid.Parse(strings.TrimSpace(req.LayoutID))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_layout_id", "layout_id is invalid")
		return
	}
	if req.PublishedAt.IsZero() {
		req.PublishedAt = time.Now().UTC()
	}
	manifest, channelCount, err := s.buildSundayRoomLayoutManifest(r.Context(), layoutID, req.PublishedAt, req.Hours)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_layout_publish", err.Error())
		return
	}
	ack, err := s.sundayroomSvc.Publish(r.Context(), destinationID, manifest, 3, time.Second)
	if err != nil {
		writeError(w, http.StatusBadGateway, "sundayroom_publish_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sundayRoomPublishResponse{Acknowledgement: ack, ChannelCount: channelCount})
}

func manifestFromGuide(channels []guideChannelDTO, publishedAt time.Time) (sundayroom.Manifest, error) {
	converted := make([]sundayroom.Channel, 0, len(channels))
	for position, channel := range channels {
		programs := make([]sundayroom.Program, 0, len(channel.Programmes))
		for _, programme := range channel.Programmes {
			programs = append(programs, sundayroom.Program{
				ID: programmeID(programme.ID), Title: firstNonEmpty(programme.DisplayTitle, programme.Title),
				Description: programme.Description, StartsAt: programme.StartTime, EndsAt: programme.StopTime,
				Artwork: programme.IconURL,
			})
		}
		name := firstNonEmpty(channel.CustomName, channel.EPGXMLTVIDValue(), "Unnamed channel")
		converted = append(converted, sundayroom.Channel{ID: channel.ID.String(), Name: name, Logo: channel.LogoURL, Position: position + 1, Programs: programs})
	}
	return sundayroom.BuildManifest(publishedAt, converted)
}

func programmeID(id int64) string { return strconv.FormatInt(id, 10) }

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func (c guideChannelDTO) EPGXMLTVIDValue() string {
	if c.EPGXMLTVID != nil {
		return *c.EPGXMLTVID
	}
	return ""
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

func (s *Server) handleListSundayRoomHistory(w http.ResponseWriter, r *http.Request) {
	if s.sundayroomSvc == nil {
		writeError(w, http.StatusNotImplemented, "sundayroom_unconfigured", "SundayRoom publishing is not configured")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_destination_id", "destination id is invalid")
		return
	}
	limit := 20
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		limit, err = strconv.Atoi(rawLimit)
		if err != nil || limit < 1 || limit > 100 {
			writeError(w, http.StatusBadRequest, "invalid_history_limit", "limit must be between 1 and 100")
			return
		}
	}
	history, err := s.sundayroomSvc.ListPublishHistory(r.Context(), id, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "publish_history_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, history)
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
