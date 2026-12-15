package api

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/streamforge/backend/internal/xc"
)

func detectLocalIPv4s() []string {
	ips := make([]string, 0)
	ifaces, err := net.Interfaces()
	if err != nil {
		return ips
	}
	seen := make(map[string]struct{})
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			ip4 := ip.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
				continue
			}
			s := ip4.String()
			if _, ok := seen[s]; !ok {
				seen[s] = struct{}{}
				ips = append(ips, s)
			}
		}
	}
	return ips
}

func (s *Server) resolveActiveBaseURL(r *http.Request) string {
	var dbURL string
	_ = s.pool.QueryRow(r.Context(), `SELECT COALESCE(public_base_url, '') FROM studio_settings WHERE id = 1`).Scan(&dbURL)
	if trimmed := strings.TrimRight(strings.TrimSpace(dbURL), "/"); trimmed != "" {
		return trimmed
	}
	if s.xcSrv != nil {
		if u := strings.TrimRight(strings.TrimSpace(s.xcSrv.GetPublicBaseURL()), "/"); u != "" {
			return u
		}
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// handleGetTVSetup returns ready-to-paste Xtream Codes, M3U, XMLTV URLs, detected LAN IPs,
// live Shared-Tuner stats, and remote tunnel readiness for instant TV / mobile app setup.
func (s *Server) handleGetTVSetup(w http.ResponseWriter, r *http.Request) {
	claims := claimsFromContext(r.Context())
	profile, err := s.authSvc.GetUserProfile(r.Context(), claims.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to load user profile")
		return
	}

	baseURL := s.resolveActiveBaseURL(r)
	lanIPs := detectLocalIPv4s()

	var assignedLayoutName string
	var proxyStreams bool
	_ = s.pool.QueryRow(r.Context(), `
		SELECT COALESCE(l.name, ''), COALESCE(ul.proxy_streams, FALSE)
		FROM user_layouts ul
		JOIN layouts l ON l.id = ul.layout_id
		WHERE ul.user_id = $1
		ORDER BY ul.is_primary_xc DESC, ul.id ASC
		LIMIT 1
	`, claims.UserID).Scan(&assignedLayoutName, &proxyStreams)

	q := url.Values{}
	q.Set("username", profile.XCUsername)
	q.Set("password", profile.XCPassword)

	m3uURL := fmt.Sprintf("%s/get.php?%s&type=m3u_plus&output=ts", baseURL, q.Encode())
	xmltvURL := fmt.Sprintf("%s/xmltv.php?%s", baseURL, q.Encode())

	var tunerSnap xc.MultiplexerSnapshot
	if s.xcSrv != nil {
		tunerSnap = s.xcSrv.MultiplexerSnapshot()
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"public_base_url":              baseURL,
		"detected_lan_ips":             lanIPs,
		"xc_server_url":                baseURL,
		"xc_username":                  profile.XCUsername,
		"xc_password":                  profile.XCPassword,
		"m3u_url":                      m3uURL,
		"xmltv_url":                    xmltvURL,
		"assigned_layout_name":         assignedLayoutName,
		"proxy_streams":                proxyStreams,
		"shared_tuner":                 tunerSnap,
		"cloudflare_tunnel_configured": strings.TrimSpace(os.Getenv("CLOUDFLARE_TUNNEL_TOKEN")) != "",
	})
}

// handleUpdatePublicBaseURL persists a live PUBLIC_BASE_URL override (LAN IP or HTTPS domain)
// and updates the running XC Server immediately with zero restart required.
func (s *Server) handleUpdatePublicBaseURL(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PublicBaseURL string `json:"public_base_url"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	raw := strings.TrimRight(strings.TrimSpace(req.PublicBaseURL), "/")
	if raw != "" {
		parsed, err := url.Parse(raw)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			writeError(w, http.StatusBadRequest, "validation_error", "public_base_url must be a valid http:// or https:// URL (e.g. http://192.168.1.50:8080)")
			return
		}
	}

	if _, err := s.pool.Exec(r.Context(), `
		INSERT INTO studio_settings (id, public_base_url, updated_at)
		VALUES (1, $1, NOW())
		ON CONFLICT (id) DO UPDATE SET public_base_url = EXCLUDED.public_base_url, updated_at = NOW()
	`, raw); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to save public_base_url")
		return
	}
	if s.xcSrv != nil && raw != "" {
		s.xcSrv.SetPublicBaseURL(raw)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"public_base_url": raw,
		"message":         "Server address updated live — QR codes, M3U/XMLTV links, and XC server_info now use this URL.",
	})
}
