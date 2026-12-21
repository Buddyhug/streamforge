package api

import (
	"compress/gzip"
	"context"
	"encoding/json"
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
	"github.com/streamforge/backend/internal/layout"
)

// StudioBackupSnapshot is a full portable backup of StreamForge layouts, AED profiles, and custom logo packs.
type StudioBackupSnapshot struct {
	Version   string                `json:"version"`
	CreatedAt time.Time             `json:"created_at"`
	Summary   studioBackupSummary   `json:"summary"`
	AEDs      []backupAEDProfile    `json:"aed_profiles"`
	LogoPacks []backupLogoPack      `json:"logo_packs"`
	Layouts   []layout.BackupBundle `json:"layouts"`
}

type studioBackupSummary struct {
	LayoutsCount   int `json:"layouts_count"`
	AEDCount       int `json:"aed_count"`
	LogoPacksCount int `json:"logo_packs_count"`
	ChannelsCount  int `json:"channels_count"`
}

type backupAEDProfile struct {
	Name            string  `json:"name"`
	Mode            string  `json:"mode"`
	ChannelRegex    *string `json:"channel_name_regex"`
	SportsLeagueID  *string `json:"sports_league_id"`
	DefaultDuration int     `json:"default_duration_m"`
	Timezone        string  `json:"timezone"`
	TitleTemplate   string  `json:"title_template"`
	DescTemplate    string  `json:"desc_template"`
	FallbackTitle   string  `json:"fallback_title"`
	FallbackDesc    string  `json:"fallback_desc"`
}

type backupLogoPack struct {
	Name      string            `json:"name"`
	SourceURL *string           `json:"source_url"`
	Logos     []importLogoEntry `json:"logos"`
}

type backupFileDTO struct {
	Filename  string    `json:"filename"`
	SizeBytes int64     `json:"size_bytes"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Server) backupsDir() string {
	return filepath.Join(s.exportsDir, "backups")
}

func (s *Server) buildStudioSnapshot(ctx context.Context) (*StudioBackupSnapshot, error) {
	snap := &StudioBackupSnapshot{
		Version:   "2.0",
		CreatedAt: time.Now().UTC(),
		AEDs:      make([]backupAEDProfile, 0),
		LogoPacks: make([]backupLogoPack, 0),
		Layouts:   make([]layout.BackupBundle, 0),
	}

	// 1. AED profiles
	if rows, err := s.pool.Query(ctx, `
		SELECT name, mode, channel_name_regex, sports_league_id, default_duration_m,
		       timezone, title_template, desc_template, fallback_title, fallback_desc
		FROM aed_profiles
		ORDER BY created_at ASC
	`); err == nil {
		for rows.Next() {
			var p backupAEDProfile
			if rows.Scan(
				&p.Name, &p.Mode, &p.ChannelRegex, &p.SportsLeagueID, &p.DefaultDuration,
				&p.Timezone, &p.TitleTemplate, &p.DescTemplate, &p.FallbackTitle, &p.FallbackDesc,
			) == nil {
				snap.AEDs = append(snap.AEDs, p)
			}
		}
		rows.Close()
	}

	// 2. Custom Logo Packs
	if rows, err := s.pool.Query(ctx, `
		SELECT id, name, source_url FROM custom_logo_packs ORDER BY created_at ASC
	`); err == nil {
		type pRef struct {
			id   uuid.UUID
			pack backupLogoPack
		}
		var refs []pRef
		for rows.Next() {
			var r pRef
			if rows.Scan(&r.id, &r.pack.Name, &r.pack.SourceURL) == nil {
				refs = append(refs, r)
			}
		}
		rows.Close()
		for _, r := range refs {
			lRows, lErr := s.pool.Query(ctx, `
				SELECT name, logo_url, category, country, aliases
				FROM custom_logos WHERE pack_id = $1 ORDER BY name ASC
			`, r.id)
			if lErr == nil {
				for lRows.Next() {
					var e importLogoEntry
					if lRows.Scan(&e.Name, &e.URL, &e.Category, &e.Country, &e.Aliases) == nil {
						r.pack.Logos = append(r.pack.Logos, e)
					}
				}
				lRows.Close()
			}
			snap.LogoPacks = append(snap.LogoPacks, r.pack)
		}
	}

	// 3. Layouts
	if lRows, err := s.pool.Query(ctx, `SELECT id FROM layouts ORDER BY created_at ASC`); err == nil {
		var lids []uuid.UUID
		for lRows.Next() {
			var id uuid.UUID
			if lRows.Scan(&id) == nil {
				lids = append(lids, id)
			}
		}
		lRows.Close()
		for _, lid := range lids {
			if bundle, err := s.layoutSvc.ExportBackup(ctx, lid); err == nil && bundle != nil {
				snap.Layouts = append(snap.Layouts, *bundle)
				for _, g := range bundle.Groups {
					snap.Summary.ChannelsCount += len(g.Channels)
				}
			}
		}
	}

	snap.Summary.LayoutsCount = len(snap.Layouts)
	snap.Summary.AEDCount = len(snap.AEDs)
	snap.Summary.LogoPacksCount = len(snap.LogoPacks)
	return snap, nil
}

func (s *Server) handleListBackups(w http.ResponseWriter, r *http.Request) {
	dir := s.backupsDir()
	_ = os.MkdirAll(dir, 0o755)
	entries, err := os.ReadDir(dir)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "io_error", "failed to list backups")
		return
	}

	list := make([]backupFileDTO, 0)
	for _, e := range entries {
		if e.IsDir() || (!strings.HasSuffix(e.Name(), ".json.gz") && !strings.HasSuffix(e.Name(), ".json")) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		list = append(list, backupFileDTO{
			Filename:  e.Name(),
			SizeBytes: info.Size(),
			CreatedAt: info.ModTime().UTC(),
		})
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].CreatedAt.After(list[j].CreatedAt)
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"backups": list,
		"total":   len(list),
	})
}

func (s *Server) handleCreateBackup(w http.ResponseWriter, r *http.Request) {
	snap, err := s.buildStudioSnapshot(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "backup_error", err.Error())
		return
	}

	dir := s.backupsDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, "io_error", "failed to prepare backups directory")
		return
	}

	filename := fmt.Sprintf("streamforge-backup-%s.json.gz", time.Now().UTC().Format("20060102-150405"))
	destPath := filepath.Join(dir, filename)
	f, err := os.Create(destPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "io_error", "failed to write backup file")
		return
	}
	gz := gzip.NewWriter(f)
	enc := json.NewEncoder(gz)
	enc.SetIndent("", "  ")
	if err := enc.Encode(snap); err != nil {
		_ = gz.Close()
		_ = f.Close()
		_ = os.Remove(destPath)
		writeError(w, http.StatusInternalServerError, "io_error", "failed to encode backup snapshot")
		return
	}
	_ = gz.Close()
	_ = f.Close()

	// Enforce retention of latest 20 snapshots
	s.pruneOldBackups(20)

	info, _ := os.Stat(destPath)
	var sz int64
	if info != nil {
		sz = info.Size()
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"filename":   filename,
		"size_bytes": sz,
		"created_at": snap.CreatedAt,
		"summary":    snap.Summary,
	})
}

func (s *Server) pruneOldBackups(keep int) {
	dir := s.backupsDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type fItem struct {
		name string
		mod  time.Time
	}
	var files []fItem
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json.gz") {
			continue
		}
		if info, err := e.Info(); err == nil {
			files = append(files, fItem{name: e.Name(), mod: info.ModTime()})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.After(files[j].mod) })
	for i := keep; i < len(files); i++ {
		_ = os.Remove(filepath.Join(dir, files[i].name))
	}
}

func (s *Server) handleDownloadBackup(w http.ResponseWriter, r *http.Request) {
	filename := filepath.Base(chi.URLParam(r, "filename"))
	if filename == "." || filename == "/" || strings.Contains(filename, "..") {
		writeError(w, http.StatusBadRequest, "invalid_filename", "invalid backup filename")
		return
	}
	fullPath := filepath.Join(s.backupsDir(), filename)
	if _, err := os.Stat(fullPath); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "backup file not found")
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Content-Type", "application/gzip")
	http.ServeFile(w, r, fullPath)
}

func (s *Server) handleDeleteBackup(w http.ResponseWriter, r *http.Request) {
	filename := filepath.Base(chi.URLParam(r, "filename"))
	if filename == "." || filename == "/" || strings.Contains(filename, "..") {
		writeError(w, http.StatusBadRequest, "invalid_filename", "invalid backup filename")
		return
	}
	fullPath := filepath.Join(s.backupsDir(), filename)
	if err := os.Remove(fullPath); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "backup file not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

// handleRestoreStudioBackup restores AED profiles, Custom Logo Packs, and Layouts from either
// an existing server backup filename or an uploaded .json / .json.gz snapshot file.
func (s *Server) handleRestoreStudioBackup(w http.ResponseWriter, r *http.Request) {
	var snap StudioBackupSnapshot

	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "multipart/form-data") {
		limitRequestBody(w, r, maxBackupRequestBytes)
		defer cleanupMultipartForm(r)
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			if isPayloadTooLarge(err) {
				writePayloadTooLarge(w, "backup upload request must be 128 MB or smaller")
				return
			}
			writeError(w, http.StatusBadRequest, "bad_request", "invalid multipart form")
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			writeError(w, http.StatusBadRequest, "validation_error", "file field is required")
			return
		}
		defer file.Close()

		var reader io.Reader = io.LimitReader(file, maxBackupRequestBytes+1)
		if strings.HasSuffix(strings.ToLower(header.Filename), ".gz") {
			gz, err := gzip.NewReader(reader)
			if err != nil {
				writeError(w, http.StatusBadRequest, "invalid_gzip", "failed to decompress backup archive")
				return
			}
			defer gz.Close()
			// Cap decompressed JSON size to 64 MB to prevent gzip decompression bombs.
			reader = io.LimitReader(gz, maxBackupJSONBytes+1)
		}
		if err := decodeJSONWithLimit(reader, &snap, maxBackupJSONBytes); err != nil {
			if isPayloadTooLarge(err) {
				writePayloadTooLarge(w, "backup snapshot must be 64 MB or smaller after decompression")
				return
			}
			writeError(w, http.StatusBadRequest, "invalid_json", "invalid backup snapshot JSON")
			return
		}
	} else {
		var req struct {
			Filename string                `json:"filename"`
			Snapshot *StudioBackupSnapshot `json:"snapshot"`
		}
		if err := decodeJSONWithLimit(r.Body, &req, maxBackupJSONBytes); err != nil {
			if isPayloadTooLarge(err) {
				writePayloadTooLarge(w, "backup snapshot request must be 64 MB or smaller")
				return
			}
			writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
			return
		}
		if req.Snapshot != nil {
			snap = *req.Snapshot
		} else if req.Filename != "" {
			filename := filepath.Base(req.Filename)
			f, err := os.Open(filepath.Join(s.backupsDir(), filename))
			if err != nil {
				writeError(w, http.StatusNotFound, "not_found", "backup snapshot not found")
				return
			}
			defer f.Close()
			var reader io.Reader = io.LimitReader(f, maxBackupJSONBytes+1)
			if strings.HasSuffix(strings.ToLower(filename), ".gz") {
				gz, err := gzip.NewReader(f)
				if err != nil {
					writeError(w, http.StatusBadRequest, "invalid_gzip", "corrupt backup archive")
					return
				}
				defer gz.Close()
				reader = io.LimitReader(gz, maxBackupJSONBytes+1)
			}
			if err := decodeJSONWithLimit(reader, &snap, maxBackupJSONBytes); err != nil {
				if isPayloadTooLarge(err) {
					writePayloadTooLarge(w, "backup snapshot must be 64 MB or smaller after decompression")
					return
				}
				writeError(w, http.StatusBadRequest, "invalid_json", "invalid backup snapshot JSON")
				return
			}
		} else {
			writeError(w, http.StatusBadRequest, "validation_error", "filename or snapshot is required")
			return
		}
	}

	ctx := r.Context()
	aedsRestored := 0
	packsRestored := 0
	layoutsRestored := 0
	channelsRestored := 0

	// 1. Restore AED profiles (skip duplicates by name)
	for _, p := range snap.AEDs {
		var exists bool
		_ = s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM aed_profiles WHERE name = $1)`, p.Name).Scan(&exists)
		if exists {
			continue
		}
		if _, err := s.pool.Exec(ctx, `
			INSERT INTO aed_profiles (name, mode, channel_name_regex, sports_league_id, default_duration_m,
			                          timezone, title_template, desc_template, fallback_title, fallback_desc)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		`, p.Name, p.Mode, p.ChannelRegex, p.SportsLeagueID, p.DefaultDuration,
			p.Timezone, p.TitleTemplate, p.DescTemplate, p.FallbackTitle, p.FallbackDesc); err == nil {
			aedsRestored++
		}
	}

	// 2. Restore Custom Logo Packs (skip duplicates by name)
	for _, pk := range snap.LogoPacks {
		var exists bool
		_ = s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM custom_logo_packs WHERE name = $1)`, pk.Name).Scan(&exists)
		if exists {
			continue
		}
		var packID uuid.UUID
		if err := s.pool.QueryRow(ctx, `
			INSERT INTO custom_logo_packs (name, source_url, logo_count)
			VALUES ($1, $2, $3)
			RETURNING id
		`, pk.Name, pk.SourceURL, len(pk.Logos)).Scan(&packID); err == nil {
			for _, e := range pk.Logos {
				_, _ = s.pool.Exec(ctx, `
					INSERT INTO custom_logos (pack_id, name, normalized_name, category, country, logo_url, aliases)
					VALUES ($1, $2, $3, $4, $5, $6, $7)
				`, packID, e.Name, normalizeForLogoMatch(e.Name), e.Category, e.Country, e.URL, e.Aliases)
			}
			packsRestored++
		}
	}

	// 3. Restore Layouts (append " (Restored)" if a layout with the same name already exists)
	for _, b := range snap.Layouts {
		var exists bool
		_ = s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM layouts WHERE name = $1)`, b.Name).Scan(&exists)
		if exists {
			b.Name = b.Name + " (Restored)"
		}
		if _, chCount, err := s.layoutSvc.RestoreBackup(ctx, b); err == nil {
			layoutsRestored++
			channelsRestored += chCount
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"aeds_restored":       aedsRestored,
		"logo_packs_restored": packsRestored,
		"layouts_restored":    layoutsRestored,
		"channels_restored":   channelsRestored,
	})
}
