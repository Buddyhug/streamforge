package api

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

const (
	maxLogoBytes      = 5 << 20 // 5 MB
	maxLogoCacheFiles = 2000
)

var allowedLogoExts = map[string]bool{
	".png":  true,
	".jpg":  true,
	".jpeg": true,
	".webp": true,
	".svg":  true,
	".gif":  true,
}

func (s *Server) handleUploadLogo(w http.ResponseWriter, r *http.Request) {
	limitRequestBody(w, r, maxLogoRequestBytes)
	defer cleanupMultipartForm(r)
	if err := r.ParseMultipartForm(maxLogoBytes + (1 << 20)); err != nil {
		if isPayloadTooLarge(err) {
			writePayloadTooLarge(w, "logo upload request must be 8 MB or smaller")
			return
		}
		writeError(w, http.StatusBadRequest, "bad_request", "expected multipart form with file")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", "file field is required")
		return
	}
	defer file.Close()

	ext := strings.ToLower(filepath.Ext(header.Filename))
	if !allowedLogoExts[ext] {
		writeError(w, http.StatusBadRequest, "validation_error", "supported logo formats: png, jpg, jpeg, webp, svg, gif")
		return
	}

	uploadDir := filepath.Join(s.logosDir, "uploads")
	if err := os.MkdirAll(uploadDir, 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, "io_error", "failed to prepare logos directory")
		return
	}

	filename := uuid.New().String() + ext
	destPath := filepath.Join(uploadDir, filename)
	dst, err := os.Create(destPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "io_error", "failed to create logo file")
		return
	}
	n, err := io.Copy(dst, io.LimitReader(file, maxLogoBytes+1))
	_ = dst.Close()
	if err != nil || n > maxLogoBytes {
		_ = os.Remove(destPath)
		writeError(w, http.StatusRequestEntityTooLarge, "file_too_large", "logo must be 5 MB or smaller")
		return
	}

	logoURL := fmt.Sprintf("/api/v1/logos/uploads/%s", filename)
	writeJSON(w, http.StatusCreated, map[string]any{
		"filename": filename,
		"url":      logoURL,
	})
}

func (s *Server) handleServeUploadedLogo(w http.ResponseWriter, r *http.Request) {
	filename := filepath.Base(chi.URLParam(r, "filename"))
	if filename == "." || filename == "/" || strings.Contains(filename, "..") {
		writeError(w, http.StatusBadRequest, "invalid_filename", "invalid logo filename")
		return
	}
	fullPath := filepath.Join(s.logosDir, "uploads", filename)
	// Sandbox served logos (especially SVG) so uploaded files can never execute scripts on our origin.
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeFile(w, r, fullPath)
}

// handleProxyLogo fetches & caches remote third-party channel logos on disk so broken or slow
// external logo hosts don't break IPTV client UIs. Enforces SSRF protection, known-logo allowlisting,
// SVG sandboxing, and disk cache quota.
func (s *Server) handleProxyLogo(w http.ResponseWriter, r *http.Request) {
	rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
	if rawURL == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "url query parameter is required")
		return
	}
	if _, err := validateExternalURL(rawURL, s.allowPrivateProxy); err != nil {
		if err == errBlockedPrivateHost {
			writeError(w, http.StatusForbidden, "forbidden_host", "private network hosts are not allowed")
		} else {
			writeError(w, http.StatusBadRequest, "validation_error", "url must be a valid http(s) URL")
		}
		return
	}

	// Prevent arbitrary open-proxy abuse by only proxying logo URLs registered in StreamForge's DB
	// (provider channels, layout channels, custom logo packs, EPG channels, or cached media metadata).
	if !s.allowPrivateProxy {
		var known bool
		_ = s.pool.QueryRow(r.Context(), `
			SELECT (
				EXISTS(SELECT 1 FROM layout_channels WHERE custom_logo_url = $1 LIMIT 1)
				OR EXISTS(SELECT 1 FROM provider_channels WHERE tvg_logo = $1 LIMIT 1)
				OR EXISTS(SELECT 1 FROM custom_logos WHERE logo_url = $1 LIMIT 1)
				OR EXISTS(SELECT 1 FROM epg_channels WHERE icon_url = $1 LIMIT 1)
				OR EXISTS(SELECT 1 FROM media_metadata WHERE poster_url = $1 OR backdrop_url = $1 LIMIT 1)
			)
		`, rawURL).Scan(&known)
		if !known {
			writeError(w, http.StatusForbidden, "unregistered_logo", "logo proxy only serves URLs referenced by configured channels, EPGs, or logo packs")
			return
		}
	}

	cacheDir := filepath.Join(s.logosDir, "cache")
	_ = os.MkdirAll(cacheDir, 0o755)
	sum := sha256.Sum256([]byte(rawURL))
	cacheKey := hex.EncodeToString(sum[:])
	cachePath := filepath.Join(cacheDir, cacheKey)

	if info, err := os.Stat(cachePath); err == nil && time.Since(info.ModTime()) < 7*24*time.Hour {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		http.ServeFile(w, r, cachePath)
		return
	}

	client := s.logoProxyClient
	if client == nil {
		client = newSSRFSafeHTTPClient(15*time.Second, s.allowPrivateProxy)
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, rawURL, nil)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid remote logo URL")
		return
	}
	req.Header.Set("User-Agent", "StreamForge-LogoCache/1.0")
	resp, err := client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			_ = resp.Body.Close()
		}
		writeError(w, http.StatusBadGateway, "upstream_logo_error", "failed to fetch upstream logo")
		return
	}
	defer resp.Body.Close()

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if ct != "" && !strings.HasPrefix(ct, "image/") && !strings.Contains(ct, "octet-stream") {
		writeError(w, http.StatusUnsupportedMediaType, "invalid_media_type", "upstream URL did not return an image")
		return
	}

	tmpPath := cachePath + ".tmp"
	f, err := os.Create(tmpPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "io_error", "failed to write logo cache")
		return
	}
	n, err := io.Copy(f, io.LimitReader(resp.Body, maxLogoBytes+1))
	_ = f.Close()
	if err != nil || n > maxLogoBytes {
		_ = os.Remove(tmpPath)
		writeError(w, http.StatusBadGateway, "logo_too_large", "upstream logo exceeded size limit")
		return
	}
	_ = os.Rename(tmpPath, cachePath)
	pruneLogoCacheDir(cacheDir, maxLogoCacheFiles)

	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeFile(w, r, cachePath)
}

func pruneLogoCacheDir(dir string, maxFiles int) {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= maxFiles {
		return
	}
	type item struct {
		name string
		mod  time.Time
	}
	files := make([]item, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if info, err := e.Info(); err == nil {
			files = append(files, item{name: e.Name(), mod: info.ModTime()})
		}
	}
	if len(files) <= maxFiles {
		return
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.Before(files[j].mod) })
	toRemove := len(files) - maxFiles
	for i := 0; i < toRemove; i++ {
		_ = os.Remove(filepath.Join(dir, files[i].name))
	}
}
