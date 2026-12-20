package notify

import (
	"context"
	"net"
	"strings"
	"testing"
)

func TestDialNotifyDestinationRejectsPrivateDNSAnswers(t *testing.T) {
	originalLookup := lookupNotifyIPs
	lookupNotifyIPs = func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("127.0.0.1")}, nil
	}
	t.Cleanup(func() { lookupNotifyIPs = originalLookup })

	_, err := dialNotifyDestination(context.Background(), "tcp", "alerts.example.com:443")
	if err == nil || !strings.Contains(err.Error(), "local or private") {
		t.Fatalf("expected private DNS answer to be rejected, got %v", err)
	}
}

func TestIsUnsafeNotifyIP(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "10.0.0.8", "169.254.1.1", "::1", "fc00::1", "0.0.0.0"} {
		if !isUnsafeNotifyIP(net.ParseIP(raw)) {
			t.Errorf("expected %s to be unsafe", raw)
		}
	}
	if isUnsafeNotifyIP(net.ParseIP("8.8.8.8")) {
		t.Fatal("expected public address to be allowed")
	}
}
