package metadata

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDialMetadataDestinationRejectsPrivateDNSAnswers(t *testing.T) {
	originalLookup := lookupMetadataIPs
	lookupMetadataIPs = func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("127.0.0.1")}, nil
	}
	t.Cleanup(func() { lookupMetadataIPs = originalLookup })

	_, err := dialMetadataDestination(context.Background(), "tcp", "metadata.example.com:443", false)
	if err == nil || !strings.Contains(err.Error(), "local or private") {
		t.Fatalf("expected private DNS answer to be rejected, got %v", err)
	}
}

func TestValidateMetadataURL(t *testing.T) {
	for _, raw := range []string{
		"http://127.0.0.1:8080/metadata",
		"http://metadata.internal/metadata",
		"https://user:password@api.example.com/metadata",
		"file:///etc/passwd",
	} {
		if err := validateMetadataURL(raw, false); err == nil {
			t.Errorf("expected %q to be rejected", raw)
		}
	}
	if err := validateMetadataURL("https://api.example.com/metadata", false); err != nil {
		t.Fatalf("expected public metadata URL to be allowed, got %v", err)
	}
}

func TestMetadataClientRejectsUnsafeRedirect(t *testing.T) {
	client := newMetadataHTTPClient(12*time.Second, false)
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/metadata", nil)
	if err := client.CheckRedirect(req, nil); err == nil || !strings.Contains(err.Error(), "local or private") {
		t.Fatalf("expected unsafe metadata redirect to be rejected, got %v", err)
	}
}

func TestReadMetadataAtMostRejectsOversizedResponse(t *testing.T) {
	if _, err := readMetadataAtMost(strings.NewReader("123456789"), 8); !errors.Is(err, errMetadataPayloadTooLarge) {
		t.Fatalf("expected oversized metadata response to be rejected, got %v", err)
	}
}
