package epg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const curatedIndexMaxBytes = 4 << 20

var errCuratedPayloadTooLarge = errors.New("curated EPG response too large")

var lookupCuratedIPs = func(ctx context.Context, host string) ([]net.IP, error) {
	return net.DefaultResolver.LookupIP(ctx, "ip", host)
}

var curatedCGNATCIDR = func() *net.IPNet {
	_, network, _ := net.ParseCIDR("100.64.0.0/10")
	return network
}()

func newCuratedHTTPClient(allowPrivate bool) *http.Client {
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		transport = &http.Transport{}
	} else {
		transport = transport.Clone()
	}
	transport.Proxy = nil
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		return dialCuratedDestination(ctx, network, address, allowPrivate)
	}

	return &http.Client{
		Transport: transport,
		Timeout:   3 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("stopped after 5 redirects")
			}
			if req.URL == nil {
				return errors.New("redirect missing destination")
			}
			if err := validateCuratedURL(req.URL.String(), allowPrivate); err != nil {
				return fmt.Errorf("unsafe curated EPG redirect: %w", err)
			}
			return nil
		},
	}
}

func dialCuratedDestination(ctx context.Context, network, address string, allowPrivate bool) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("parse curated EPG destination address: %w", err)
	}
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	if allowPrivate {
		return dialer.DialContext(ctx, network, address)
	}
	if isUnsafeCuratedHost(host) {
		return nil, errors.New("curated EPG destination is local or private")
	}
	ips, err := lookupCuratedIPs(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("resolve curated EPG destination host: %w", err)
	}
	if len(ips) == 0 {
		return nil, errors.New("curated EPG destination host has no addresses")
	}

	var lastErr error
	for _, ip := range ips {
		if isUnsafeCuratedIP(ip) {
			lastErr = errors.New("curated EPG destination resolved to a local or private address")
			continue
		}
		conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	if lastErr == nil {
		lastErr = errors.New("curated EPG destination has no permitted addresses")
	}
	return nil, lastErr
}

func isUnsafeCuratedIP(ip net.IP) bool {
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil && curatedCGNATCIDR != nil && curatedCGNATCIDR.Contains(ip4) {
		return true
	}
	return false
}

func isUnsafeCuratedHost(host string) bool {
	lower := strings.ToLower(strings.TrimSpace(host))
	if lower == "" || lower == "localhost" || strings.HasSuffix(lower, ".local") || strings.HasSuffix(lower, ".internal") {
		return true
	}
	if lower == "postgres" || lower == "redis" || lower == "backend" || lower == "frontend" || strings.HasPrefix(lower, "streamforge-") {
		return true
	}
	if ip := net.ParseIP(lower); ip != nil {
		return isUnsafeCuratedIP(ip)
	}
	return false
}

func validateCuratedURL(raw string, allowPrivate bool) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return errors.New("curated EPG URL must be a valid HTTP(S) URL without embedded credentials")
	}
	if !allowPrivate && isUnsafeCuratedHost(u.Hostname()) {
		return errors.New("curated EPG URL points to a local or private address")
	}
	return nil
}

func readCuratedAtMost(r io.Reader, maxBytes int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > maxBytes {
		return nil, errCuratedPayloadTooLarge
	}
	return b, nil
}

func decodeCuratedIndex(resp *http.Response, dst *CuratedCatalogIndex) error {
	if resp == nil || resp.Body == nil {
		return errors.New("curated EPG response has no body")
	}
	defer resp.Body.Close()
	raw, err := readCuratedAtMost(resp.Body, curatedIndexMaxBytes)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}
