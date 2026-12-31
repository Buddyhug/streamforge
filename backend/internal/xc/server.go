package xc

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/streamforge/backend/internal/crypto"
	"github.com/streamforge/backend/internal/export"
	"github.com/streamforge/backend/internal/liveurl"
	"github.com/streamforge/backend/internal/metadata"
)

// Server implements legacy Xtream Codes API endpoints compatible with TiviMate,
// IPTV Smarters, Televizo, UHF, Kodi, and VLC.
type Server struct {
	pool          *pgxpool.Pool
	redisClient   *redis.Client
	cipher        *crypto.Cipher
	exportSvc     *export.Service
	metadataSvc   *metadata.Service
	multiplexer   *StreamMultiplexer
	baseURLMu     sync.RWMutex
	publicBaseURL string
	httpClient    *http.Client

	connMu       sync.Mutex
	activeConns  map[uuid.UUID]int
	authFailMu   sync.Mutex
	authFailures map[string][]time.Time
}

// SetMetadataService attaches the optional TMDB/IMDb/OMDb metadata enrichment service for VOD & Series.
func (s *Server) SetMetadataService(m *metadata.Service) {
	s.metadataSvc = m
}

// NewServer creates a self-hosted Xtream Codes API Server.
func NewServer(
	pool *pgxpool.Pool,
	redisURL string,
	cipher *crypto.Cipher,
	exportSvc *export.Service,
	publicBaseURL string,
) *Server {
	var rdb *redis.Client
	if opt, err := redis.ParseURL(redisURL); err == nil {
		rdb = redis.NewClient(opt)
	}
	return &Server{
		pool:          pool,
		redisClient:   rdb,
		cipher:        cipher,
		exportSvc:     exportSvc,
		multiplexer:   NewStreamMultiplexer(),
		publicBaseURL: strings.TrimRight(publicBaseURL, "/"),
		httpClient:    &http.Client{Timeout: 30 * time.Second},
		activeConns:   make(map[uuid.UUID]int),
		authFailures:  make(map[string][]time.Time),
	}
}

func (s *Server) checkXCRateLimit(r *http.Request) bool {
	ip := xcClientIP(r)
	s.authFailMu.Lock()
	defer s.authFailMu.Unlock()
	cutoff := time.Now().Add(-5 * time.Minute)
	list := s.authFailures[ip]
	kept := list[:0]
	for _, ts := range list {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) == 0 {
		delete(s.authFailures, ip)
		return true
	}
	s.authFailures[ip] = kept
	return len(kept) < 30
}

func (s *Server) recordXCAuthFailure(r *http.Request) {
	ip := xcClientIP(r)
	s.authFailMu.Lock()
	defer s.authFailMu.Unlock()
	cutoff := time.Now().Add(-5 * time.Minute)
	list := s.authFailures[ip]
	kept := list[:0]
	for _, ts := range list {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	s.authFailures[ip] = append(kept, time.Now())
}

func xcClientIP(r *http.Request) string {
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if ip := strings.TrimSpace(strings.Split(xff, ",")[0]); ip != "" {
			return ip
		}
	}
	if host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr)); err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}

// Close releases optional Redis client connections and stops active shared tuners.
func (s *Server) Close() {
	if s.multiplexer != nil {
		s.multiplexer.Close()
	}
	if s.redisClient != nil {
		_ = s.redisClient.Close()
	}
}

// GetPublicBaseURL returns the active public base URL used in XC server_info and M3U/EPG links.
func (s *Server) GetPublicBaseURL() string {
	s.baseURLMu.RLock()
	defer s.baseURLMu.RUnlock()
	return s.publicBaseURL
}

// SetPublicBaseURL updates the public base URL dynamically at runtime (e.g. from TV Setup Helper).
func (s *Server) SetPublicBaseURL(u string) {
	s.baseURLMu.Lock()
	s.publicBaseURL = strings.TrimRight(strings.TrimSpace(u), "/")
	s.baseURLMu.Unlock()
}

// MultiplexerSnapshot returns live shared-tuner stream stats (active upstream tuners vs. downstream viewers).
func (s *Server) MultiplexerSnapshot() MultiplexerSnapshot {
	if s.multiplexer == nil {
		return MultiplexerSnapshot{}
	}
	return s.multiplexer.Snapshot()
}

// ActiveConnectionsSnapshot returns a safe copy of active proxied XC stream counts per user ID and the total.
func (s *Server) ActiveConnectionsSnapshot() (map[uuid.UUID]int, int) {
	s.connMu.Lock()
	defer s.connMu.Unlock()
	out := make(map[uuid.UUID]int, len(s.activeConns))
	total := 0
	for uid, cnt := range s.activeConns {
		if cnt > 0 {
			out[uid] = cnt
			total += cnt
		}
	}
	return out, total
}

// Mount attaches all Xtream Codes endpoints to the given chi router.
func (s *Server) Mount(r chi.Router) {
	r.Get("/player_api.php", s.handlePlayerAPI)
	r.Post("/player_api.php", s.handlePlayerAPI)
	r.Get("/panel_api.php", s.handlePlayerAPI)
	r.Get("/get.php", s.handleGetM3U)
	r.Get("/xmltv.php", s.handleXMLTV)

	r.Get("/live/{username}/{password}/{streamFile}", s.handleStreamPlayback("live"))
	r.Get("/movie/{username}/{password}/{streamFile}", s.handleStreamPlayback("movie"))
	r.Get("/series/{username}/{password}/{streamFile}", s.handleStreamPlayback("series"))
	// Legacy short live URL format: /{username}/{password}/{stream_id}
	r.Get("/{username}/{password}/{streamFile}", s.handleStreamPlayback("live"))
}

type xcUser struct {
	ID                uuid.UUID
	XCUsername        string
	XCPassword        string
	IsActive          bool
	MaxConnections    int
	ExpiresAt         *time.Time
	CreatedAt         time.Time
	LayoutID          *uuid.UUID
	VODSourceID       *uuid.UUID
	AllowedVODCats    []string
	AllowedSeriesCats []string
	ProxyStreams      bool
}

func (s *Server) authenticate(ctx context.Context, username, password string) (*xcUser, bool) {
	if username == "" || password == "" {
		return nil, false
	}

	var u xcUser
	var passEnc []byte
	err := s.pool.QueryRow(ctx, `
		SELECT
			u.id, u.xc_username, u.xc_password_enc, u.is_active,
			u.max_connections, u.expires_at, u.created_at,
			ul.layout_id, ul.vod_source_id, ul.allowed_vod_cats,
			ul.allowed_series_cats, COALESCE(ul.proxy_streams, FALSE)
		FROM users u
		LEFT JOIN LATERAL (
			SELECT layout_id, vod_source_id, allowed_vod_cats, allowed_series_cats, proxy_streams
			FROM user_layouts
			WHERE user_id = u.id
			ORDER BY is_primary_xc DESC, id ASC
			LIMIT 1
		) ul ON TRUE
		WHERE u.xc_username = $1
	`, username).Scan(
		&u.ID, &u.XCUsername, &passEnc, &u.IsActive,
		&u.MaxConnections, &u.ExpiresAt, &u.CreatedAt,
		&u.LayoutID, &u.VODSourceID, &u.AllowedVODCats,
		&u.AllowedSeriesCats, &u.ProxyStreams,
	)
	if err != nil {
		return nil, false
	}

	decryptedPass, err := s.cipher.DecryptString(passEnc)
	if err != nil {
		return nil, false
	}
	if subtle.ConstantTimeCompare([]byte(decryptedPass), []byte(password)) != 1 {
		return nil, false
	}
	u.XCPassword = decryptedPass

	if !u.IsActive {
		return &u, false
	}
	if u.ExpiresAt != nil && time.Now().UTC().After(*u.ExpiresAt) {
		return &u, false
	}
	return &u, true
}

func (s *Server) handlePlayerAPI(w http.ResponseWriter, r *http.Request) {
	if !s.checkXCRateLimit(r) {
		w.Header().Set("Retry-After", "300")
		writeXCJSON(w, http.StatusTooManyRequests, map[string]any{
			"user_info": map[string]any{"auth": 0, "message": "Too many failed login attempts"},
		})
		return
	}
	username := strings.TrimSpace(r.FormValue("username"))
	password := strings.TrimSpace(r.FormValue("password"))
	action := strings.TrimSpace(r.FormValue("action"))

	user, ok := s.authenticate(r.Context(), username, password)
	if !ok {
		s.recordXCAuthFailure(r)
		writeXCJSON(w, http.StatusOK, map[string]any{
			"user_info": map[string]any{
				"auth": 0,
			},
		})
		return
	}

	switch action {
	case "":
		s.writeAuthAndServerInfo(w, r, user)
	case "get_live_categories":
		s.handleGetLiveCategories(w, r, user)
	case "get_live_streams":
		s.handleGetLiveStreams(w, r, user)
	case "get_short_epg":
		s.handleGetEPGTable(w, r, user, true)
	case "get_simple_data_table":
		s.handleGetEPGTable(w, r, user, false)
	case "get_vod_categories", "get_vod_streams", "get_vod_info",
		"get_series_categories", "get_series", "get_series_info":
		s.handleVODSeriesPassthrough(w, r, user, action)
	default:
		writeXCJSON(w, http.StatusOK, []any{})
	}
}

func (s *Server) writeAuthAndServerInfo(w http.ResponseWriter, r *http.Request, u *xcUser) {
	now := time.Now().UTC()
	expDate := "1893456000"
	if u.ExpiresAt != nil {
		expDate = strconv.FormatInt(u.ExpiresAt.Unix(), 10)
	}

	s.connMu.Lock()
	active := s.activeConns[u.ID]
	s.connMu.Unlock()

	host := r.Host
	proto := "http"
	port := "80"
	httpsPort := "443"
	if parsed, err := url.Parse(s.GetPublicBaseURL()); err == nil && parsed.Host != "" {
		host = parsed.Hostname()
		proto = parsed.Scheme
		if parsed.Port() != "" {
			if proto == "https" {
				httpsPort = parsed.Port()
			} else {
				port = parsed.Port()
			}
		}
	} else if h, p, ok := strings.Cut(host, ":"); ok {
		host = h
		port = p
	}

	formats := []string{liveurl.HLS, liveurl.TS}
	if u.ProxyStreams {
		formats = []string{liveurl.TS}
	}
	writeXCJSON(w, http.StatusOK, map[string]any{
		"user_info": map[string]any{
			"username":               u.XCUsername,
			"password":               u.XCPassword,
			"message":                "Welcome to StreamForge",
			"auth":                   1,
			"status":                 "Active",
			"exp_date":               expDate,
			"is_trial":               "0",
			"active_cons":            strconv.Itoa(active),
			"created_at":             strconv.FormatInt(u.CreatedAt.Unix(), 10),
			"max_connections":        strconv.Itoa(u.MaxConnections),
			"allowed_output_formats": formats,
		},
		"server_info": map[string]any{
			"url":             host,
			"port":            port,
			"https_port":      httpsPort,
			"server_protocol": proto,
			"rtmp_port":       "0",
			"timezone":        "UTC",
			"timestamp_now":   now.Unix(),
			"time_now":        now.Format("2006-01-02 15:04:05"),
		},
	})
}

// xcLiveCategory strictly matches legacy XC JSON contract: category_id is string, parent_id is int.
type xcLiveCategory struct {
	CategoryID   string `json:"category_id"`
	CategoryName string `json:"category_name"`
	ParentID     int    `json:"parent_id"`
}

func (s *Server) handleGetLiveCategories(w http.ResponseWriter, r *http.Request, u *xcUser) {
	if u.LayoutID == nil {
		writeXCJSON(w, http.StatusOK, []xcLiveCategory{})
		return
	}

	cacheKey := fmt.Sprintf("xc:live_cats:%s", u.LayoutID.String())
	if s.serveFromRedisCache(r.Context(), w, cacheKey) {
		return
	}

	rows, err := s.pool.Query(r.Context(), `
		SELECT id, name
		FROM layout_groups
		WHERE layout_id = $1 AND is_hidden = FALSE
		ORDER BY sort_order ASC, created_at ASC
	`, *u.LayoutID)
	if err != nil {
		writeXCJSON(w, http.StatusOK, []xcLiveCategory{})
		return
	}
	defer rows.Close()

	out := make([]xcLiveCategory, 0)
	for rows.Next() {
		var gid uuid.UUID
		var name string
		if err := rows.Scan(&gid, &name); err != nil {
			continue
		}
		out = append(out, xcLiveCategory{
			CategoryID:   categoryNumID(gid),
			CategoryName: name,
			ParentID:     0,
		})
	}
	s.writeAndCacheXCJSON(r.Context(), w, cacheKey, 60*time.Second, out)
}

// xcLiveStream strictly conforms to XC client quirks:
// num and stream_id MUST be JSON integers; category_id MUST be a JSON string.
type xcLiveStream struct {
	Num               int    `json:"num"`
	Name              string `json:"name"`
	StreamType        string `json:"stream_type"`
	StreamID          int    `json:"stream_id"`
	StreamIcon        string `json:"stream_icon"`
	EPGChannelID      string `json:"epg_channel_id"`
	Added             string `json:"added"`
	CategoryID        string `json:"category_id"`
	CustomSID         string `json:"custom_sid"`
	TVArchive         int    `json:"tv_archive"`
	DirectSource      string `json:"direct_source"`
	ContainerExt      string `json:"container_extension,omitempty"`
	TVArchiveDuration int    `json:"tv_archive_duration"`
}

func (s *Server) handleGetLiveStreams(w http.ResponseWriter, r *http.Request, u *xcUser) {
	if u.LayoutID == nil {
		writeXCJSON(w, http.StatusOK, []xcLiveStream{})
		return
	}

	filterCat := strings.TrimSpace(r.FormValue("category_id"))
	cacheKey := fmt.Sprintf("xc:live_streams:v2:%s:%t:%s", u.LayoutID.String(), u.ProxyStreams, filterCat)
	if s.serveFromRedisCache(r.Context(), w, cacheKey) {
		return
	}

	rows, err := s.pool.Query(r.Context(), `
		SELECT
			lc.xc_stream_id,
			lc.custom_name,
			lc.channel_number,
			lc.layout_group_id,
			COALESCE(NULLIF(lc.custom_logo_url, ''), pc.tvg_logo, ''),
			COALESCE(ec.xmltv_id, pc.tvg_id, ''),
			lc.created_at,
			pc.live_url_kind,
			COALESCE(pc.catchup_attrs, '{}'::jsonb)
		FROM layout_channels lc
		JOIN layout_groups lg ON lg.id = lc.layout_group_id
		JOIN provider_channels pc ON pc.id = lc.provider_channel_id
		LEFT JOIN epg_channels ec ON ec.id = lc.epg_channel_id
		WHERE lc.layout_id = $1
		  AND lc.is_hidden = FALSE
		  AND lg.is_hidden = FALSE
		  AND pc.is_active = TRUE
		ORDER BY lg.sort_order ASC, lc.sort_order ASC, lc.xc_stream_id ASC
	`, *u.LayoutID)
	if err != nil {
		writeXCJSON(w, http.StatusOK, []xcLiveStream{})
		return
	}
	defer rows.Close()

	out := make([]xcLiveStream, 0)
	seqNum := 1
	for rows.Next() {
		var (
			streamID   int
			name       string
			chNum      *int
			groupID    uuid.UUID
			logo       string
			epgID      string
			createdAt  time.Time
			kind       string
			catchupRaw []byte
		)
		if err := rows.Scan(&streamID, &name, &chNum, &groupID, &logo, &epgID, &createdAt, &kind, &catchupRaw); err != nil {
			continue
		}
		var extension string
		switch kind {
		case liveurl.HLS:
			if u.ProxyStreams {
				continue
			}
			extension = liveurl.HLS
		case liveurl.TS, liveurl.Generated:
			extension = liveurl.TS
		}
		catIDStr := categoryNumID(groupID)
		if filterCat != "" && filterCat != catIDStr {
			continue
		}

		num := seqNum
		if chNum != nil && *chNum > 0 {
			num = *chNum
		}
		seqNum++

		if strings.HasPrefix(logo, "/") && s.GetPublicBaseURL() != "" {
			logo = s.GetPublicBaseURL() + logo
		}

		tvArchive := 0
		tvArchiveDur := 0
		var catchup map[string]string
		if len(catchupRaw) > 0 && json.Unmarshal(catchupRaw, &catchup) == nil {
			if catchup["catchup"] != "" {
				tvArchive = 1
				if d, err := strconv.Atoi(catchup["catchup-days"]); err == nil {
					tvArchiveDur = d
				}
			}
		}

		out = append(out, xcLiveStream{
			Num:               num,
			Name:              name,
			StreamType:        "live",
			StreamID:          streamID,
			StreamIcon:        logo,
			EPGChannelID:      epgID,
			Added:             strconv.FormatInt(createdAt.Unix(), 10),
			CategoryID:        catIDStr,
			CustomSID:         "",
			TVArchive:         tvArchive,
			DirectSource:      "",
			ContainerExt:      extension,
			TVArchiveDuration: tvArchiveDur,
		})
	}

	s.writeAndCacheXCJSON(r.Context(), w, cacheKey, 60*time.Second, out)
}

// xcEPGListing requires Base64-encoded title and description per the legacy XC spec.
type xcEPGListing struct {
	ID             string `json:"id"`
	EPGID          string `json:"epg_id"`
	Title          string `json:"title"`
	Lang           string `json:"lang"`
	Start          string `json:"start"`
	End            string `json:"end"`
	Description    string `json:"description"`
	ChannelID      string `json:"channel_id"`
	StartTimestamp string `json:"start_timestamp"`
	StopTimestamp  string `json:"stop_timestamp"`
	NowPlaying     int    `json:"now_playing,omitempty"`
}

func (s *Server) handleGetEPGTable(w http.ResponseWriter, r *http.Request, u *xcUser, shortMode bool) {
	if u.LayoutID == nil {
		writeXCJSON(w, http.StatusOK, map[string]any{"epg_listings": []xcEPGListing{}})
		return
	}
	streamID, err := strconv.Atoi(strings.TrimSpace(r.FormValue("stream_id")))
	if err != nil || streamID <= 0 {
		writeXCJSON(w, http.StatusOK, map[string]any{"epg_listings": []xcEPGListing{}})
		return
	}

	limit := 50
	if shortMode {
		limit = 4
		if l, err := strconv.Atoi(r.FormValue("limit")); err == nil && l > 0 && l <= 50 {
			limit = l
		}
	}

	var epgChannelID *uuid.UUID
	var fallbackEPGChannelID *uuid.UUID
	var xmltvID string
	var offsetMin int
	var fmtCfgRaw []byte
	err = s.pool.QueryRow(r.Context(), `
		SELECT
			lc.epg_channel_id,
			lc.fallback_epg_channel_id,
			COALESCE(ec.xmltv_id, fec.xmltv_id, ''),
			lc.epg_time_offset_min,
			COALESCE(l.epg_format_config, '{}'::jsonb)
		FROM layout_channels lc
		JOIN layouts l ON l.id = lc.layout_id
		LEFT JOIN epg_channels ec ON ec.id = lc.epg_channel_id
		LEFT JOIN epg_channels fec ON fec.id = lc.fallback_epg_channel_id
		WHERE lc.layout_id = $1 AND lc.xc_stream_id = $2
		LIMIT 1
	`, *u.LayoutID, streamID).Scan(&epgChannelID, &fallbackEPGChannelID, &xmltvID, &offsetMin, &fmtCfgRaw)
	if err != nil || (epgChannelID == nil && fallbackEPGChannelID == nil) {
		writeXCJSON(w, http.StatusOK, map[string]any{"epg_listings": []xcEPGListing{}})
		return
	}

	var fmtCfg export.EPGFormatConfig
	_ = json.Unmarshal(fmtCfgRaw, &fmtCfg)

	now := time.Now().UTC()
	var timeFilter time.Time
	if shortMode {
		timeFilter = now
	} else {
		timeFilter = now.Add(-24 * time.Hour)
	}

	queryProgs := func(targetID uuid.UUID) []xcEPGListing {
		rows, qErr := s.pool.Query(r.Context(), `
			SELECT id, start_time, stop_time, title, COALESCE(sub_title, ''), COALESCE(description, ''),
			       COALESCE(category, ''), COALESCE(episode_num, ''), COALESCE(rating, ''), is_live, is_new
			FROM epg_programmes
			WHERE epg_channel_id = $1 AND stop_time >= $2
			ORDER BY start_time ASC
			LIMIT $3
		`, targetID, timeFilter, limit)
		if qErr != nil {
			return nil
		}
		defer rows.Close()

		out := make([]xcEPGListing, 0)
		for rows.Next() {
			var (
				id  int64
				row export.XMLTVProgrammeRow
			)
			if err := rows.Scan(
				&id, &row.StartTime, &row.StopTime, &row.Title, &row.SubTitle, &row.Description,
				&row.Category, &row.EpisodeNum, &row.Rating, &row.IsLive, &row.IsNew,
			); err != nil {
				continue
			}
			if offsetMin != 0 {
				delta := time.Duration(offsetMin) * time.Minute
				row.StartTime = row.StartTime.Add(delta)
				row.StopTime = row.StopTime.Add(delta)
			}
			line1, line2 := export.FormatProgrammeLines(row, fmtCfg)
			displayTitle := line1
			if line2 != "" {
				displayTitle = line1 + "\n" + line2
			}
			nowPlaying := 0
			if !now.Before(row.StartTime) && now.Before(row.StopTime) {
				nowPlaying = 1
			}
			out = append(out, xcEPGListing{
				ID:             strconv.FormatInt(id, 10),
				EPGID:          xmltvID,
				Title:          base64.StdEncoding.EncodeToString([]byte(displayTitle)),
				Lang:           "en",
				Start:          row.StartTime.UTC().Format("2006-01-02 15:04:05"),
				End:            row.StopTime.UTC().Format("2006-01-02 15:04:05"),
				Description:    base64.StdEncoding.EncodeToString([]byte(row.Description)),
				ChannelID:      xmltvID,
				StartTimestamp: strconv.FormatInt(row.StartTime.UTC().Unix(), 10),
				StopTimestamp:  strconv.FormatInt(row.StopTime.UTC().Unix(), 10),
				NowPlaying:     nowPlaying,
			})
		}
		return out
	}

	listings := make([]xcEPGListing, 0)
	if epgChannelID != nil {
		listings = queryProgs(*epgChannelID)
	}
	if len(listings) == 0 && fallbackEPGChannelID != nil {
		listings = queryProgs(*fallbackEPGChannelID)
	}

	writeXCJSON(w, http.StatusOK, map[string]any{"epg_listings": listings})
}

func (s *Server) handleGetM3U(w http.ResponseWriter, r *http.Request) {
	username := strings.TrimSpace(r.URL.Query().Get("username"))
	password := strings.TrimSpace(r.URL.Query().Get("password"))

	user, ok := s.authenticate(r.Context(), username, password)
	if !ok || user.LayoutID == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	w.Header().Set("Content-Type", "application/x-mpegURL; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.m3u8"`, user.XCUsername))
	options := export.UserM3UOptions{}
	if user.ProxyStreams {
		proxyBaseURL := strings.TrimRight(strings.TrimSpace(s.GetPublicBaseURL()), "/")
		if proxyBaseURL == "" {
			scheme := "http"
			if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
				scheme = "https"
			}
			proxyBaseURL = scheme + "://" + r.Host
		}
		options = export.UserM3UOptions{
			ProxyStreams: true,
			ProxyBaseURL: proxyBaseURL,
			XCUsername:   user.XCUsername,
			XCPassword:   user.XCPassword,
		}
	}
	_, _ = s.exportSvc.StreamLayoutM3UForUserWithOptions(r.Context(), *user.LayoutID, &user.ID, options, w)
}

func (s *Server) handleXMLTV(w http.ResponseWriter, r *http.Request) {
	username := strings.TrimSpace(r.URL.Query().Get("username"))
	password := strings.TrimSpace(r.URL.Query().Get("password"))

	user, ok := s.authenticate(r.Context(), username, password)
	if !ok || user.LayoutID == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	wantsGzip := strings.Contains(strings.ToLower(r.Header.Get("Accept-Encoding")), "gzip") ||
		r.URL.Query().Get("gzip") == "1"
	if wantsGzip {
		w.Header().Set("Content-Encoding", "gzip")
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _, _ = s.exportSvc.StreamLayoutXMLTV(r.Context(), *user.LayoutID, w, wantsGzip)
}

var errLiveFormat = errors.New("live format unavailable")

func (s *Server) handleStreamPlayback(mediaType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		username := chi.URLParam(r, "username")
		password := chi.URLParam(r, "password")
		streamFile := chi.URLParam(r, "streamFile")

		user, ok := s.authenticate(r.Context(), username, password)
		if !ok {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		// Parse numeric stream/vod/episode ID and optional extension (.ts, .m3u8, .mp4, .mkv).
		idStr := streamFile
		ext := "ts"
		if mediaType == "live" {
			ext = "" // Allow legacy extensionless requests to keep the stored format.
		}
		if dotIdx := strings.LastIndex(streamFile, "."); dotIdx > 0 {
			idStr = streamFile[:dotIdx]
			ext = streamFile[dotIdx+1:]
		}
		numericID, err := strconv.Atoi(idStr)
		if err != nil || numericID <= 0 {
			http.Error(w, "Invalid stream ID", http.StatusBadRequest)
			return
		}

		var upstreamURL string
		var backupURLs []string

		if mediaType == "live" {
			if user.LayoutID == nil {
				http.Error(w, "No layout assigned", http.StatusNotFound)
				return
			}
			ext = strings.ToLower(ext)
			if strings.HasSuffix(streamFile, ".") || (ext != "" && ext != liveurl.TS && ext != liveurl.HLS) {
				http.Error(w, errLiveFormat.Error(), http.StatusNotAcceptable)
				return
			}
			upstreamURL, backupURLs, err = s.resolveLiveStreamURL(r.Context(), user, numericID, ext)
			if errors.Is(err, errLiveFormat) {
				http.Error(w, errLiveFormat.Error(), http.StatusNotAcceptable)
				return
			}
		} else {
			upstreamURL, err = s.resolveVODSeriesStreamURL(r.Context(), user, mediaType, idStr, ext)
		}
		if err != nil || upstreamURL == "" {
			http.Error(w, "Stream not found", http.StatusNotFound)
			return
		}

		// Default mode: HTTP 302 Redirect (zero server media bandwidth).
		if !user.ProxyStreams {
			http.Redirect(w, r, upstreamURL, http.StatusFound)
			return
		}

		// Proxy mode: enforce per-user max_connections and reverse-proxy stream with failover.
		if !s.acquireConnection(user.ID, user.MaxConnections) {
			http.Error(w, "Max connections reached", http.StatusTooManyRequests)
			return
		}
		defer s.releaseConnection(user.ID)

		candidates := append([]string{upstreamURL}, backupURLs...)

		// Shared-Tuner Multiplexer for live MPEG-TS / continuous streams (not HLS .m3u8 playlists):
		// multiple TVs watching the same channel share a SINGLE upstream provider connection!
		if mediaType == "live" && s.multiplexer != nil {
			chLabel := fmt.Sprintf("Channel #%d", numericID)
			if err := s.multiplexer.ServeStream(w, r, chLabel, candidates); err != nil {
				http.Error(w, "Upstream stream unavailable", http.StatusBadGateway)
			}
			return
		}

		var resp *http.Response
		proxyClient := &http.Client{} // no overall timeout for live streams; governed by request context
		for _, target := range candidates {
			upReq, reqErr := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
			if reqErr != nil {
				continue
			}
			if ua := r.Header.Get("User-Agent"); ua != "" {
				upReq.Header.Set("User-Agent", ua)
			}
			if rng := r.Header.Get("Range"); rng != "" {
				upReq.Header.Set("Range", rng)
			}
			tryResp, doErr := proxyClient.Do(upReq)
			if doErr == nil && tryResp.StatusCode >= 200 && tryResp.StatusCode < 400 {
				resp = tryResp
				break
			}
			if tryResp != nil {
				_ = tryResp.Body.Close()
			}
		}
		if resp == nil {
			http.Error(w, "Upstream stream unavailable", http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()

		if ct := resp.Header.Get("Content-Type"); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}
}

func (s *Server) resolveLiveStreamURL(ctx context.Context, user *xcUser, streamID int, requested string) (string, []string, error) {
	var sourceID uuid.UUID
	var urlEnc []byte
	var kind, primaryHealth string
	var backupIDs []uuid.UUID
	err := s.pool.QueryRow(ctx, `
		SELECT pc.source_id, pc.stream_url_enc, pc.live_url_kind, COALESCE(pc.health_status, 'unknown'), lc.backup_channel_ids
		FROM layout_channels lc
		JOIN provider_channels pc ON pc.id = lc.provider_channel_id
		WHERE lc.layout_id = $1 AND lc.xc_stream_id = $2
		LIMIT 1
	`, *user.LayoutID, streamID).Scan(&sourceID, &urlEnc, &kind, &primaryHealth, &backupIDs)
	if err != nil {
		return "", nil, err
	}

	rawURL, err := s.cipher.DecryptString(urlEnc)
	if err != nil {
		return "", nil, err
	}

	rawURL, compatible := liveurl.Select(rawURL, kind, requested, user.ProxyStreams)
	if compatible {
		rawURL = s.applyUserSourceCreds(ctx, user.ID, sourceID, rawURL)
	} else if len(backupIDs) == 0 || (user.ProxyStreams && requested == liveurl.HLS) {
		return "", nil, errLiveFormat
	}

	backups := make([]string, 0, len(backupIDs))
	healthyBackupIdx := -1
	for _, bID := range backupIDs {
		var bSrcID uuid.UUID
		var bEnc []byte
		var bKind, bHealth string
		if err := s.pool.QueryRow(ctx, `SELECT source_id, stream_url_enc, live_url_kind, COALESCE(health_status, 'unknown') FROM provider_channels WHERE id = $1 AND is_active = TRUE`, bID).Scan(&bSrcID, &bEnc, &bKind, &bHealth); err == nil {
			if bPlain, err := s.cipher.DecryptString(bEnc); err == nil {
				selected, ok := liveurl.Select(bPlain, bKind, requested, user.ProxyStreams)
				if !ok {
					continue
				}
				resolved := s.applyUserSourceCreds(ctx, user.ID, bSrcID, selected)
				if healthyBackupIdx == -1 && bHealth != "offline" {
					healthyBackupIdx = len(backups)
				}
				backups = append(backups, resolved)
			}
		}
	}

	// An incompatible primary must never be retried for this format. A
	// compatible but offline primary remains a last resort in relay mode.
	if !compatible && healthyBackupIdx < 0 {
		return "", nil, errLiveFormat
	}
	if (!compatible || primaryHealth == "offline") && healthyBackupIdx >= 0 {
		chosen := backups[healthyBackupIdx]
		reordered := make([]string, 0, len(backups))
		for i, b := range backups {
			if i != healthyBackupIdx {
				reordered = append(reordered, b)
			}
		}
		if compatible {
			reordered = append(reordered, rawURL)
		}
		return chosen, reordered, nil
	}

	return rawURL, backups, nil
}

func (s *Server) applyUserSourceCreds(ctx context.Context, userID, sourceID uuid.UUID, rawURL string) string {
	var uEnc, pEnc []byte
	err := s.pool.QueryRow(ctx, `
		SELECT username_enc, password_enc
		FROM user_source_credentials
		WHERE user_id = $1 AND source_id = $2
	`, userID, sourceID).Scan(&uEnc, &pEnc)
	if err != nil {
		return rawURL
	}
	uPlain, err1 := s.cipher.DecryptString(uEnc)
	pPlain, err2 := s.cipher.DecryptString(pEnc)
	if err1 != nil || err2 != nil {
		return rawURL
	}
	return export.SwapStreamCredentials(rawURL, uPlain, pPlain)
}

func (s *Server) acquireConnection(userID uuid.UUID, maxConns int) bool {
	if maxConns <= 0 {
		maxConns = 1
	}
	s.connMu.Lock()
	defer s.connMu.Unlock()
	if s.activeConns[userID] >= maxConns {
		return false
	}
	s.activeConns[userID]++
	return true
}

func (s *Server) releaseConnection(userID uuid.UUID) {
	s.connMu.Lock()
	defer s.connMu.Unlock()
	if s.activeConns[userID] > 0 {
		s.activeConns[userID]--
	}
}

// categoryNumID derives a deterministic positive numeric string from a group UUID
// because some legacy IPTV players expect numeric strings for category_id.
func categoryNumID(id uuid.UUID) string {
	val := uint32(id[0])<<24 | uint32(id[1])<<16 | uint32(id[2])<<8 | uint32(id[3])
	if val == 0 {
		val = 1
	}
	return strconv.FormatUint(uint64(val), 10)
}

func (s *Server) serveFromRedisCache(ctx context.Context, w http.ResponseWriter, key string) bool {
	if s.redisClient == nil {
		return false
	}
	cached, err := s.redisClient.Get(ctx, key).Bytes()
	if err != nil || len(cached) == 0 {
		return false
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(cached)
	return true
}

func (s *Server) writeAndCacheXCJSON(ctx context.Context, w http.ResponseWriter, key string, ttl time.Duration, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		writeXCJSON(w, http.StatusInternalServerError, map[string]any{})
		return
	}
	if s.redisClient != nil {
		_ = s.redisClient.Set(ctx, key, raw, ttl).Err()
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func writeXCJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
