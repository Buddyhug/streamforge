package clientip

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestResolverIgnoresForwardingHeadersFromUntrustedPeer(t *testing.T) {
	resolver, err := NewResolver([]string{"127.0.0.1/32"})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "198.51.100.42:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.7")
	req.Header.Set("X-Real-IP", "203.0.113.8")

	if got := resolver.ClientIP(req); got != "198.51.100.42" {
		t.Fatalf("client IP = %q, want direct peer", got)
	}
}

func TestResolverWalksTrustedForwardingChain(t *testing.T) {
	resolver, err := NewResolver([]string{"172.16.0.0/12"})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "172.18.0.4:8080"
	req.Header.Set("X-Forwarded-For", "198.51.100.42, 172.18.0.5")

	if got := resolver.ClientIP(req); got != "198.51.100.42" {
		t.Fatalf("client IP = %q, want forwarded client IP", got)
	}
}

func TestResolverUsesRealIPWhenTrustedProxyOmitsForwardedFor(t *testing.T) {
	resolver, err := NewResolver([]string{"127.0.0.1/32"})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "127.0.0.1:8080"
	req.Header.Set("X-Real-IP", "2001:db8::42")

	if got := resolver.ClientIP(req); got != "2001:db8::42" {
		t.Fatalf("client IP = %q, want X-Real-IP", got)
	}
}

func TestResolverFallsBackFromMalformedForwardedFor(t *testing.T) {
	resolver, err := NewResolver([]string{"127.0.0.1/32"})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "127.0.0.1:8080"
	req.Header.Set("X-Forwarded-For", "not-an-ip")
	req.Header.Set("X-Real-IP", "203.0.113.8")

	if got := resolver.ClientIP(req); got != "203.0.113.8" {
		t.Fatalf("client IP = %q, want valid X-Real-IP fallback", got)
	}
}

func TestNewResolverRejectsInvalidCIDR(t *testing.T) {
	if _, err := NewResolver([]string{"not-a-cidr"}); err == nil {
		t.Fatal("expected invalid CIDR error")
	}
}
