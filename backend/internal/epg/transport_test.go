package epg

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDialCuratedDestinationRejectsPrivateDNSAnswers(t *testing.T) {
	originalLookup := lookupCuratedIPs
	lookupCuratedIPs = func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("127.0.0.1")}, nil
	}
	t.Cleanup(func() { lookupCuratedIPs = originalLookup })

	_, err := dialCuratedDestination(context.Background(), "tcp", "epg.example.com:443", false)
	if err == nil || !strings.Contains(err.Error(), "local or private") {
		t.Fatalf("expected private DNS answer to be rejected, got %v", err)
	}
}

func TestValidateCuratedURL(t *testing.T) {
	for _, raw := range []string{
		"http://127.0.0.1:8080/index.json",
		"http://epg.internal/index.json",
		"https://user:password@epg.example.com/index.json",
		"file:///etc/passwd",
	} {
		if err := validateCuratedURL(raw, false); err == nil {
			t.Errorf("expected %q to be rejected", raw)
		}
	}
	if err := validateCuratedURL("https://epg.example.com/index.json", false); err != nil {
		t.Fatalf("expected public curated EPG URL to be allowed, got %v", err)
	}
}

func TestCuratedClientRejectsUnsafeRedirect(t *testing.T) {
	client := newCuratedHTTPClient(false)
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/index.json", nil)
	if err := client.CheckRedirect(req, nil); err == nil || !strings.Contains(err.Error(), "local or private") {
		t.Fatalf("expected unsafe curated EPG redirect to be rejected, got %v", err)
	}
}

func TestReadCuratedAtMostRejectsOversizedResponse(t *testing.T) {
	if _, err := readCuratedAtMost(strings.NewReader("123456789"), 8); !errors.Is(err, errCuratedPayloadTooLarge) {
		t.Fatalf("expected oversized curated EPG response to be rejected, got %v", err)
	}
}
