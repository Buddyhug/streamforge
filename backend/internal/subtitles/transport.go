package subtitles

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	subtitleHTTPTimeout = 20 * time.Second
	subtitleDialTimeout = 10 * time.Second
)

var errSubtitlePayloadTooLarge = errors.New("subtitle response too large")

var lookupSubtitleIPs = func(ctx context.Context, host string) ([]net.IP, error) {
	return net.DefaultResolver.LookupIP(ctx, "ip", host)
}

// newSubtitleHTTPClient bounds provider and download calls, disables proxy
// bypasses, and validates DNS answers before connecting to the chosen IP.
func newSubtitleHTTPClient() *http.Client {
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		transport = &http.Transport{}
	} else {
		transport = transport.Clone()
	}
	transport.Proxy = nil
	transport.DialContext = dialSubtitleDestination
	return &http.Client{
		Transport: transport,
		Timeout:   subtitleHTTPTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("stopped after 5 redirects")
			}
			if req.URL == nil {
				return errors.New("redirect missing destination")
			}
			if err := validateSubtitleURL(req.URL.String(), false); err != nil {
				return fmt.Errorf("unsafe subtitle redirect: %w", err)
			}
			return nil
		},
	}
}

func dialSubtitleDestination(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("parse destination address: %w", err)
	}
	ips, err := lookupSubtitleIPs(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("resolve destination host: %w", err)
	}
	if len(ips) == 0 {
		return nil, errors.New("destination host has no addresses")
	}

	dialer := &net.Dialer{Timeout: subtitleDialTimeout, KeepAlive: 30 * time.Second}
	var lastErr error
	for _, ip := range ips {
		if isUnsafeSubtitleIP(ip) {
			lastErr = errors.New("destination resolved to a local or private address")
			continue
		}
		conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	if lastErr == nil {
		lastErr = errors.New("destination has no permitted addresses")
	}
	return nil, lastErr
}

func isUnsafeSubtitleIP(ip net.IP) bool {
	return ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
}

func isUnsafeSubtitleHost(host string) bool {
	lower := strings.ToLower(strings.TrimSpace(host))
	if lower == "" || lower == "localhost" || strings.HasSuffix(lower, ".local") || strings.HasSuffix(lower, ".internal") {
		return true
	}
	if lower == "postgres" || lower == "redis" || lower == "backend" || lower == "frontend" || strings.HasPrefix(lower, "streamforge-") {
		return true
	}
	if ip := net.ParseIP(lower); ip != nil {
		return isUnsafeSubtitleIP(ip)
	}
	return false
}

func validateSubtitleURL(raw string, allowPrivate bool) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return errors.New("subtitle URL must be a valid HTTP(S) URL without embedded credentials")
	}
	if !allowPrivate && isUnsafeSubtitleHost(u.Hostname()) {
		return errors.New("subtitle URL points to a local or private address")
	}
	return nil
}

func readSubtitleAtMost(r io.Reader, maxBytes int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > maxBytes {
		return nil, errSubtitlePayloadTooLarge
	}
	return b, nil
}
