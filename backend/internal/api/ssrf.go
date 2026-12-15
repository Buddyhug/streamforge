package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var errBlockedPrivateHost = errors.New("access to private, loopback, or link-local network addresses is blocked")

var cgnatCIDR = func() *net.IPNet {
	_, n, _ := net.ParseCIDR("100.64.0.0/10")
	return n
}()

// isDisallowedIP returns true for loopback, RFC1918 private, link-local (AWS/GCP metadata 169.254.169.254),
// CGNAT, multicast, unspecified, or IPv6 unique-local addresses.
func isDisallowedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil && cgnatCIDR != nil && cgnatCIDR.Contains(ip4) {
		return true
	}
	return false
}

// isPrivateHost performs fast lexical + IP check on a hostname before dialing.
func isPrivateHost(host string) bool {
	lower := strings.ToLower(strings.TrimSpace(host))
	if lower == "" || lower == "localhost" || strings.HasSuffix(lower, ".local") || strings.HasSuffix(lower, ".internal") {
		return true
	}
	// Block known Docker compose internal service names
	if lower == "postgres" || lower == "redis" || lower == "backend" || lower == "frontend" ||
		strings.HasPrefix(lower, "streamforge-") {
		return true
	}
	if ip := net.ParseIP(lower); ip != nil {
		return isDisallowedIP(ip)
	}
	return false
}

// newSSRFSafeHTTPClient creates a pooled *http.Client that resolves DNS inside DialContext,
// blocks all private/loopback/link-local/metadata IPs (preventing DNS rebinding),
// and re-validates every redirect hop. When allowPrivate is true (unit tests only), private hosts are allowed.
func newSSRFSafeHTTPClient(timeout time.Duration, allowPrivate bool) *http.Client {
	dialer := &net.Dialer{
		Timeout:   15 * time.Second,
		KeepAlive: 30 * time.Second,
	}

	tr := &http.Transport{
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   20,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 2 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if allowPrivate {
				return dialer.DialContext(ctx, network, addr)
			}
			if isPrivateHost(host) {
				return nil, errBlockedPrivateHost
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil || len(ips) == 0 {
				return nil, fmt.Errorf("resolving host %s: %w", host, err)
			}
			for _, ipAddr := range ips {
				if isDisallowedIP(ipAddr.IP) {
					return nil, errBlockedPrivateHost
				}
			}
			// Dial the first verified IP directly to prevent TOCTOU DNS rebinding.
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
		},
	}

	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("stopped after 5 redirects")
			}
			if req.URL == nil || (req.URL.Scheme != "http" && req.URL.Scheme != "https") {
				return errors.New("unsupported redirect scheme")
			}
			if !allowPrivate && isPrivateHost(req.URL.Hostname()) {
				return errBlockedPrivateHost
			}
			return nil
		},
	}
}

func validateExternalURL(rawURL string, allowPrivate bool) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, errors.New("url must be a valid http(s) URL")
	}
	if !allowPrivate && isPrivateHost(parsed.Hostname()) {
		return nil, errBlockedPrivateHost
	}
	return parsed, nil
}
