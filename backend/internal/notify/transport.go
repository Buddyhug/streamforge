package notify

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"
)

const (
	notifyHTTPTimeout = 10 * time.Second
	notifyDialTimeout = 10 * time.Second
)

var lookupNotifyIPs = func(ctx context.Context, host string) ([]net.IP, error) {
	return net.DefaultResolver.LookupIP(ctx, "ip", host)
}

// newNotifyHTTPClient bounds webhook calls and prevents DNS answers from
// directing the server into loopback, private, link-local, or unspecified
// networks. The dialer connects to the validated IP rather than resolving the
// hostname again after the policy check.
func newNotifyHTTPClient() *http.Client {
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		transport = &http.Transport{}
	} else {
		transport = transport.Clone()
	}
	// Do not let an environment-configured proxy bypass destination policy.
	transport.Proxy = nil
	transport.DialContext = dialNotifyDestination
	return &http.Client{Transport: transport, Timeout: notifyHTTPTimeout}
}

func dialNotifyDestination(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("parse destination address: %w", err)
	}
	ips, err := lookupNotifyIPs(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("resolve destination host: %w", err)
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("destination host has no addresses")
	}

	dialer := &net.Dialer{Timeout: notifyDialTimeout, KeepAlive: 30 * time.Second}
	var lastErr error
	for _, ip := range ips {
		if isUnsafeNotifyIP(ip) {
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

func isUnsafeNotifyIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()
}
