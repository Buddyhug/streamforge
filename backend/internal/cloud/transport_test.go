package cloud

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDialCloudDestinationRejectsPrivateDNSAnswers(t *testing.T) {
	originalLookup := lookupCloudIPs
	lookupCloudIPs = func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("127.0.0.1")}, nil
	}
	t.Cleanup(func() { lookupCloudIPs = originalLookup })

	_, err := dialCloudDestination(context.Background(), "tcp", "cloud.example.com:443", false)
	if err == nil || !strings.Contains(err.Error(), "local or private") {
		t.Fatalf("expected private DNS answer to be rejected, got %v", err)
	}
}

func TestValidateCloudURL(t *testing.T) {
	for _, raw := range []string{
		"http://127.0.0.1:8080/cloud",
		"http://cloud.internal/cloud",
		"https://user:password@cloud.example.com/cloud",
		"file:///etc/passwd",
	} {
		if err := validateCloudURL(raw, false); err == nil {
			t.Errorf("expected %q to be rejected", raw)
		}
	}
	if err := validateCloudURL("https://cloud.example.com/cloud", false); err != nil {
		t.Fatalf("expected public cloud URL to be allowed, got %v", err)
	}
}

func TestCloudClientRejectsUnsafeRedirect(t *testing.T) {
	client := newCloudHTTPClient(false)
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/cloud", nil)
	if err := client.CheckRedirect(req, nil); err == nil || !strings.Contains(err.Error(), "local or private") {
		t.Fatalf("expected unsafe cloud redirect to be rejected, got %v", err)
	}
}

func TestReadCloudAtMostRejectsOversizedResponse(t *testing.T) {
	if _, err := readCloudAtMost(strings.NewReader("123456789"), 8); !errors.Is(err, errCloudPayloadTooLarge) {
		t.Fatalf("expected oversized cloud response to be rejected, got %v", err)
	}
}
