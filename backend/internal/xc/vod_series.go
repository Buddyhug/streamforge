package xc

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type upstreamXCCreds struct {
	baseURL  string
	username string
	password string
}

func (s *Server) resolveUpstreamVODSource(ctx context.Context, user *xcUser) (*upstreamXCCreds, error) {
	if user.VODSourceID == nil {
		return nil, fmt.Errorf("no vod_source_id configured for user")
	}
	var baseEnc, userEnc, passEnc []byte
	err := s.pool.QueryRow(ctx, `
		SELECT base_url_enc, username_enc, password_enc
		FROM sources
		WHERE id = $1 AND source_type = 'xc_api'
	`, *user.VODSourceID).Scan(&baseEnc, &userEnc, &passEnc)
	if err != nil {
		return nil, err
	}

	baseURL, err := s.cipher.DecryptString(baseEnc)
	if err != nil {
		return nil, err
	}

	// Prefer per-user upstream credential override when present.
	var uOverrideEnc, pOverrideEnc []byte
	if err := s.pool.QueryRow(ctx, `
		SELECT username_enc, password_enc
		FROM user_source_credentials
		WHERE user_id = $1 AND source_id = $2
	`, user.ID, *user.VODSourceID).Scan(&uOverrideEnc, &pOverrideEnc); err == nil {
		userEnc = uOverrideEnc
		passEnc = pOverrideEnc
	}

	username, err := s.cipher.DecryptString(userEnc)
	if err != nil {
		return nil, err
	}
	password, err := s.cipher.DecryptString(passEnc)
	if err != nil {
		return nil, err
	}

	return &upstreamXCCreds{
		baseURL:  strings.TrimRight(baseURL, "/"),
		username: username,
		password: password,
	}, nil
}

func (s *Server) resolveVODSeriesStreamURL(ctx context.Context, user *xcUser, mediaType, itemID, ext string) (string, error) {
	creds, err := s.resolveUpstreamVODSource(ctx, user)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s/%s/%s/%s/%s.%s",
		creds.baseURL,
		mediaType,
		url.PathEscape(creds.username),
		url.PathEscape(creds.password),
		url.PathEscape(itemID),
		url.PathEscape(ext),
	), nil
}

// handleVODSeriesPassthrough proxies upstream XC VOD & Series endpoints, caches in Redis (15 min),
// and enforces per-user allowed_vod_cats / allowed_series_cats filtering.
func (s *Server) handleVODSeriesPassthrough(w http.ResponseWriter, r *http.Request, user *xcUser, action string) {
	creds, err := s.resolveUpstreamVODSource(r.Context(), user)
	if err != nil {
		writeXCJSON(w, http.StatusOK, []any{})
		return
	}

	q := url.Values{}
	q.Set("username", creds.username)
	q.Set("password", creds.password)
	q.Set("action", action)
	for _, extraParam := range []string{"category_id", "vod_id", "series_id"} {
		if val := strings.TrimSpace(r.FormValue(extraParam)); val != "" {
			q.Set(extraParam, val)
		}
	}

	cacheKey := fmt.Sprintf("xc:vod:%s:%s:%s:%s:%s",
		user.VODSourceID.String(),
		action,
		r.FormValue("category_id"),
		r.FormValue("vod_id"),
		r.FormValue("series_id"),
	)

	var raw []byte
	if s.redisClient != nil {
		raw, _ = s.redisClient.Get(r.Context(), cacheKey).Bytes()
	}

	if len(raw) == 0 {
		upstreamURL := fmt.Sprintf("%s/player_api.php?%s", creds.baseURL, q.Encode())
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, upstreamURL, nil)
		if err != nil {
			writeXCJSON(w, http.StatusOK, []any{})
			return
		}
		req.Header.Set("User-Agent", "StreamForge-XC/1.0")
		resp, err := s.httpClient.Do(req)
		if err != nil || resp.StatusCode != http.StatusOK {
			if resp != nil {
				_ = resp.Body.Close()
			}
			writeXCJSON(w, http.StatusOK, []any{})
			return
		}
		raw, err = io.ReadAll(io.LimitReader(resp.Body, 50<<20))
		_ = resp.Body.Close()
		if err != nil {
			writeXCJSON(w, http.StatusOK, []any{})
			return
		}
		if s.redisClient != nil && len(raw) > 0 {
			_ = s.redisClient.Set(r.Context(), cacheKey, raw, 15*time.Minute).Err()
		}
	}

	// Filter JSON arrays by per-user allowed_vod_cats / allowed_series_cats when configured.
	var allowedCats []string
	switch action {
	case "get_vod_categories", "get_vod_streams":
		allowedCats = user.AllowedVODCats
	case "get_series_categories", "get_series":
		allowedCats = user.AllowedSeriesCats
	}

	if len(allowedCats) > 0 {
		raw = filterByCategoryID(raw, allowedCats)
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func filterByCategoryID(raw []byte, allowed []string) []byte {
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, c := range allowed {
		allowedSet[strings.TrimSpace(c)] = struct{}{}
	}

	var items []map[string]any
	if err := json.Unmarshal(raw, &items); err != nil {
		return raw
	}
	filtered := make([]map[string]any, 0, len(items))
	for _, item := range items {
		catVal, ok := item["category_id"]
		if !ok {
			continue
		}
		catStr := fmt.Sprintf("%v", catVal)
		if _, match := allowedSet[catStr]; match {
			filtered = append(filtered, item)
		}
	}
	out, err := json.Marshal(filtered)
	if err != nil {
		return raw
	}
	return out
}
