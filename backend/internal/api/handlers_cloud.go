package api

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/cloud"
)

type oauthState struct {
	LayoutID         uuid.UUID  `json:"layout_id"`
	UserID           *uuid.UUID `json:"user_id,omitempty"`
	RemoteFolderPath string     `json:"remote_folder_path"`
	M3UFilename      string     `json:"m3u_filename"`
	EPGFilename      string     `json:"epg_filename"`
	CronSchedule     string     `json:"cron_schedule"`
	Nonce            string     `json:"nonce"`
	ExpiresAt        int64      `json:"expires_at"`
}

func (s *Server) handleCloudOAuthStart(w http.ResponseWriter, r *http.Request) {
	provider := chi.URLParam(r, "provider")
	layoutID, err := uuid.Parse(strings.TrimSpace(r.URL.Query().Get("layout_id")))
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", "layout_id query parameter is required")
		return
	}
	var userID *uuid.UUID
	if rawUID := strings.TrimSpace(r.URL.Query().Get("user_id")); rawUID != "" {
		if parsed, err := uuid.Parse(rawUID); err == nil {
			userID = &parsed
		}
	}

	nonceBytes := make([]byte, 16)
	_, _ = rand.Read(nonceBytes)

	st := oauthState{
		LayoutID:         layoutID,
		UserID:           userID,
		RemoteFolderPath: r.URL.Query().Get("remote_folder_path"),
		M3UFilename:      r.URL.Query().Get("m3u_filename"),
		EPGFilename:      r.URL.Query().Get("epg_filename"),
		CronSchedule:     r.URL.Query().Get("cron_schedule"),
		Nonce:            hex.EncodeToString(nonceBytes),
		ExpiresAt:        time.Now().UTC().Add(15 * time.Minute).Unix(),
	}
	rawState, _ := json.Marshal(st)
	encState, err := s.cipher.Encrypt(rawState)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "crypto_error", "failed to sign oauth state")
		return
	}
	stateStr := base64.RawURLEncoding.EncodeToString(encState)

	authURL, err := s.cloudSvc.BuildAuthURL(provider, stateStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "oauth_not_configured", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"auth_url": authURL})
}

func (s *Server) handleCloudOAuthCallback(w http.ResponseWriter, r *http.Request) {
	provider := chi.URLParam(r, "provider")
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	stateParam := strings.TrimSpace(r.URL.Query().Get("state"))
	if code == "" || stateParam == "" {
		writeError(w, http.StatusBadRequest, "oauth_error", "missing code or state parameter")
		return
	}

	encState, err := base64.RawURLEncoding.DecodeString(stateParam)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_state", "malformed oauth state")
		return
	}
	rawState, err := s.cipher.Decrypt(encState)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_state", "invalid or tampered oauth state")
		return
	}
	var st oauthState
	if err := json.Unmarshal(rawState, &st); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_state", "failed to decode oauth state")
		return
	}
	if st.ExpiresAt == 0 || time.Now().UTC().Unix() > st.ExpiresAt {
		writeError(w, http.StatusBadRequest, "expired_state", "oauth state has expired; please restart authorization")
		return
	}
	if s.oauthNonces != nil && !s.oauthNonces.Consume(st.Nonce, 20*time.Minute) {
		writeError(w, http.StatusBadRequest, "replayed_state", "oauth state has already been used")
		return
	}

	tokens, err := s.cloudSvc.ExchangeCode(r.Context(), provider, code)
	if err != nil {
		writeError(w, http.StatusBadGateway, "oauth_exchange_failed", err.Error())
		return
	}

	exp := tokens.ExpiresAt
	id, err := s.cloudSvc.CreateTarget(r.Context(), cloud.CreateTargetInput{
		LayoutID:         st.LayoutID,
		UserID:           st.UserID,
		Provider:         provider,
		AccessToken:      tokens.AccessToken,
		RefreshToken:     tokens.RefreshToken,
		TokenExpiresAt:   &exp,
		RemoteFolderPath: st.RemoteFolderPath,
		M3UFilename:      st.M3UFilename,
		EPGFilename:      st.EPGFilename,
		CronSchedule:     st.CronSchedule,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to store cloud sync target")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"connected": true,
		"target_id": id,
		"provider":  provider,
	})
}

func (s *Server) handleListCloudTargets(w http.ResponseWriter, r *http.Request) {
	targets, err := s.cloudSvc.ListTargets(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to list cloud targets")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"targets": targets})
}

func (s *Server) handleCreateCloudTarget(w http.ResponseWriter, r *http.Request) {
	var req cloud.CreateTargetInput
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	if req.LayoutID == uuid.Nil {
		writeError(w, http.StatusBadRequest, "validation_error", "layout_id is required")
		return
	}
	id, err := s.cloudSvc.CreateTarget(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "create_target_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (s *Server) handleDeleteCloudTarget(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid target id")
		return
	}
	if err := s.cloudSvc.DeleteTarget(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to delete cloud target")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleRunCloudTarget(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid target id")
		return
	}
	if r.URL.Query().Get("async") == "true" && s.workerEng != nil {
		jobID, err := s.workerEng.EnqueueCloudPush(r.Context(), id)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "queue_error", err.Error())
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"job_id": jobID, "status": "queued"})
		return
	}

	stats, err := s.cloudSvc.ExecuteTarget(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusBadGateway, "cloud_push_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "completed", "stats": stats})
}

func (s *Server) handleListJobs(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if l, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && l > 0 {
		limit = l
	}
	if s.workerEng == nil {
		writeJSON(w, http.StatusOK, map[string]any{"jobs": []any{}})
		return
	}
	jobs, err := s.workerEng.ListJobs(r.Context(), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to list sync jobs")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
}
