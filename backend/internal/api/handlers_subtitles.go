package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/subtitles"
)

func (s *Server) handleGetSubtitleSettings(w http.ResponseWriter, r *http.Request) {
	if s.subtitlesSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "subtitle service unavailable")
		return
	}
	dto, err := s.subtitlesSvc.GetSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, dto)
}

func (s *Server) handleUpdateSubtitleSettings(w http.ResponseWriter, r *http.Request) {
	if s.subtitlesSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "subtitle service unavailable")
		return
	}
	var req subtitles.UpdateSettingsInput
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	dto, err := s.subtitlesSvc.UpdateSettings(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, dto)
}

func (s *Server) handleListSubtitles(w http.ResponseWriter, r *http.Request) {
	if s.subtitlesSvc == nil {
		writeJSON(w, http.StatusOK, map[string]any{"subtitles": []any{}})
		return
	}
	list, err := s.subtitlesSvc.ListSubtitles(
		r.Context(),
		r.URL.Query().Get("media_type"),
		r.URL.Query().Get("external_media_id"),
		r.URL.Query().Get("q"),
		r.URL.Query().Get("lang"),
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to list subtitles")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"subtitles": list})
}

func (s *Server) handleSearchSubtitles(w http.ResponseWriter, r *http.Request) {
	if s.subtitlesSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "subtitle service unavailable")
		return
	}
	var req subtitles.SearchRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	provider, parsed, hits, err := s.subtitlesSvc.SearchExternal(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "search_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"provider": provider,
		"parsed":   parsed,
		"results":  hits,
		"total":    len(hits),
	})
}

func (s *Server) handleAttachSubtitle(w http.ResponseWriter, r *http.Request) {
	if s.subtitlesSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "subtitle service unavailable")
		return
	}
	var req subtitles.AttachExternalRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	dto, err := s.subtitlesSvc.DownloadAndAttach(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadGateway, "attach_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, dto)
}

func (s *Server) handleUploadSubtitle(w http.ResponseWriter, r *http.Request) {
	if s.subtitlesSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "subtitle service unavailable")
		return
	}
	limitRequestBody(w, r, maxSubtitleRequestBytes)
	defer cleanupMultipartForm(r)
	if err := r.ParseMultipartForm(maxSubtitleBytes + (1 << 20)); err != nil {
		if isPayloadTooLarge(err) {
			writePayloadTooLarge(w, "subtitle upload request must be 8 MB or smaller")
			return
		}
		writeError(w, http.StatusBadRequest, "bad_request", "expected multipart form with subtitle file")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", "file field (.srt or .vtt) is required")
		return
	}
	defer file.Close()

	ext := strings.ToLower(filepath.Ext(header.Filename))
	if ext != ".srt" && ext != ".vtt" {
		writeError(w, http.StatusBadRequest, "validation_error", "subtitle file must use .srt or .vtt extension")
		return
	}

	rawBytes, err := readAtMost(file, maxSubtitleBytes)
	if err != nil {
		if isPayloadTooLarge(err) {
			writePayloadTooLarge(w, "subtitle file must be 5 MB or smaller")
			return
		}
		writeError(w, http.StatusBadRequest, "io_error", "failed to read subtitle file")
		return
	}

	mediaType := strings.TrimSpace(r.FormValue("media_type"))
	if mediaType == "" {
		mediaType = "movie"
	}
	mediaTitle := strings.TrimSpace(r.FormValue("media_title"))
	externalID := strings.TrimSpace(r.FormValue("external_media_id"))
	if externalID == "" && mediaTitle != "" {
		externalID = strings.ToLower(strings.ReplaceAll(mediaTitle, " ", "-"))
	}
	lang := strings.TrimSpace(r.FormValue("language"))
	if lang == "" {
		lang = "en"
	}
	var sourceID *uuid.UUID
	if sidStr := strings.TrimSpace(r.FormValue("source_id")); sidStr != "" {
		if parsed, pErr := uuid.Parse(sidStr); pErr == nil {
			sourceID = &parsed
		}
	}

	dto, err := s.subtitlesSvc.SaveSubtitleText(r.Context(), subtitles.SaveSubtitleInput{
		SourceID:        sourceID,
		MediaType:       mediaType,
		ExternalMediaID: externalID,
		MediaTitle:      mediaTitle,
		Language:        lang,
		Provider:        "upload",
		RawText:         string(rawBytes),
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, dto)
}

func (s *Server) handleTranslateSubtitle(w http.ResponseWriter, r *http.Request) {
	if s.subtitlesSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "subtitle service unavailable")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid subtitle id")
		return
	}
	var req struct {
		TargetLanguage     string `json:"target_language"`
		TargetLanguageName string `json:"target_language_name"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	dto, err := s.subtitlesSvc.TranslateSubtitle(r.Context(), id, req.TargetLanguage, req.TargetLanguageName)
	if err != nil {
		writeError(w, http.StatusBadGateway, "translate_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, dto)
}

func (s *Server) handleDeleteSubtitle(w http.ResponseWriter, r *http.Request) {
	if s.subtitlesSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "subtitle service unavailable")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid subtitle id")
		return
	}
	if err := s.subtitlesSvc.DeleteSubtitle(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to delete subtitle")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

// Public subtitle serving endpoints (used by HTML5 <track>, hls.js, VLC, Apple TV, Kodi)
func (s *Server) handleServeSubtitleVTT(w http.ResponseWriter, r *http.Request) {
	if s.subtitlesSvc == nil {
		http.NotFound(w, r)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	vttPath, _, _, _, err := s.subtitlesSvc.GetFilePaths(r.Context(), id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	http.ServeFile(w, r, vttPath)
}

func (s *Server) handleServeSubtitleSRT(w http.ResponseWriter, r *http.Request) {
	if s.subtitlesSvc == nil {
		http.NotFound(w, r)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_, srtPath, title, lang, err := s.subtitlesSvc.GetFilePaths(r.Context(), id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	safeName := strings.ReplaceAll(strings.TrimSpace(title), `"`, "")
	if safeName == "" {
		safeName = id.String()
	}
	w.Header().Set("Content-Type", "application/x-subrip; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.%s.srt"`, safeName, lang))
	w.Header().Set("Access-Control-Allow-Origin", "*")
	http.ServeFile(w, r, srtPath)
}

func (s *Server) handleServeSubtitleHLS(w http.ResponseWriter, r *http.Request) {
	if s.subtitlesSvc == nil {
		http.NotFound(w, r)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if _, _, _, _, err := s.subtitlesSvc.GetFilePaths(r.Context(), id); err != nil {
		http.NotFound(w, r)
		return
	}
	vttURL := fmt.Sprintf("/api/v1/subtitles/%s/file.vtt", id.String())
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl; charset=utf-8")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	_, _ = io.WriteString(w, subtitles.GenerateHLSWebVTTPlaylist(vttURL))
}

// ============================================================================
// UPSTREAM XC VOD MOVIES BROWSER & SIGNED PREVIEW WITH ATTACHED SUBTITLES
// ============================================================================

type vodMovieItemDTO struct {
	StreamID     string                  `json:"stream_id"`
	Name         string                  `json:"name"`
	CategoryID   string                  `json:"category_id"`
	StreamIcon   string                  `json:"stream_icon"`
	Rating       string                  `json:"rating"`
	ContainerExt string                  `json:"container_extension"`
	Parsed       subtitles.ParsedMedia   `json:"parsed"`
	Subtitles    []subtitles.SubtitleDTO `json:"subtitles"`
}

func (s *Server) handleListSourceVOD(w http.ResponseWriter, r *http.Request) {
	sourceID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid source id")
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	catFilter := strings.TrimSpace(r.URL.Query().Get("category_id"))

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
		writeJSON(w, http.StatusOK, map[string]any{"movies": []any{}, "total": 0})
		return
	}

	baseURL, _ := s.cipher.DecryptString(baseEnc)
	username, _ := s.cipher.DecryptString(userEnc)
	password, _ := s.cipher.DecryptString(passEnc)

	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	for _, suffix := range []string{"/player_api.php", "/panel_api.php", "/get.php"} {
		if strings.HasSuffix(strings.ToLower(base), suffix) {
			base = base[:len(base)-len(suffix)]
			break
		}
	}

	qs := url.Values{}
	qs.Set("username", username)
	qs.Set("password", password)
	qs.Set("action", "get_vod_streams")
	if catFilter != "" {
		qs.Set("category_id", catFilter)
	}
	client := &http.Client{Timeout: 20 * time.Second}
	httpReq, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, base+"/player_api.php?"+qs.Encode(), nil)
	httpReq.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(httpReq)
	if err != nil {
		writeError(w, http.StatusBadGateway, "upstream_error", "failed to fetch upstream VOD catalog")
		return
	}
	defer resp.Body.Close()

	var rawMovies []struct {
		StreamID     json.RawMessage `json:"stream_id"`
		Name         string          `json:"name"`
		CategoryID   json.RawMessage `json:"category_id"`
		StreamIcon   string          `json:"stream_icon"`
		Rating       json.RawMessage `json:"rating"`
		ContainerExt string          `json:"container_extension"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 25<<20)).Decode(&rawMovies); err != nil {
		writeError(w, http.StatusBadGateway, "decode_error", "upstream VOD catalog was not valid JSON")
		return
	}

	// Preload attached movie subtitles indexed by external_media_id
	subsByID := make(map[string][]subtitles.SubtitleDTO)
	if s.subtitlesSvc != nil {
		if existing, lErr := s.subtitlesSvc.ListSubtitles(r.Context(), "movie", "", "", ""); lErr == nil {
			for _, sub := range existing {
				subsByID[sub.ExternalMediaID] = append(subsByID[sub.ExternalMediaID], sub)
			}
		}
	}

	out := make([]vodMovieItemDTO, 0, 100)
	for _, rm := range rawMovies {
		if q != "" && !strings.Contains(strings.ToLower(rm.Name), q) {
			continue
		}
		sid := strings.Trim(string(rm.StreamID), `" `)
		cid := strings.Trim(string(rm.CategoryID), `" `)
		rating := strings.Trim(string(rm.Rating), `" `)
		ext := strings.TrimSpace(rm.ContainerExt)
		if ext == "" {
			ext = "mp4"
		}
		attached := subsByID[sid]
		if attached == nil {
			attached = []subtitles.SubtitleDTO{}
		}
		out = append(out, vodMovieItemDTO{
			StreamID:     sid,
			Name:         rm.Name,
			CategoryID:   cid,
			StreamIcon:   rm.StreamIcon,
			Rating:       rating,
			ContainerExt: ext,
			Parsed:       subtitles.ParseMediaTitle(rm.Name),
			Subtitles:    attached,
		})
		if len(out) >= 120 {
			break
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"movies": out,
		"total":  len(out),
	})
}

func (s *Server) handlePreviewSourceVOD(w http.ResponseWriter, r *http.Request) {
	sourceID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid source id")
		return
	}
	vodID := strings.TrimSpace(chi.URLParam(r, "vodId"))
	ext := strings.TrimSpace(r.URL.Query().Get("ext"))
	if ext == "" {
		ext = "mp4"
	}

	var baseEnc, userEnc, passEnc []byte
	err = s.pool.QueryRow(r.Context(), `
		SELECT base_url_enc, username_enc, password_enc
		FROM sources WHERE id = $1 AND source_type = 'xc_api'
	`, sourceID).Scan(&baseEnc, &userEnc, &passEnc)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "XC source not found")
		return
	}
	baseURL, _ := s.cipher.DecryptString(baseEnc)
	username, _ := s.cipher.DecryptString(userEnc)
	password, _ := s.cipher.DecryptString(passEnc)

	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	for _, suffix := range []string{"/player_api.php", "/panel_api.php", "/get.php"} {
		if strings.HasSuffix(strings.ToLower(base), suffix) {
			base = base[:len(base)-len(suffix)]
			break
		}
	}

	upstreamURL := fmt.Sprintf("%s/movie/%s/%s/%s.%s", base, url.PathEscape(username), url.PathEscape(password), url.PathEscape(vodID), url.PathEscape(ext))
	proxyURL, err := s.signStreamProxyURLWithMedia(upstreamURL, "movie", vodID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "crypto_error", "failed to sign VOD preview url")
		return
	}

	var attached []subtitles.SubtitleDTO
	if s.subtitlesSvc != nil {
		attached, _ = s.subtitlesSvc.ListSubtitles(r.Context(), "movie", vodID, "", "")
	}
	if attached == nil {
		attached = []subtitles.SubtitleDTO{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"stream_url": proxyURL,
		"is_hls":     strings.EqualFold(ext, "m3u8"),
		"subtitles":  attached,
	})
}

// suppress unused import if strconv isn't referenced elsewhere
var _ = strconv.Itoa
