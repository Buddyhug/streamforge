package metadata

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

const (
	metadataAPIHTTPTimeout       = 12 * time.Second
	metadataDatasetHTTPTimeout   = 90 * time.Second
	metadataJSONResponseMaxBytes = 4 << 20
	metadataDatasetMaxBodyBytes  = 64 << 20
	metadataDialTimeout          = 15 * time.Second
)

var errMetadataPayloadTooLarge = errors.New("metadata response too large")

var metadataCGNATCIDR = func() *net.IPNet {
	_, network, _ := net.ParseCIDR("100.64.0.0/10")
	return network
}()

var lookupMetadataIPs = func(ctx context.Context, host string) ([]net.IP, error) {
	return net.DefaultResolver.LookupIP(ctx, "ip", host)
}

func newMetadataHTTPClient(timeout time.Duration, allowPrivate bool) *http.Client {
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		transport = &http.Transport{}
	} else {
		transport = transport.Clone()
	}
	transport.Proxy = nil
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		return dialMetadataDestination(ctx, network, address, allowPrivate)
	}

	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("stopped after 5 redirects")
			}
			if req.URL == nil {
				return errors.New("redirect missing destination")
			}
			if err := validateMetadataURL(req.URL.String(), allowPrivate); err != nil {
				return fmt.Errorf("unsafe metadata redirect: %w", err)
			}
			return nil
		},
	}
}

func dialMetadataDestination(ctx context.Context, network, address string, allowPrivate bool) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("parse metadata destination address: %w", err)
	}
	if allowPrivate {
		return (&net.Dialer{Timeout: metadataDialTimeout, KeepAlive: 30 * time.Second}).DialContext(ctx, network, address)
	}
	if isUnsafeMetadataHost(host) {
		return nil, errors.New("metadata destination is local or private")
	}
	ips, err := lookupMetadataIPs(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("resolve metadata destination host: %w", err)
	}
	if len(ips) == 0 {
		return nil, errors.New("metadata destination host has no addresses")
	}

	dialer := &net.Dialer{Timeout: metadataDialTimeout, KeepAlive: 30 * time.Second}
	var lastErr error
	for _, ip := range ips {
		if isUnsafeMetadataIP(ip) {
			lastErr = errors.New("metadata destination resolved to a local or private address")
			continue
		}
		conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	if lastErr == nil {
		lastErr = errors.New("metadata destination has no permitted addresses")
	}
	return nil, lastErr
}

func isUnsafeMetadataIP(ip net.IP) bool {
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil && metadataCGNATCIDR != nil && metadataCGNATCIDR.Contains(ip4) {
		return true
	}
	return false
}

func isUnsafeMetadataHost(host string) bool {
	lower := strings.ToLower(strings.TrimSpace(host))
	if lower == "" || lower == "localhost" || strings.HasSuffix(lower, ".local") || strings.HasSuffix(lower, ".internal") {
		return true
	}
	if lower == "postgres" || lower == "redis" || lower == "backend" || lower == "frontend" || strings.HasPrefix(lower, "streamforge-") {
		return true
	}
	if ip := net.ParseIP(lower); ip != nil {
		return isUnsafeMetadataIP(ip)
	}
	return false
}

func validateMetadataURL(raw string, allowPrivate bool) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return errors.New("metadata URL must be a valid HTTP(S) URL without embedded credentials")
	}
	if !allowPrivate && isUnsafeMetadataHost(u.Hostname()) {
		return errors.New("metadata URL points to a local or private address")
	}
	return nil
}

func readMetadataAtMost(r io.Reader, maxBytes int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > maxBytes {
		return nil, errMetadataPayloadTooLarge
	}
	return b, nil
}

func decodeMetadataJSON(resp *http.Response, dst any) error {
	if resp == nil || resp.Body == nil {
		return errors.New("metadata response has no body")
	}
	defer resp.Body.Close()
	raw, err := readMetadataAtMost(resp.Body, metadataJSONResponseMaxBytes)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}
