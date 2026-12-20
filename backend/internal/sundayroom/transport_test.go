package sundayroom

import (
	"context"
	"net"
	"strings"
	"testing"
)

func TestDialPublisherDestinationRejectsPrivateDNSAnswers(t *testing.T) {
	originalLookup := lookupPublisherIPs
	lookupPublisherIPs = func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("127.0.0.1")}, nil
	}
	t.Cleanup(func() { lookupPublisherIPs = originalLookup })

	_, err := dialPublisherDestination(context.Background(), "tcp", "room.example.com:443")
	if err == nil || !strings.Contains(err.Error(), "local or private") {
		t.Fatalf("expected private DNS answer to be rejected, got %v", err)
	}
}

func TestIsUnsafePublisherIP(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "10.0.0.8", "169.254.1.1", "::1", "fc00::1", "0.0.0.0"} {
		if !isUnsafePublisherIP(net.ParseIP(raw)) {
			t.Errorf("expected %s to be unsafe", raw)
		}
	}
	if isUnsafePublisherIP(net.ParseIP("8.8.8.8")) {
		t.Fatal("expected public address to be allowed")
	}
}
