package api

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type epgSourceDTO struct {
	ID             uuid.UUID  `json:"id"`
	Name           string     `json:"name"`
	EPGType        string     `json:"epg_type"`
	Priority       int        `json:"priority"`
	IsEnabled      bool       `json:"is_enabled"`
	LastSyncedAt   *time.Time `json:"last_synced_at"`
	LastSyncStatus *string    `json:"last_sync_status"`
	ChannelCount   int        `json:"channel_count"`
	ProgrammeCount int        `json:"programme_count"`
	CreatedAt      time.Time  `json:"created_at"`
}

func (s *Server) handleListEPGSources(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `
		SELECT
			es.id, es.name, es.epg_type, es.priority, es.is_enabled,
			es.last_synced_at, es.last_sync_status, es.created_at,
			(SELECT COUNT(*) FROM epg_channels ec WHERE ec.epg_source_id = es.id),
			(SELECT COUNT(*) FROM epg_programmes ep JOIN epg_channels ec ON ec.id = ep.epg_channel_id WHERE ec.epg_source_id = es.id)
		FROM epg_sources es
		ORDER BY es.priority ASC, es.created_at DESC
	`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to list epg sources")
		return
	}
	defer rows.Close()

	out := make([]epgSourceDTO, 0)
	for rows.Next() {
		var dto epgSourceDTO
		if err := rows.Scan(
			&dto.ID, &dto.Name, &dto.EPGType, &dto.Priority, &dto.IsEnabled,
			&dto.LastSyncedAt, &dto.LastSyncStatus, &dto.CreatedAt,
			&dto.ChannelCount, &dto.ProgrammeCount,
		); err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", "failed to scan epg source")
			return
		}
		out = append(out, dto)
	}
	writeJSON(w, http.StatusOK, map[string]any{"epg_sources": out})
}

func (s *Server) handleCreateEPGSource(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name     string `json:"name"`
		EPGType  string `json:"epg_type"`
		URL      string `json:"url"`
		APIKey   string `json:"api_key"`
		Priority int    `json:"priority"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.URL = strings.TrimSpace(req.URL)
	if req.Name == "" || req.URL == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "name and url are required")
		return
	}
	if req.EPGType == "" {
		req.EPGType = "xmltv_url"
	}
	if req.EPGType != "xmltv_url" && req.EPGType != "curated_api" {
		writeError(w, http.StatusBadRequest, "validation_error", "epg_type must be xmltv_url or curated_api")
		return
	}
	if req.Priority <= 0 {
		req.Priority = 100
	}

	urlEnc, err := s.cipher.EncryptString(req.URL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "crypto_error", "failed to encrypt epg url")
		return
	}
	var keyEnc []byte
	if req.APIKey != "" {
		keyEnc, err = s.cipher.EncryptString(req.APIKey)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "crypto_error", "failed to encrypt api key")
			return
		}
	}

	var id uuid.UUID
	err = s.pool.QueryRow(r.Context(), `
		INSERT INTO epg_sources (name, epg_type, url_enc, api_key_enc, priority)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id
	`, req.Name, req.EPGType, urlEnc, keyEnc, req.Priority).Scan(&id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to create epg source")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "name": req.Name, "epg_type": req.EPGType})
}

func (s *Server) handleUploadEPGSource(w http.ResponseWriter, r *http.Request) {
	limitRequestBody(w, r, maxEPGRequestBytes)
	defer cleanupMultipartForm(r)
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		if isPayloadTooLarge(err) {
			writePayloadTooLarge(w, "XMLTV upload request must be 512 MB or smaller")
			return
		}
		writeError(w, http.StatusBadRequest, "bad_request", "expected multipart form with file")
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", "file field is required")
		return
	}
	defer file.Close()

	if name == "" {
		name = header.Filename
	}

	uploadDir := filepath.Join(s.exportsDir, "uploads", "epg")
	if err := os.MkdirAll(uploadDir, 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, "io_error", "failed to prepare epg upload directory")
		return
	}

	epgID := uuid.New()
	ext := filepath.Ext(header.Filename)
	if ext == "" {
		ext = ".xml"
	}
	destPath := filepath.Join(uploadDir, fmt.Sprintf("%s%s", epgID.String(), ext))
	dst, err := os.Create(destPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "io_error", "failed to save uploaded epg file")
		return
	}
	if _, err := io.Copy(dst, file); err != nil {
		_ = dst.Close()
		writeError(w, http.StatusInternalServerError, "io_error", "failed to stream uploaded epg file")
		return
	}
	_ = dst.Close()

	pathEnc, err := s.cipher.EncryptString(destPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "crypto_error", "failed to encrypt path")
		return
	}
	_, err = s.pool.Exec(r.Context(), `
		INSERT INTO epg_sources (id, name, epg_type, url_enc, priority)
		VALUES ($1, $2, 'xmltv_url', $3, 100)
	`, epgID, name, pathEnc)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to save epg source")
		return
	}

	stats, syncErr := s.ingestSvc.SyncEPGSource(r.Context(), epgID)
	if syncErr != nil {
		writeError(w, http.StatusUnprocessableEntity, "ingest_error", syncErr.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": epgID, "name": name, "stats": stats})
}

func (s *Server) handleDeleteEPGSource(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid epg source id")
		return
	}
	if _, err := s.pool.Exec(r.Context(), `DELETE FROM epg_sources WHERE id = $1`, id); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to delete epg source")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleSyncEPGSource(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid epg source id")
		return
	}

	var epgType string
	var urlEnc, apiKeyEnc []byte
	if err := s.pool.QueryRow(r.Context(), `SELECT epg_type, url_enc, api_key_enc FROM epg_sources WHERE id = $1`, id).Scan(&epgType, &urlEnc, &apiKeyEnc); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "epg source not found")
		return
	}

	if epgType == "curated_api" {
		baseURL, err := s.cipher.DecryptString(urlEnc)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "crypto_error", "failed to decrypt curated url")
			return
		}
		apiKey := ""
		if len(apiKeyEnc) > 0 {
			apiKey, _ = s.cipher.DecryptString(apiKeyEnc)
		}
		stats, err := s.epgSvc.SyncCuratedSource(r.Context(), id, baseURL, apiKey)
		if err != nil {
			writeError(w, http.StatusBadGateway, "sync_failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "completed", "stats": stats})
		return
	}

	stats, err := s.ingestSvc.SyncEPGSource(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusBadGateway, "sync_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "completed", "stats": stats})
}

func (s *Server) handleListEPGCountries(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `
		SELECT country_code, COUNT(*)
		FROM epg_channels
		WHERE country_code IS NOT NULL AND country_code <> ''
		GROUP BY country_code
		ORDER BY country_code ASC
	`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to list epg countries")
		return
	}
	defer rows.Close()

	type countryItem struct {
		Code  string `json:"code"`
		Count int    `json:"count"`
	}
	out := make([]countryItem, 0)
	for rows.Next() {
		var c countryItem
		if err := rows.Scan(&c.Code, &c.Count); err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", "failed to scan country")
			return
		}
		out = append(out, c)
	}
	writeJSON(w, http.StatusOK, map[string]any{"countries": out})
}

func (s *Server) handleSearchEPGChannels(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	country := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("country")))
	epgType := strings.TrimSpace(r.URL.Query().Get("epg_type"))
	langCode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("lang")))
	langOpt, hasLang := lookupLanguage(langCode)
	var sourceID *uuid.UUID
	if raw := strings.TrimSpace(r.URL.Query().Get("source_id")); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_id", "invalid source_id")
			return
		}
		sourceID = &parsed
	}
	limit := 100
	if l, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && l > 0 && l <= 500 {
		limit = l
	}

	rows, err := s.pool.Query(r.Context(), `
		SELECT ec.id, ec.epg_source_id, es.name, es.epg_type, ec.xmltv_id, ec.display_name, ec.country_code, ec.icon_url
		FROM epg_channels ec
		JOIN epg_sources es ON es.id = ec.epg_source_id
		WHERE ($1::uuid IS NULL OR ec.epg_source_id = $1)
		  AND ($2 = '' OR UPPER(COALESCE(ec.country_code, '')) = $2)
		  AND ($3 = '' OR es.epg_type = $3)
		  AND ($4 = '' OR ec.xmltv_id ILIKE '%' || $4 || '%' OR ec.display_name ILIKE '%' || $4 || '%' OR ec.normalized_name % LOWER($4))
		  AND (
		      $6 = FALSE
		      OR LOWER(COALESCE(ec.language, '')) = $7
		      OR UPPER(COALESCE(ec.country_code, '')) = ANY($8)
		      OR LOWER(ec.xmltv_id) ~ $9
		      OR LOWER(ec.display_name || ' ' || es.name) ~ $10
		  )
		ORDER BY
			CASE WHEN $4 <> '' AND LOWER(ec.xmltv_id) = LOWER($4) THEN 0 ELSE 1 END,
			similarity(ec.normalized_name, LOWER($4)) DESC,
			ec.display_name ASC
		LIMIT $5
	`, sourceID, country, epgType, q, limit, hasLang, langOpt.Code, langOpt.Countries, langOpt.IDSuffix, langOpt.TagRegex)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to search epg channels")
		return
	}
	defer rows.Close()

	type epgChDTO struct {
		ID            uuid.UUID `json:"id"`
		EPGSourceID   uuid.UUID `json:"epg_source_id"`
		EPGSourceName string    `json:"epg_source_name"`
		EPGType       string    `json:"epg_type"`
		XMLTVID       string    `json:"xmltv_id"`
		DisplayName   string    `json:"display_name"`
		CountryCode   *string   `json:"country_code"`
		IconURL       *string   `json:"icon_url"`
	}
	out := make([]epgChDTO, 0)
	for rows.Next() {
		var c epgChDTO
		if err := rows.Scan(&c.ID, &c.EPGSourceID, &c.EPGSourceName, &c.EPGType, &c.XMLTVID, &c.DisplayName, &c.CountryCode, &c.IconURL); err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", "failed to scan epg channel")
			return
		}
		out = append(out, c)
	}
	writeJSON(w, http.StatusOK, map[string]any{"channels": out})
}
