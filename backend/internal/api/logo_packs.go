package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type customLogoPackDTO struct {
	ID             uuid.UUID `json:"id"`
	Name           string    `json:"name"`
	SourceURL      *string   `json:"source_url"`
	LogoCount      int       `json:"logo_count"`
	LastImportedAt time.Time `json:"last_imported_at"`
	CreatedAt      time.Time `json:"created_at"`
}

type importLogoEntry struct {
	Name     string   `json:"name"`
	URL      string   `json:"url"`
	LogoURL  string   `json:"logo_url"`
	Category string   `json:"category"`
	Country  string   `json:"country"`
	Aliases  []string `json:"aliases"`
}

func (s *Server) loadCustomLogos(ctx context.Context) []LogoCatalogEntry {
	rows, err := s.pool.Query(ctx, `
		SELECT cl.id, cl.name, cl.category, cl.country, cl.logo_url, cl.aliases
		FROM custom_logos cl
		JOIN custom_logo_packs cp ON cp.id = cl.pack_id
		ORDER BY cp.created_at DESC, cl.name ASC
		LIMIT 5000
	`)
	if err != nil {
		return nil
	}
	defer rows.Close()

	out := make([]LogoCatalogEntry, 0)
	for rows.Next() {
		var id uuid.UUID
		var e LogoCatalogEntry
		if rows.Scan(&id, &e.Name, &e.Category, &e.Country, &e.URL, &e.Aliases) == nil {
			e.ID = "custom-" + id.String()
			out = append(out, e)
		}
	}
	return out
}

func (s *Server) handleListLogoPacks(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `
		SELECT id, name, source_url, logo_count, last_imported_at, created_at
		FROM custom_logo_packs
		ORDER BY created_at DESC
	`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to list logo packs")
		return
	}
	defer rows.Close()

	packs := make([]customLogoPackDTO, 0)
	for rows.Next() {
		var p customLogoPackDTO
		if rows.Scan(&p.ID, &p.Name, &p.SourceURL, &p.LogoCount, &p.LastImportedAt, &p.CreatedAt) == nil {
			packs = append(packs, p)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"packs": packs})
}

// handleImportLogoPack imports a custom logo pack from a remote JSON / text URL list
// or directly from inline JSON entries / newline-separated image URLs.
func (s *Server) handleImportLogoPack(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name       string            `json:"name"`
		SourceURL  string            `json:"source_url"`
		RawContent string            `json:"raw_content"`
		Category   string            `json:"category"`
		Country    string            `json:"country"`
		Entries    []importLogoEntry `json:"entries"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}

	req.Name = strings.TrimSpace(req.Name)
	req.SourceURL = strings.TrimSpace(req.SourceURL)
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "pack name is required")
		return
	}
	defaultCat := strings.TrimSpace(req.Category)
	if defaultCat == "" {
		defaultCat = "Custom Pack"
	}
	defaultCountry := strings.TrimSpace(req.Country)
	if defaultCountry == "" {
		defaultCountry = "INTL"
	}

	entries := req.Entries
	if len(entries) == 0 && req.SourceURL != "" {
		if _, err := validateExternalURL(req.SourceURL, s.allowPrivateProxy); err != nil {
			if err == errBlockedPrivateHost {
				writeError(w, http.StatusForbidden, "forbidden_host", "private network hosts are not allowed")
				return
			}
			writeError(w, http.StatusBadRequest, "validation_error", "source_url must be a valid http(s) URL")
			return
		}
		client := s.logoProxyClient
		if client == nil {
			client = newSSRFSafeHTTPClient(20*time.Second, s.allowPrivateProxy)
		}
		httpReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, req.SourceURL, nil)
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_url", "invalid source_url")
			return
		}
		httpReq.Header.Set("User-Agent", "StreamForge-LogoPack/1.0")
		resp, err := client.Do(httpReq)
		if err != nil {
			writeError(w, http.StatusBadGateway, "fetch_failed", "failed to fetch logo pack URL: "+err.Error())
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			writeError(w, http.StatusBadGateway, "fetch_failed", fmt.Sprintf("logo pack URL returned HTTP %d", resp.StatusCode))
			return
		}
		rawBytes, err := readAtMost(resp.Body, 10<<20)
		if err != nil {
			if isPayloadTooLarge(err) {
				writeError(w, http.StatusBadGateway, "response_too_large", "logo pack response exceeded the 10 MB limit")
				return
			}
			writeError(w, http.StatusBadGateway, "read_failed", "failed to read logo pack body")
			return
		}
		entries = parseLogoPackPayload(rawBytes, defaultCat, defaultCountry)
	} else if len(entries) == 0 && strings.TrimSpace(req.RawContent) != "" {
		entries = parseLogoPackPayload([]byte(req.RawContent), defaultCat, defaultCountry)
	}

	// Sanitize and deduplicate entries
	clean := make([]importLogoEntry, 0, len(entries))
	seen := make(map[string]struct{})
	for _, e := range entries {
		u := strings.TrimSpace(e.URL)
		if u == "" {
			u = strings.TrimSpace(e.LogoURL)
		}
		if u == "" {
			continue
		}
		name := strings.TrimSpace(e.Name)
		if name == "" {
			name = inferLogoNameFromURL(u)
		}
		if name == "" {
			continue
		}
		key := strings.ToLower(name) + "|" + u
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		cat := strings.TrimSpace(e.Category)
		if cat == "" {
			cat = defaultCat
		}
		ctry := strings.TrimSpace(e.Country)
		if ctry == "" {
			ctry = defaultCountry
		}
		norm := normalizeForLogoMatch(name)
		aliasSet := map[string]struct{}{}
		if norm != "" {
			aliasSet[norm] = struct{}{}
		}
		aliasSet[strings.ToLower(name)] = struct{}{}
		for _, a := range e.Aliases {
			if la := strings.ToLower(strings.TrimSpace(a)); la != "" {
				aliasSet[la] = struct{}{}
			}
		}
		aliases := make([]string, 0, len(aliasSet))
		for a := range aliasSet {
			aliases = append(aliases, a)
		}
		clean = append(clean, importLogoEntry{
			Name:     name,
			URL:      u,
			Category: cat,
			Country:  ctry,
			Aliases:  aliases,
		})
	}

	if len(clean) == 0 {
		writeError(w, http.StatusBadRequest, "empty_pack", "no valid logo entries found in pack (expected JSON array or newline-separated image URLs)")
		return
	}

	tx, err := s.pool.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to start transaction")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	var srcURLPtr *string
	if req.SourceURL != "" {
		srcURLPtr = &req.SourceURL
	}

	var pack customLogoPackDTO
	err = tx.QueryRow(r.Context(), `
		INSERT INTO custom_logo_packs (name, source_url, logo_count)
		VALUES ($1, $2, $3)
		RETURNING id, name, source_url, logo_count, last_imported_at, created_at
	`, req.Name, srcURLPtr, len(clean)).Scan(
		&pack.ID, &pack.Name, &pack.SourceURL, &pack.LogoCount, &pack.LastImportedAt, &pack.CreatedAt,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to create logo pack")
		return
	}

	for _, e := range clean {
		norm := normalizeForLogoMatch(e.Name)
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO custom_logos (pack_id, name, normalized_name, category, country, logo_url, aliases)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
		`, pack.ID, e.Name, norm, e.Category, e.Country, e.URL, e.Aliases); err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", "failed to insert logo entry")
			return
		}
	}

	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to commit logo pack")
		return
	}

	writeJSON(w, http.StatusCreated, pack)
}

func (s *Server) handleDeleteLogoPack(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid logo pack id")
		return
	}
	if _, err := s.pool.Exec(r.Context(), `DELETE FROM custom_logo_packs WHERE id = $1`, id); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to delete logo pack")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func parseLogoPackPayload(raw []byte, defaultCat, defaultCountry string) []importLogoEntry {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil
	}

	// Format 1: JSON array of {name, url, ...}
	if strings.HasPrefix(trimmed, "[") {
		var arr []importLogoEntry
		if json.Unmarshal(raw, &arr) == nil && len(arr) > 0 {
			return arr
		}
		// Array of plain URL strings
		var strArr []string
		if json.Unmarshal(raw, &strArr) == nil && len(strArr) > 0 {
			out := make([]importLogoEntry, 0, len(strArr))
			for _, u := range strArr {
				out = append(out, importLogoEntry{
					Name:     inferLogoNameFromURL(u),
					URL:      u,
					Category: defaultCat,
					Country:  defaultCountry,
				})
			}
			return out
		}
	}

	// Format 2: JSON object {"logos": [...]} or {"Channel Name": "https://..."}
	if strings.HasPrefix(trimmed, "{") {
		var wrapped struct {
			Logos []importLogoEntry `json:"logos"`
		}
		if json.Unmarshal(raw, &wrapped) == nil && len(wrapped.Logos) > 0 {
			return wrapped.Logos
		}
		var kv map[string]string
		if json.Unmarshal(raw, &kv) == nil && len(kv) > 0 {
			out := make([]importLogoEntry, 0, len(kv))
			for k, v := range kv {
				if strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://") || strings.HasPrefix(v, "/") {
					out = append(out, importLogoEntry{
						Name:     k,
						URL:      v,
						Category: defaultCat,
						Country:  defaultCountry,
					})
				}
			}
			return out
		}
	}

	// Format 3: Newline-separated list of URLs or "Channel Name,https://..."
	out := make([]importLogoEntry, 0)
	for _, line := range strings.Split(trimmed, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if idx := strings.Index(line, ",http"); idx > 0 {
			out = append(out, importLogoEntry{
				Name:     strings.TrimSpace(line[:idx]),
				URL:      strings.TrimSpace(line[idx+1:]),
				Category: defaultCat,
				Country:  defaultCountry,
			})
			continue
		}
		if strings.HasPrefix(line, "http://") || strings.HasPrefix(line, "https://") {
			out = append(out, importLogoEntry{
				Name:     inferLogoNameFromURL(line),
				URL:      line,
				Category: defaultCat,
				Country:  defaultCountry,
			})
		}
	}
	return out
}

func inferLogoNameFromURL(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	base := rawURL
	if err == nil && parsed.Path != "" {
		base = path.Base(parsed.Path)
	}
	if dot := strings.LastIndex(base, "."); dot > 0 {
		base = base[:dot]
	}
	base = strings.NewReplacer("-", " ", "_", " ", "%20", " ").Replace(base)
	return strings.TrimSpace(base)
}
