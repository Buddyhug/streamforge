package sundayroom

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"
)

const (
	publisherHTTPTimeout = 30 * time.Second
	publisherDialTimeout = 10 * time.Second
)

var lookupPublisherIPs = func(ctx context.Context, host string) ([]net.IP, error) {
	return net.DefaultResolver.LookupIP(ctx, "ip", host)
}

// newPublisherHTTPClient bounds destination calls and protects the default
// transport from DNS answers that point at loopback, private, or link-local
// networks. The dialer connects to the already-validated IP rather than
// resolving the hostname again after the policy check.
func newPublisherHTTPClient() *http.Client {
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		transport = &http.Transport{}
	} else {
		transport = transport.Clone()
	}
	// Do not let an environment-configured forward proxy bypass the resolved
	// destination policy below.
	transport.Proxy = nil
	transport.DialContext = dialPublisherDestination
	return &http.Client{Transport: transport, Timeout: publisherHTTPTimeout}
}

func dialPublisherDestination(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("parse destination address: %w", err)
	}
	ips, err := lookupPublisherIPs(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("resolve destination host: %w", err)
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("destination host has no addresses")
	}

	dialer := &net.Dialer{Timeout: publisherDialTimeout, KeepAlive: 30 * time.Second}
	var lastErr error
	for _, ip := range ips {
		if isUnsafePublisherIP(ip) {
			lastErr = fmt.Errorf("destination resolved to a local or private address")
			continue
		}
		conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("destination has no permitted addresses")
	}
	return nil, lastErr
}

func isUnsafePublisherIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()
}
