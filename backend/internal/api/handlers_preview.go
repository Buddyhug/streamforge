package api

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/notify"
)

type signedProxyPayload struct {
	URL       string `json:"u"`
	ExpiresAt int64  `json:"e"`
	MediaType string `json:"mt,omitempty"`
	MediaID   string `json:"mi,omitempty"`
}

func (s *Server) signStreamProxyURL(rawURL string) (string, error) {
	return s.signStreamProxyURLWithMedia(rawURL, "", "")
}

func (s *Server) signStreamProxyURLWithMedia(rawURL, mediaType, mediaID string) (string, error) {
	payload, _ := json.Marshal(signedProxyPayload{
		URL:       rawURL,
		ExpiresAt: time.Now().UTC().Add(4 * time.Hour).Unix(),
		MediaType: mediaType,
		MediaID:   mediaID,
	})
	enc, err := s.cipher.Encrypt(payload)
	if err != nil {
		return "", err
	}
	return "/api/v1/stream/proxy?sig=" + url.QueryEscape(base64.RawURLEncoding.EncodeToString(enc)), nil
}

func (s *Server) verifyStreamProxyPayload(sig string) (signedProxyPayload, error) {
	rawEnc, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil {
		return signedProxyPayload{}, fmt.Errorf("malformed signature")
	}
	plain, err := s.cipher.Decrypt(rawEnc)
	if err != nil {
		return signedProxyPayload{}, fmt.Errorf("invalid signature")
	}
	var p signedProxyPayload
	if err := json.Unmarshal(plain, &p); err != nil {
		return signedProxyPayload{}, fmt.Errorf("invalid payload")
	}
	if time.Now().UTC().Unix() > p.ExpiresAt {
		return signedProxyPayload{}, fmt.Errorf("preview signature expired")
	}
	return p, nil
}

// handlePreviewLayoutChannel returns a short-lived signed proxy URL so the browser's hls.js player
// can preview any channel without ever exposing upstream provider credentials to the client.
func (s *Server) handlePreviewLayoutChannel(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	channelID, err := uuid.Parse(chi.URLParam(r, "channelId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid channel id")
		return
	}

	var customName string
	var urlEnc []byte
	err = s.pool.QueryRow(r.Context(), `
		SELECT lc.custom_name, pc.stream_url_enc
		FROM layout_channels lc
		JOIN provider_channels pc ON pc.id = lc.provider_channel_id
		WHERE lc.layout_id = $1 AND lc.id = $2
	`, layoutID, channelID).Scan(&customName, &urlEnc)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "channel not found")
		return
	}

	upstreamURL, err := s.cipher.DecryptString(urlEnc)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "crypto_error", "failed to decrypt stream url")
		return
	}

	proxyURL, err := s.signStreamProxyURL(upstreamURL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "crypto_error", "failed to sign preview url")
		return
	}

	isHLS := strings.Contains(strings.ToLower(upstreamURL), ".m3u8")
	writeJSON(w, http.StatusOK, map[string]any{
		"channel_name": customName,
		"stream_url":   proxyURL,
		"is_hls":       isHLS,
	})
}

// handleCatchupLayoutChannel builds a signed timeshift/catch-up playback proxy URL for a past programme
// using either M3U catchup-source templates or Xtream Codes /timeshift/ endpoints.
func (s *Server) handleCatchupLayoutChannel(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	channelID, err := uuid.Parse(chi.URLParam(r, "channelId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid channel id")
		return
	}

	startStr := strings.TrimSpace(r.URL.Query().Get("start"))
	if startStr == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "start RFC3339 timestamp is required")
		return
	}
	startTime, err := time.Parse(time.RFC3339, startStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", "start must be valid RFC3339 timestamp")
		return
	}
	startTime = startTime.UTC()

	durationMin := 60
	if dStr := strings.TrimSpace(r.URL.Query().Get("duration_min")); dStr != "" {
		if parsed, parseErr := strconv.Atoi(dStr); parseErr == nil && parsed > 0 && parsed <= 720 {
			durationMin = parsed
		}
	}

	var (
		customName  string
		externalID  string
		urlEnc      []byte
		catchupRaw  []byte
		sourceType  string
		srcBaseEnc  []byte
		srcUserEnc  []byte
		srcPassEnc  []byte
	)
	err = s.pool.QueryRow(r.Context(), `
		SELECT
			lc.custom_name, pc.external_id, pc.stream_url_enc, COALESCE(pc.catchup_attrs, '{}'::jsonb),
			src.source_type, src.base_url_enc, src.username_enc, src.password_enc
		FROM layout_channels lc
		JOIN provider_channels pc ON pc.id = lc.provider_channel_id
		JOIN sources src ON src.id = pc.source_id
		WHERE lc.layout_id = $1 AND lc.id = $2
	`, layoutID, channelID).Scan(
		&customName, &externalID, &urlEnc, &catchupRaw,
		&sourceType, &srcBaseEnc, &srcUserEnc, &srcPassEnc,
	)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "channel not found")
		return
	}

	upstreamLiveURL, err := s.cipher.DecryptString(urlEnc)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "crypto_error", "failed to decrypt stream url")
		return
	}

	var catchupAttrs map[string]string
	if len(catchupRaw) > 0 {
		_ = json.Unmarshal(catchupRaw, &catchupAttrs)
	}

	catchupURL := ""
	if tmpl := strings.TrimSpace(catchupAttrs["catchup-source"]); tmpl != "" {
		catchupURL = renderCatchupTemplate(tmpl, upstreamLiveURL, startTime, durationMin)
	} else if sourceType == "xc_api" && len(srcUserEnc) > 0 && len(srcPassEnc) > 0 {
		base, _ := s.cipher.DecryptString(srcBaseEnc)
		u, _ := s.cipher.DecryptString(srcUserEnc)
		p, _ := s.cipher.DecryptString(srcPassEnc)
		base = strings.TrimRight(strings.TrimSpace(base), "/")
		for _, suffix := range []string{"/player_api.php", "/panel_api.php", "/get.php"} {
			if strings.HasSuffix(strings.ToLower(base), suffix) {
				base = base[:len(base)-len(suffix)]
				break
			}
		}
		// Standard Xtream Codes timeshift archive path: /timeshift/{user}/{pass}/{duration_min}/{YYYY-MM-DD:HH-mm}/{stream_id}.m3u8
		catchupURL = fmt.Sprintf(
			"%s/timeshift/%s/%s/%d/%s/%s.m3u8",
			base,
			url.PathEscape(u),
			url.PathEscape(p),
			durationMin,
			startTime.Format("2006-01-02:15-04"),
			url.PathEscape(externalID),
		)
	} else {
		// Append standard shift/utc catchup parameters for M3U providers
		sep := "?"
		if strings.Contains(upstreamLiveURL, "?") {
			sep = "&"
		}
		catchupURL = fmt.Sprintf(
			"%s%sutc=%d&lutc=%d&duration=%d",
			upstreamLiveURL, sep, startTime.Unix(), time.Now().UTC().Unix(), durationMin*60,
		)
	}

	proxyURL, err := s.signStreamProxyURL(catchupURL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "crypto_error", "failed to sign catchup url")
		return
	}

	isHLS := strings.Contains(strings.ToLower(catchupURL), ".m3u8")
	writeJSON(w, http.StatusOK, map[string]any{
		"channel_name": customName,
		"stream_url":   proxyURL,
		"is_hls":       isHLS,
		"is_catchup":   true,
		"start_time":   startTime,
		"duration_min": durationMin,
	})
}

func renderCatchupTemplate(tmpl, liveURL string, start time.Time, durationMin int) string {
	end := start.Add(time.Duration(durationMin) * time.Minute)
	r := strings.NewReplacer(
		"{utc}", strconv.FormatInt(start.Unix(), 10),
		"${start}", strconv.FormatInt(start.Unix(), 10),
		"{start}", strconv.FormatInt(start.Unix(), 10),
		"{utcend}", strconv.FormatInt(end.Unix(), 10),
		"${end}", strconv.FormatInt(end.Unix(), 10),
		"{lutc}", strconv.FormatInt(time.Now().UTC().Unix(), 10),
		"{duration}", strconv.Itoa(durationMin*60),
		"{duration_min}", strconv.Itoa(durationMin),
		"{Y}", start.Format("2006"),
		"{m}", start.Format("01"),
		"{d}", start.Format("02"),
		"{H}", start.Format("15"),
		"{M}", start.Format("04"),
		"{S}", start.Format("05"),
	)
	rendered := r.Replace(tmpl)
	// If template is a relative query string (e.g. "?utc={utc}"), append to liveURL
	if strings.HasPrefix(rendered, "?") || strings.HasPrefix(rendered, "&") {
		return liveURL + rendered
	}
	return rendered
}

var hlsURIRegex = regexp.MustCompile(`URI="([^"]+)"`)

// handleSignedStreamProxy proxies an AES-signed upstream media URL, rewriting HLS .m3u8 playlist
// references through the same signed proxy so CORS and relative paths work seamlessly in hls.js.
func (s *Server) handleSignedStreamProxy(w http.ResponseWriter, r *http.Request) {
	sig := strings.TrimSpace(r.URL.Query().Get("sig"))
	if sig == "" {
		writeError(w, http.StatusBadRequest, "missing_sig", "missing sig parameter")
		return
	}
	sigPayload, err := s.verifyStreamProxyPayload(sig)
	if err != nil {
		writeError(w, http.StatusForbidden, "invalid_sig", err.Error())
		return
	}
	targetURL := sigPayload.URL
	if _, err := validateExternalURL(targetURL, s.allowPrivateProxy); err != nil {
		writeError(w, http.StatusForbidden, "forbidden_host", "stream proxy target host is not allowed")
		return
	}

	upReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, targetURL, nil)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_url", "invalid upstream url")
		return
	}
	upReq.Header.Set("User-Agent", "StreamForge-Preview/1.0")
	if rng := r.Header.Get("Range"); rng != "" {
		upReq.Header.Set("Range", rng)
	}

	client := s.streamProxyClient
	if client == nil {
		client = newSSRFSafeHTTPClient(0, s.allowPrivateProxy)
	}
	resp, err := client.Do(upReq)
	if err != nil {
		writeError(w, http.StatusBadGateway, "upstream_error", "failed to reach upstream stream")
		return
	}
	defer resp.Body.Close()

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	isManifest := strings.Contains(ct, "mpegurl") || strings.Contains(strings.ToLower(targetURL), ".m3u8")

	if isManifest && resp.StatusCode == http.StatusOK {
		baseParsed := resp.Request.URL
		if baseParsed == nil {
			baseParsed, _ = url.Parse(targetURL)
		}

		// Check if we should inject attached subtitle tracks into an HLS master manifest
		var injectSubs []string
		hasSubsToInject := false
		if sigPayload.MediaType != "" && sigPayload.MediaID != "" && s.subtitlesSvc != nil && s.subtitlesSvc.AutoInjectEnabled(r.Context()) {
			if attached, subErr := s.subtitlesSvc.ListSubtitles(r.Context(), sigPayload.MediaType, sigPayload.MediaID, "", ""); subErr == nil && len(attached) > 0 {
				hasSubsToInject = true
				for idx, sub := range attached {
					defStr := "NO"
					if idx == 0 {
						defStr = "YES"
					}
					injectSubs = append(injectSubs, fmt.Sprintf(
						`#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID="sf-subs",NAME="%s",LANGUAGE="%s",DEFAULT=%s,AUTOSELECT=YES,URI="%s"`,
						strings.ReplaceAll(sub.LanguageName, `"`, ""),
						strings.ReplaceAll(sub.Language, `"`, ""),
						defStr,
						sub.HLSURL,
					))
				}
			}
		}

		var out strings.Builder
		injectedHeader := false
		scanner := bufio.NewScanner(io.LimitReader(resp.Body, 4<<20))
		scanner.Buffer(make([]byte, 64*1024), 1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				out.WriteByte('\n')
				continue
			}
			if strings.HasPrefix(trimmed, "#") {
				// Inject #EXT-X-MEDIA:TYPE=SUBTITLES right before the first #EXT-X-STREAM-INF in a master playlist
				if hasSubsToInject && strings.HasPrefix(trimmed, "#EXT-X-STREAM-INF:") {
					if !injectedHeader {
						for _, subLine := range injectSubs {
							out.WriteString(subLine)
							out.WriteByte('\n')
						}
						injectedHeader = true
					}
					if !strings.Contains(line, "SUBTITLES=") {
						line = line + `,SUBTITLES="sf-subs"`
					}
				}
				// Rewrite URI="..." attributes inside #EXT-X-MEDIA / #EXT-X-KEY / #EXT-X-MAP
				rewritten := hlsURIRegex.ReplaceAllStringFunc(line, func(m string) string {
					sub := hlsURIRegex.FindStringSubmatch(m)
					if len(sub) < 2 {
						return m
					}
					resolved := resolveRelURL(baseParsed, sub[1])
					if _, uErr := validateExternalURL(resolved, s.allowPrivateProxy); uErr != nil {
						return m
					}
					if signed, err := s.signStreamProxyURL(resolved); err == nil {
						return fmt.Sprintf(`URI="%s"`, signed)
					}
					return m
				})
				out.WriteString(rewritten)
				out.WriteByte('\n')
				continue
			}
			resolved := resolveRelURL(baseParsed, trimmed)
			if _, uErr := validateExternalURL(resolved, s.allowPrivateProxy); uErr == nil {
				if signed, err := s.signStreamProxyURL(resolved); err == nil {
					out.WriteString(signed)
				} else {
					out.WriteString(resolved)
				}
			}
			out.WriteByte('\n')
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, out.String())
		return
	}

	if origCT := resp.Header.Get("Content-Type"); origCT != "" {
		w.Header().Set("Content-Type", origCT)
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

func resolveRelURL(base *url.URL, ref string) string {
	if base == nil {
		return ref
	}
	parsedRef, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	return base.ResolveReference(parsedRef).String()
}

// HealthCheckItem describes the probe outcome for one channel.
type HealthCheckItem struct {
	LayoutChannelID   uuid.UUID `json:"layout_channel_id"`
	ProviderChannelID uuid.UUID `json:"provider_channel_id"`
	CustomName        string    `json:"custom_name"`
	Status            string    `json:"status"` // online | degraded | offline
	HTTPCode          int       `json:"http_code"`
	LatencyMs         int       `json:"latency_ms"`
	Resolution        string    `json:"resolution"`
	HeightPx          int       `json:"height_px,omitempty"`
	BitrateKbps       int       `json:"bitrate_kbps,omitempty"`
	FPS               float64   `json:"fps,omitempty"`
	AutoHidden        bool      `json:"auto_hidden"`
}

var (
	hlsResolutionRegex = regexp.MustCompile(`RESOLUTION=(\d+x\d+)`)
	hlsBandwidthRegex  = regexp.MustCompile(`BANDWIDTH=(\d+)`)
	hlsFrameRateRegex  = regexp.MustCompile(`FRAME-RATE=([0-9.]+)`)
)

// handleLayoutHealthCheck concurrently probes channels in a layout for reachability, latency,
// and HLS resolution, persisting results to provider_channels and optionally hiding dead streams.
func (s *Server) handleLayoutHealthCheck(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}

	var req struct {
		ChannelIDs      []uuid.UUID `json:"channel_ids"`
		AutoHideOffline bool        `json:"auto_hide_offline"`
		Limit           int         `json:"limit"`
	}
	_ = decodeJSON(r, &req)
	if req.Limit <= 0 || req.Limit > 200 {
		req.Limit = 50
	}

	var query string
	var args []any
	if len(req.ChannelIDs) > 0 {
		query = `
			SELECT lc.id, pc.id, lc.custom_name, pc.stream_url_enc
			FROM layout_channels lc
			JOIN provider_channels pc ON pc.id = lc.provider_channel_id
			WHERE lc.layout_id = $1 AND lc.id = ANY($2)
			LIMIT $3
		`
		args = []any{layoutID, req.ChannelIDs, req.Limit}
	} else {
		query = `
			SELECT lc.id, pc.id, lc.custom_name, pc.stream_url_enc
			FROM layout_channels lc
			JOIN layout_groups lg ON lg.id = lc.layout_group_id
			JOIN provider_channels pc ON pc.id = lc.provider_channel_id
			WHERE lc.layout_id = $1 AND lc.is_hidden = FALSE AND lg.is_hidden = FALSE
			ORDER BY lg.sort_order ASC, lc.sort_order ASC
			LIMIT $2
		`
		args = []any{layoutID, req.Limit}
	}

	rows, err := s.pool.Query(r.Context(), query, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to load channels for health check")
		return
	}

	type probeTarget struct {
		lcID       uuid.UUID
		pcID       uuid.UUID
		customName string
		streamURL  string
	}
	targets := make([]probeTarget, 0)
	for rows.Next() {
		var t probeTarget
		var enc []byte
		if err := rows.Scan(&t.lcID, &t.pcID, &t.customName, &enc); err != nil {
			continue
		}
		if plain, err := s.cipher.DecryptString(enc); err == nil {
			t.streamURL = plain
			targets = append(targets, t)
		}
	}
	rows.Close()

	const workers = 8
	jobs := make(chan probeTarget, len(targets))
	resultsCh := make(chan HealthCheckItem, len(targets))
	probeClient := &http.Client{Timeout: 8 * time.Second}

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for t := range jobs {
				item := probeStream(r.Context(), probeClient, t.lcID, t.pcID, t.customName, t.streamURL)
				var resPtr *string
				if item.Resolution != "" {
					resVal := item.Resolution
					resPtr = &resVal
				}
				var brPtr *int
				if item.BitrateKbps > 0 {
					brVal := item.BitrateKbps
					brPtr = &brVal
				}
				var fpsPtr *float64
				if item.FPS > 0 {
					fpsVal := item.FPS
					fpsPtr = &fpsVal
				}
				_, _ = s.pool.Exec(r.Context(), `
					UPDATE provider_channels
					SET health_status = $2, health_http_code = $3, health_latency_ms = $4,
					    health_resolution = COALESCE($5, health_resolution),
					    health_bitrate_kbps = COALESCE($6, health_bitrate_kbps),
					    health_fps = COALESCE($7, health_fps),
					    health_checked_at = NOW()
					WHERE id = $1
				`, t.pcID, item.Status, item.HTTPCode, item.LatencyMs, resPtr, brPtr, fpsPtr)

				if req.AutoHideOffline && item.Status == "offline" {
					if _, err := s.pool.Exec(r.Context(), `
						UPDATE layout_channels SET is_hidden = TRUE WHERE id = $1 AND layout_id = $2
					`, t.lcID, layoutID); err == nil {
						item.AutoHidden = true
					}
				}
				resultsCh <- item
			}
		}()
	}

	for _, t := range targets {
		jobs <- t
	}
	close(jobs)
	wg.Wait()
	close(resultsCh)

	results := make([]HealthCheckItem, 0, len(targets))
	online, degraded, offline, autoHidden := 0, 0, 0, 0
	for item := range resultsCh {
		results = append(results, item)
		switch item.Status {
		case "online":
			online++
		case "degraded":
			degraded++
		default:
			offline++
		}
		if item.AutoHidden {
			autoHidden++
		}
	}

	if offline > 0 && s.notifySvc != nil {
		s.notifySvc.Dispatch(
			r.Context(),
			notify.EventHealthOffline,
			"StreamForge Dead Channels Detected",
			fmt.Sprintf("Health check found %d offline channel(s) out of %d checked.", offline, len(results)),
			map[string]string{
				"Online":      strconv.Itoa(online),
				"Degraded":    strconv.Itoa(degraded),
				"Offline":     strconv.Itoa(offline),
				"Auto-Hidden": strconv.Itoa(autoHidden),
			},
		)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"checked":     len(results),
		"online":      online,
		"degraded":    degraded,
		"offline":     offline,
		"auto_hidden": autoHidden,
		"results":     results,
	})
}

func probeStream(ctx context.Context, client *http.Client, lcID, pcID uuid.UUID, name, streamURL string) HealthCheckItem {
	item := HealthCheckItem{
		LayoutChannelID:   lcID,
		ProviderChannelID: pcID,
		CustomName:        name,
		Status:            "offline",
	}

	started := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, streamURL, nil)
	if err != nil {
		return item
	}
	req.Header.Set("User-Agent", "StreamForge-HealthCheck/1.0")

	resp, err := client.Do(req)
	item.LatencyMs = int(time.Since(started).Milliseconds())
	if err != nil {
		return item
	}
	defer resp.Body.Close()

	item.HTTPCode = resp.StatusCode
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return item
	}

	// Read a small sample (up to 16 KB) to verify stream data flows and extract HLS resolution if present.
	buf := make([]byte, 16*1024)
	n, _ := io.ReadAtLeast(resp.Body, buf, 1)
	if n == 0 {
		item.Status = "degraded"
		return item
	}

	sample := string(buf[:n])
	if matches := hlsResolutionRegex.FindAllStringSubmatch(sample, -1); len(matches) > 0 {
		// Pick the highest resolution variant reported in master HLS manifest.
		bestW, bestH := 0, 0
		bestRes := ""
		for _, m := range matches {
			var w, h int
			if _, err := fmt.Sscanf(m[1], "%dx%d", &w, &h); err == nil && w > bestW {
				bestW = w
				bestH = h
				bestRes = m[1]
			}
		}
		item.Resolution = labelResolution(bestRes)
		item.HeightPx = bestH
	}
	if bMatches := hlsBandwidthRegex.FindAllStringSubmatch(sample, -1); len(bMatches) > 0 {
		bestBps := 0
		for _, m := range bMatches {
			if bps, err := strconv.Atoi(m[1]); err == nil && bps > bestBps {
				bestBps = bps
			}
		}
		if bestBps > 0 {
			item.BitrateKbps = bestBps / 1000
		}
	}
	if fMatches := hlsFrameRateRegex.FindAllStringSubmatch(sample, -1); len(fMatches) > 0 {
		bestFPS := 0.0
		for _, m := range fMatches {
			if f, err := strconv.ParseFloat(m[1], 64); err == nil && f > bestFPS {
				bestFPS = f
			}
		}
		item.FPS = bestFPS
	}

	if item.LatencyMs > 3000 {
		item.Status = "degraded"
	} else {
		item.Status = "online"
	}
	return item
}

func labelResolution(raw string) string {
	var w, h int
	if _, err := fmt.Sscanf(raw, "%dx%d", &w, &h); err != nil {
		return raw
	}
	switch {
	case h >= 2160 || w >= 3840:
		return "4K (" + raw + ")"
	case h >= 1080:
		return "1080p"
	case h >= 720:
		return "720p"
	default:
		return fmt.Sprintf("%dp", h)
	}
}
