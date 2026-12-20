package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/metadata"
)

func (s *Server) handleGetMetadataSettings(w http.ResponseWriter, r *http.Request) {
	if s.metadataSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "metadata service unavailable")
		return
	}
	dto, err := s.metadataSvc.GetSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, dto)
}

func (s *Server) handleUpdateMetadataSettings(w http.ResponseWriter, r *http.Request) {
	if s.metadataSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "metadata service unavailable")
		return
	}
	var req metadata.UpdateSettingsInput
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	dto, err := s.metadataSvc.UpdateSettings(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, dto)
}

func (s *Server) handleSyncIMDbDataset(w http.ResponseWriter, r *http.Request) {
	if s.metadataSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "metadata service unavailable")
		return
	}
	var req struct {
		MinVotes int `json:"min_votes"`
	}
	_ = decodeJSON(r, &req)
	if req.MinVotes <= 0 {
		req.MinVotes = 500
	}
	stats, err := s.metadataSvc.SyncIMDbRatingsDataset(r.Context(), req.MinVotes)
	if err != nil {
		writeError(w, http.StatusBadGateway, "sync_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleLookupMetadata(w http.ResponseWriter, r *http.Request) {
	if s.metadataSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "metadata service unavailable")
		return
	}
	var req struct {
		Title        string `json:"title"`
		MediaType    string `json:"media_type"` // movie | series | auto
		Year         int    `json:"year"`
		ForceRefresh bool   `json:"force_refresh"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	meta, parsed, err := s.metadataSvc.Lookup(r.Context(), req.Title, req.MediaType, req.Year, req.ForceRefresh)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"parsed":   parsed,
		"metadata": meta,
	})
}

func (s *Server) handleListMetadataLibrary(w http.ResponseWriter, r *http.Request) {
	if s.metadataSvc == nil {
		writeJSON(w, http.StatusOK, map[string]any{"items": []any{}, "total": 0})
		return
	}
	mediaType := r.URL.Query().Get("media_type")
	q := r.URL.Query().Get("q")
	minRating := 0.0
	if mr := strings.TrimSpace(r.URL.Query().Get("min_rating")); mr != "" {
		minRating, _ = strconv.ParseFloat(mr, 64)
	}
	limit := 60
	if ls := strings.TrimSpace(r.URL.Query().Get("limit")); ls != "" {
		if n, err := strconv.Atoi(ls); err == nil && n > 0 {
			limit = n
		}
	}
	items, err := s.metadataSvc.ListCached(r.Context(), mediaType, q, minRating, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to load cached metadata library")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": len(items),
	})
}

func (s *Server) handleDeleteMetadataItem(w http.ResponseWriter, r *http.Request) {
	if s.metadataSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "metadata service unavailable")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid metadata id")
		return
	}
	if err := s.metadataSvc.DeleteCached(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to delete metadata item")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

// handleEnrichSourceVODMetadata batch-enriches movies or series from an XC IPTV source into media_metadata
// so XC clients immediately see posters, IMDb ratings, plots, and smart collections.
func (s *Server) handleEnrichSourceVODMetadata(w http.ResponseWriter, r *http.Request) {
	if s.metadataSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "metadata service unavailable")
		return
	}
	sourceID, err := uuid.Parse(chi.URLParam(r, "sourceId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid source id")
		return
	}

	var req struct {
		MediaType string `json:"media_type"` // movie | series
		Limit     int    `json:"limit"`
	}
	_ = decodeJSON(r, &req)
	if req.MediaType != "series" {
		req.MediaType = "movie"
	}
	if req.Limit <= 0 || req.Limit > 50 {
		req.Limit = 20
	}

	ctx := r.Context()
	var sourceType string
	var baseEnc, userEnc, passEnc []byte
	err = s.pool.QueryRow(ctx, `
		SELECT source_type, base_url_enc, username_enc, password_enc
		FROM sources WHERE id = $1
	`, sourceID).Scan(&sourceType, &baseEnc, &userEnc, &passEnc)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "source not found")
		return
	}
	if sourceType != "xc_api" {
		writeError(w, http.StatusBadRequest, "unsupported_source", "VOD/Series catalog enrichment requires an Xtream Codes (xc_api) source")
		return
	}
	baseURL, _ := s.cipher.DecryptString(baseEnc)
	username, _ := s.cipher.DecryptString(userEnc)
	password, _ := s.cipher.DecryptString(passEnc)

	action := "get_vod_streams"
	if req.MediaType == "series" {
		action = "get_series"
	}
	q := url.Values{}
	q.Set("username", username)
	q.Set("password", password)
	q.Set("action", action)
	upstreamURL := fmt.Sprintf("%s/player_api.php?%s", strings.TrimRight(baseURL, "/"), q.Encode())

	client := &http.Client{Timeout: 20 * time.Second}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, upstreamURL, nil)
	if err != nil {
		writeError(w, http.StatusBadGateway, "upstream_error", err.Error())
		return
	}
	resp, err := client.Do(httpReq)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			_ = resp.Body.Close()
		}
		writeError(w, http.StatusBadGateway, "upstream_error", "failed to fetch upstream XC catalog")
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 25<<20))
	_ = resp.Body.Close()

	var items []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &items); err != nil {
		writeError(w, http.StatusBadGateway, "upstream_parse_error", "upstream XC catalog did not return a JSON array")
		return
	}

	scanned := 0
	matched := 0
	fromCache := 0
	sample := make([]metadata.MediaMetadata, 0, 10)
	for _, it := range items {
		if scanned >= req.Limit {
			break
		}
		if strings.TrimSpace(it.Name) == "" {
			continue
		}
		scanned++
		meta, _, err := s.metadataSvc.Lookup(ctx, it.Name, req.MediaType, 0, false)
		if err != nil || meta == nil {
			continue
		}
		matched++
		if meta.FromCache {
			fromCache++
		}
		if len(sample) < 10 {
			sample = append(sample, *meta)
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"media_type":     req.MediaType,
		"catalog_total":  len(items),
		"titles_scanned": scanned,
		"titles_matched": matched,
		"from_cache":     fromCache,
		"sample":         sample,
	})
}

func (s *Server) handleGetCatalogSettings(w http.ResponseWriter, r *http.Request) {
	if s.metadataSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "metadata service unavailable")
		return
	}
	settings, err := s.metadataSvc.GetCatalogSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to load catalog settings")
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) handleUpdateCatalogSettings(w http.ResponseWriter, r *http.Request) {
	if s.metadataSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "metadata service unavailable")
		return
	}
	var req metadata.UpdateCatalogSettingsInput
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	settings, err := s.metadataSvc.UpdateCatalogSettings(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) handleListCatalogThreads(w http.ResponseWriter, r *http.Request) {
	if s.metadataSvc == nil {
		writeJSON(w, http.StatusOK, map[string]any{"threads": []any{}})
		return
	}
	threads, err := s.metadataSvc.ListCatalogThreads(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to load catalog threads")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"threads": threads})
}

func (s *Server) handleCreateCatalogThread(w http.ResponseWriter, r *http.Request) {
	if s.metadataSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "metadata service unavailable")
		return
	}
	var req metadata.CreateCatalogThreadInput
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	thread, err := s.metadataSvc.CreateCatalogThread(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, thread)
}

func (s *Server) handleDeleteCatalogThread(w http.ResponseWriter, r *http.Request) {
	if s.metadataSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "metadata service unavailable")
		return
	}
	threadID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid catalog thread id")
		return
	}
	if err := s.metadataSvc.DeleteCatalogThread(r.Context(), threadID); err != nil {
		if strings.Contains(err.Error(), "cannot be deleted") {
			writeError(w, http.StatusConflict, "system_thread", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "db_error", "failed to delete catalog thread")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleSyncCatalogThread(w http.ResponseWriter, r *http.Request) {
	if s.metadataSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "metadata service unavailable")
		return
	}
	threadID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid catalog thread id")
		return
	}
	result, err := s.metadataSvc.SyncCatalogThread(r.Context(), threadID)
	if err != nil {
		writeError(w, http.StatusBadGateway, "sync_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleListCatalogThreadItems(w http.ResponseWriter, r *http.Request) {
	if s.metadataSvc == nil {
		writeJSON(w, http.StatusOK, map[string]any{"items": []any{}})
		return
	}
	threadID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid catalog thread id")
		return
	}
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if parsed, parseErr := strconv.Atoi(raw); parseErr == nil {
			limit = parsed
		}
	}
	items, err := s.metadataSvc.ListCatalogThreadItems(r.Context(), threadID, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to load catalog thread items")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
