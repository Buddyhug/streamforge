package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/ingest"
)

type sourceDTO struct {
	ID               uuid.UUID  `json:"id"`
	Name             string     `json:"name"`
	SourceType       string     `json:"source_type"`
	UserAgent        string     `json:"user_agent"`
	SyncIntervalMins int        `json:"sync_interval_mins"`
	LastSyncedAt     *time.Time `json:"last_synced_at"`
	LastSyncStatus   *string    `json:"last_sync_status"`
	LastSyncError    *string    `json:"last_sync_error"`
	CategoryCount    int        `json:"category_count"`
	ChannelCount     int        `json:"channel_count"`
	CreatedAt        time.Time  `json:"created_at"`
}

type createSourceReq struct {
	Name             string `json:"name"`
	SourceType       string `json:"source_type"` // m3u_url | xc_api
	BaseURL          string `json:"base_url"`
	Username         string `json:"username"`
	Password         string `json:"password"`
	UserAgent        string `json:"user_agent"`
	SyncIntervalMins int    `json:"sync_interval_mins"`
	AutoImportEPG    bool   `json:"auto_import_epg"`
}

func (s *Server) handleListSources(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `
		SELECT
			src.id, src.name, src.source_type, COALESCE(src.user_agent, 'IPTVEditor/1.0'),
			src.sync_interval_mins, src.last_synced_at, src.last_sync_status, src.last_sync_error,
			src.created_at,
			(SELECT COUNT(*) FROM provider_categories pc WHERE pc.source_id = src.id AND pc.is_active = TRUE),
			(SELECT COUNT(*) FROM provider_channels ch WHERE ch.source_id = src.id AND ch.is_active = TRUE)
		FROM sources src
		ORDER BY src.created_at DESC
	`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to list sources")
		return
	}
	defer rows.Close()

	out := make([]sourceDTO, 0)
	for rows.Next() {
		var dto sourceDTO
		if err := rows.Scan(
			&dto.ID, &dto.Name, &dto.SourceType, &dto.UserAgent,
			&dto.SyncIntervalMins, &dto.LastSyncedAt, &dto.LastSyncStatus, &dto.LastSyncError,
			&dto.CreatedAt, &dto.CategoryCount, &dto.ChannelCount,
		); err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", "failed to scan source")
			return
		}
		out = append(out, dto)
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": out})
}

func (s *Server) handleCreateSource(w http.ResponseWriter, r *http.Request) {
	var req createSourceReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.BaseURL = strings.TrimSpace(req.BaseURL)
	if req.Name == "" || req.BaseURL == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "name and base_url are required")
		return
	}
	if req.SourceType != "m3u_url" && req.SourceType != "xc_api" {
		writeError(w, http.StatusBadRequest, "validation_error", "source_type must be m3u_url or xc_api")
		return
	}
	if req.SourceType == "xc_api" && (strings.TrimSpace(req.Username) == "" || strings.TrimSpace(req.Password) == "") {
		writeError(w, http.StatusBadRequest, "validation_error", "username and password are required for xc_api sources")
		return
	}
	if req.UserAgent == "" {
		req.UserAgent = "IPTVEditor/1.0"
	}
	if req.SyncIntervalMins <= 0 {
		req.SyncIntervalMins = 720
	}

	urlEnc, err := s.cipher.EncryptString(req.BaseURL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "crypto_error", "failed to encrypt source url")
		return
	}
	var userEnc, passEnc []byte
	if req.Username != "" {
		userEnc, err = s.cipher.EncryptString(req.Username)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "crypto_error", "failed to encrypt username")
			return
		}
	}
	if req.Password != "" {
		passEnc, err = s.cipher.EncryptString(req.Password)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "crypto_error", "failed to encrypt password")
			return
		}
	}

	var id uuid.UUID
	err = s.pool.QueryRow(r.Context(), `
		INSERT INTO sources (name, source_type, base_url_enc, username_enc, password_enc, user_agent, sync_interval_mins)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id
	`, req.Name, req.SourceType, urlEnc, userEnc, passEnc, req.UserAgent, req.SyncIntervalMins).Scan(&id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to create source")
		return
	}

	resp := map[string]any{
		"id":          id,
		"name":        req.Name,
		"source_type": req.SourceType,
	}

	if req.SourceType == "xc_api" && req.AutoImportEPG {
		if epgID, created, epgErr := s.ensureXCEPGSource(r.Context(), req.Name, req.BaseURL, req.Username, req.Password); epgErr == nil {
			resp["epg_source_id"] = epgID
			resp["epg_created"] = created
			if s.workerEng != nil {
				_, _ = s.workerEng.EnqueueEPGSync(r.Context(), epgID)
			}
		}
	}

	writeJSON(w, http.StatusCreated, resp)
}

func buildXCXMLTVURL(baseURL, username, password string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	// Strip /player_api.php or /get.php if user pasted a full endpoint URL
	for _, suffix := range []string{"/player_api.php", "/panel_api.php", "/get.php", "/xmltv.php"} {
		if strings.HasSuffix(strings.ToLower(trimmed), suffix) {
			trimmed = trimmed[:len(trimmed)-len(suffix)]
			break
		}
	}
	q := url.Values{}
	q.Set("username", username)
	q.Set("password", password)
	return trimmed + "/xmltv.php?" + q.Encode()
}

func (s *Server) ensureXCEPGSource(ctx context.Context, sourceName, baseURL, username, password string) (uuid.UUID, bool, error) {
	epgName := sourceName + " (XC EPG)"
	xmltvURL := buildXCXMLTVURL(baseURL, username, password)
	urlEnc, err := s.cipher.EncryptString(xmltvURL)
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("encrypting xc xmltv url: %w", err)
	}

	var existingID uuid.UUID
	err = s.pool.QueryRow(ctx, `
		SELECT id FROM epg_sources WHERE name = $1 AND epg_type = 'xmltv_url' LIMIT 1
	`, epgName).Scan(&existingID)
	if err == nil {
		// Refresh stored URL in case credentials changed
		_, _ = s.pool.Exec(ctx, `UPDATE epg_sources SET url_enc = $2, is_enabled = TRUE WHERE id = $1`, existingID, urlEnc)
		return existingID, false, nil
	}

	var newID uuid.UUID
	err = s.pool.QueryRow(ctx, `
		INSERT INTO epg_sources (name, epg_type, url_enc, priority, is_enabled)
		VALUES ($1, 'xmltv_url', $2, 50, TRUE)
		RETURNING id
	`, epgName, urlEnc).Scan(&newID)
	if err != nil {
		return uuid.Nil, false, err
	}
	return newID, true, nil
}

// handleImportSourceXCEPG creates (or updates) an XMLTV EPG source from an existing Xtream Codes provider's credentials
// and triggers an immediate background sync.
func (s *Server) handleImportSourceXCEPG(w http.ResponseWriter, r *http.Request) {
	sourceID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid source id")
		return
	}

	var (
		name       string
		sourceType string
		urlEnc     []byte
		userEnc    []byte
		passEnc    []byte
	)
	err = s.pool.QueryRow(r.Context(), `
		SELECT name, source_type, base_url_enc, username_enc, password_enc
		FROM sources
		WHERE id = $1
	`, sourceID).Scan(&name, &sourceType, &urlEnc, &userEnc, &passEnc)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "source not found")
		return
	}
	if sourceType != "xc_api" {
		writeError(w, http.StatusBadRequest, "unsupported_source", "auto XMLTV import is only available for Xtream Codes (xc_api) sources")
		return
	}

	baseURL, err := s.cipher.DecryptString(urlEnc)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "crypto_error", "failed to decrypt source url")
		return
	}
	username, err := s.cipher.DecryptString(userEnc)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "crypto_error", "failed to decrypt source username")
		return
	}
	password, err := s.cipher.DecryptString(passEnc)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "crypto_error", "failed to decrypt source password")
		return
	}

	epgID, created, err := s.ensureXCEPGSource(r.Context(), name, baseURL, username, password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to create XC EPG source")
		return
	}

	var syncJobID *uuid.UUID
	if s.workerEng != nil {
		if jid, qErr := s.workerEng.EnqueueEPGSync(r.Context(), epgID); qErr == nil {
			syncJobID = &jid
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"epg_source_id": epgID,
		"epg_name":      name + " (XC EPG)",
		"created":       created,
		"sync_queued":   syncJobID != nil,
		"job_id":        syncJobID,
	})
}

func (s *Server) handleUploadM3USource(w http.ResponseWriter, r *http.Request) {
	limitRequestBody(w, r, maxM3URequestBytes)
	defer cleanupMultipartForm(r)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		if isPayloadTooLarge(err) {
			writePayloadTooLarge(w, "M3U upload request must be 512 MB or smaller")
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
		name = strings.TrimSuffix(header.Filename, filepath.Ext(header.Filename))
	}

	uploadDir := filepath.Join(s.exportsDir, "uploads", "m3u")
	if err := os.MkdirAll(uploadDir, 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, "io_error", "failed to prepare upload directory")
		return
	}

	sourceID := uuid.New()
	destPath := filepath.Join(uploadDir, fmt.Sprintf("%s.m3u8", sourceID.String()))
	dst, err := os.Create(destPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "io_error", "failed to save uploaded m3u file")
		return
	}
	if _, err := io.Copy(dst, file); err != nil {
		_ = dst.Close()
		writeError(w, http.StatusInternalServerError, "io_error", "failed to stream uploaded m3u file")
		return
	}
	_ = dst.Close()

	pathEnc, err := s.cipher.EncryptString(destPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "crypto_error", "failed to encrypt file path")
		return
	}

	_, err = s.pool.Exec(r.Context(), `
		INSERT INTO sources (id, name, source_type, base_url_enc, user_agent, sync_interval_mins)
		VALUES ($1, $2, 'm3u_file', $3, 'IPTVEditor/1.0', 0)
	`, sourceID, name, pathEnc)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to persist m3u source")
		return
	}

	stats, syncErr := s.ingestSvc.SyncSource(r.Context(), sourceID)
	if syncErr != nil {
		writeError(w, http.StatusUnprocessableEntity, "ingest_error", syncErr.Error())
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"id":          sourceID,
		"name":        name,
		"source_type": "m3u_file",
		"stats":       stats,
	})
}

func (s *Server) handleDeleteSource(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid source id")
		return
	}
	if _, err := s.pool.Exec(r.Context(), `DELETE FROM sources WHERE id = $1`, id); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to delete source")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleSyncSource(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid source id")
		return
	}
	stats, err := s.ingestSvc.SyncSource(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusBadGateway, "sync_failed", err.Error())
		return
	}
	autoSyncStats, _ := s.layoutSvc.RunAutoSyncForSource(r.Context(), id)
	aedLayoutsRefreshed := 0
	if s.aedSvc != nil {
		rows, qErr := s.pool.Query(r.Context(), `
			SELECT DISTINCT lc.layout_id
			FROM layout_channels lc
			JOIN provider_channels pc ON pc.id = lc.provider_channel_id
			WHERE pc.source_id = $1 AND lc.aed_profile_id IS NOT NULL
		`, id)
		if qErr == nil {
			var layoutIDs []uuid.UUID
			for rows.Next() {
				var lid uuid.UUID
				if rows.Scan(&lid) == nil {
					layoutIDs = append(layoutIDs, lid)
				}
			}
			rows.Close()
			for _, lid := range layoutIDs {
				if _, aErr := s.aedSvc.SyncLayoutAEDs(r.Context(), lid); aErr == nil {
					aedLayoutsRefreshed++
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":                "completed",
		"stats":                 stats,
		"auto_sync":             autoSyncStats,
		"aed_layouts_refreshed": aedLayoutsRefreshed,
	})
}

func (s *Server) handleListSourceCategories(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid source id")
		return
	}
	rows, err := s.pool.Query(r.Context(), `
		SELECT
			c.id, c.external_id, c.name, c.category_type, c.is_active,
			(SELECT COUNT(*) FROM provider_channels ch WHERE ch.category_id = c.id AND ch.is_active = TRUE)
		FROM provider_categories c
		WHERE c.source_id = $1
		ORDER BY c.name ASC
	`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to list categories")
		return
	}
	defer rows.Close()

	type catDTO struct {
		ID           uuid.UUID `json:"id"`
		ExternalID   string    `json:"external_id"`
		Name         string    `json:"name"`
		CategoryType string    `json:"category_type"`
		IsActive     bool      `json:"is_active"`
		ChannelCount int       `json:"channel_count"`
	}
	out := make([]catDTO, 0)
	for rows.Next() {
		var c catDTO
		if err := rows.Scan(&c.ID, &c.ExternalID, &c.Name, &c.CategoryType, &c.IsActive, &c.ChannelCount); err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", "failed to scan category")
			return
		}
		out = append(out, c)
	}
	writeJSON(w, http.StatusOK, map[string]any{"categories": out})
}

func (s *Server) handleListSourceChannels(w http.ResponseWriter, r *http.Request) {
	sourceID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid source id")
		return
	}

	q := strings.TrimSpace(r.URL.Query().Get("q"))
	langCode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("lang")))
	langOpt, hasLang := lookupLanguage(langCode)
	var catID *uuid.UUID
	if rawCat := strings.TrimSpace(r.URL.Query().Get("category_id")); rawCat != "" {
		parsed, err := uuid.Parse(rawCat)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_id", "invalid category_id")
			return
		}
		catID = &parsed
	}

	limit := 200
	if l, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && l > 0 && l <= 1000 {
		limit = l
	}
	page := 1
	if p, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && p > 0 {
		page = p
	}
	offset := (page - 1) * limit

	var total int
	err = s.pool.QueryRow(r.Context(), `
		SELECT COUNT(*)
		FROM provider_channels pc
		LEFT JOIN provider_categories cat ON cat.id = pc.category_id
		WHERE pc.source_id = $1
		  AND pc.is_active = TRUE
		  AND ($2::uuid IS NULL OR pc.category_id = $2)
		  AND ($3 = '' OR pc.raw_name ILIKE '%' || $3 || '%' OR pc.tvg_id ILIKE '%' || $3 || '%')
		  AND (
		      $4 = FALSE
		      OR LOWER(COALESCE(pc.language, '')) = $5
		      OR LOWER(COALESCE(pc.tvg_id, '')) ~ $6
		      OR LOWER(pc.raw_name || ' ' || COALESCE(cat.name, '')) ~ $7
		  )
	`, sourceID, catID, q, hasLang, langOpt.Code, langOpt.IDSuffix, langOpt.TagRegex).Scan(&total)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to count provider channels")
		return
	}

	rows, err := s.pool.Query(r.Context(), `
		SELECT
			pc.id, pc.category_id, COALESCE(cat.name, 'Uncategorized'),
			pc.external_id, pc.raw_name, pc.normalized_name,
			pc.tvg_id, pc.tvg_logo, pc.is_active
		FROM provider_channels pc
		LEFT JOIN provider_categories cat ON cat.id = pc.category_id
		WHERE pc.source_id = $1
		  AND pc.is_active = TRUE
		  AND ($2::uuid IS NULL OR pc.category_id = $2)
		  AND ($3 = '' OR pc.raw_name ILIKE '%' || $3 || '%' OR pc.tvg_id ILIKE '%' || $3 || '%')
		  AND (
		      $6 = FALSE
		      OR LOWER(COALESCE(pc.language, '')) = $7
		      OR LOWER(COALESCE(pc.tvg_id, '')) ~ $8
		      OR LOWER(pc.raw_name || ' ' || COALESCE(cat.name, '')) ~ $9
		  )
		ORDER BY pc.raw_name ASC
		LIMIT $4 OFFSET $5
	`, sourceID, catID, q, limit, offset, hasLang, langOpt.Code, langOpt.IDSuffix, langOpt.TagRegex)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to list provider channels")
		return
	}
	defer rows.Close()

	type provChDTO struct {
		ID             uuid.UUID  `json:"id"`
		CategoryID     *uuid.UUID `json:"category_id"`
		CategoryName   string     `json:"category_name"`
		ExternalID     string     `json:"external_id"`
		RawName        string     `json:"raw_name"`
		NormalizedName string     `json:"normalized_name"`
		TvgID          *string    `json:"tvg_id"`
		TvgLogo        *string    `json:"tvg_logo"`
		IsActive       bool       `json:"is_active"`
	}
	out := make([]provChDTO, 0)
	for rows.Next() {
		var c provChDTO
		if err := rows.Scan(
			&c.ID, &c.CategoryID, &c.CategoryName,
			&c.ExternalID, &c.RawName, &c.NormalizedName,
			&c.TvgID, &c.TvgLogo, &c.IsActive,
		); err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", "failed to scan provider channel")
			return
		}
		out = append(out, c)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"channels": out,
		"total":    total,
		"page":     page,
		"limit":    limit,
	})
}

func (s *Server) handleListXCVODSeriesCategories(w http.ResponseWriter, r *http.Request) {
	sourceID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid source id")
		return
	}

	var sourceType, userAgent string
	var baseEnc, userEnc, passEnc []byte
	err = s.pool.QueryRow(r.Context(), `
		SELECT source_type, base_url_enc, username_enc, password_enc, COALESCE(user_agent, 'IPTVEditor/1.0')
		FROM sources WHERE id = $1
	`, sourceID).Scan(&sourceType, &baseEnc, &userEnc, &passEnc, &userAgent)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "source not found")
		return
	}
	if sourceType != "xc_api" {
		writeJSON(w, http.StatusOK, map[string]any{"vod_categories": []any{}, "series_categories": []any{}})
		return
	}

	baseURL, _ := s.cipher.DecryptString(baseEnc)
	username, _ := s.cipher.DecryptString(userEnc)
	password, _ := s.cipher.DecryptString(passEnc)

	client := ingest.NewXCClient(userAgent)
	vodCats, _ := client.FetchCategoriesByAction(r.Context(), baseURL, username, password, "get_vod_categories")
	seriesCats, _ := client.FetchCategoriesByAction(r.Context(), baseURL, username, password, "get_series_categories")

	writeJSON(w, http.StatusOK, map[string]any{
		"vod_categories":    vodCats,
		"series_categories": seriesCats,
	})
}
