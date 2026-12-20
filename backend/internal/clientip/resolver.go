package clientip

import (
	"fmt"
	"net"
	"net/http"
	"strings"
)

// DefaultTrustedProxyCIDRs covers local development and the Docker bridge
// networks used by the bundled reverse proxy. Deployments with a different
// proxy network should set TRUSTED_PROXY_CIDRS explicitly.
var DefaultTrustedProxyCIDRs = []string{
	"127.0.0.1/32",
	"::1/128",
	"172.16.0.0/12",
}

// Resolver extracts a client IP only when the direct peer is a configured
// trusted proxy. It is immutable after construction and safe for concurrent
// requests.
type Resolver struct {
	trusted []*net.IPNet
}

// NewResolver parses trusted proxy CIDRs. An empty list intentionally trusts no
// forwarding headers.
func NewResolver(cidrs []string) (*Resolver, error) {
	trusted := make([]*net.IPNet, 0, len(cidrs))
	for _, raw := range cidrs {
		cidr := strings.TrimSpace(raw)
		if cidr == "" {
			continue
		}
		_, network, err := net.ParseCIDR(cidr)
		if err != nil {
			return nil, fmt.Errorf("invalid trusted proxy CIDR %q: %w", cidr, err)
		}
		trusted = append(trusted, network)
	}
	return &Resolver{trusted: trusted}, nil
}

// NewDefaultResolver returns the safe local/Docker default.
func NewDefaultResolver() *Resolver {
	resolver, err := NewResolver(DefaultTrustedProxyCIDRs)
	if err != nil {
		panic(fmt.Sprintf("invalid default trusted proxy CIDR: %v", err))
	}
	return resolver
}

// ClientIP returns the request's direct peer unless that peer is trusted. For
// trusted proxies it walks X-Forwarded-For from right to left and returns the
// first untrusted address, preventing direct clients from spoofing a rate-limit
// identity with arbitrary forwarding headers.
func (r *Resolver) ClientIP(req *http.Request) string {
	remote := parseAddress(req.RemoteAddr)
	if remote == nil {
		return strings.TrimSpace(req.RemoteAddr)
	}
	if !r.isTrusted(remote) {
		return remote.String()
	}

	if forwarded := parseForwardedFor(req.Header.Get("X-Forwarded-For")); len(forwarded) > 0 {
		chain := append(forwarded, remote)
		for i := len(chain) - 1; i >= 0; i-- {
			if !r.isTrusted(chain[i]) {
				return chain[i].String()
			}
		}
		return forwarded[0].String()
	}
	if realIP := net.ParseIP(strings.TrimSpace(req.Header.Get("X-Real-IP"))); realIP != nil {
		return realIP.String()
	}
	return remote.String()
}

func (r *Resolver) isTrusted(ip net.IP) bool {
	for _, network := range r.trusted {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

func parseForwardedFor(raw string) []net.IP {
	parts := strings.Split(raw, ",")
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	ips := make([]net.IP, 0, len(parts))
	for _, part := range parts {
		ip := net.ParseIP(strings.TrimSpace(part))
		if ip == nil {
			return nil
		}
		ips = append(ips, ip)
	}
	return ips
}

func parseAddress(raw string) net.IP {
	address := strings.TrimSpace(raw)
	if host, _, err := net.SplitHostPort(address); err == nil {
		return net.ParseIP(host)
	}
	return net.ParseIP(address)
}
