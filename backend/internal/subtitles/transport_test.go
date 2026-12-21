package subtitles

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
)

func TestDialSubtitleDestinationRejectsPrivateDNSAnswers(t *testing.T) {
	originalLookup := lookupSubtitleIPs
	lookupSubtitleIPs = func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("127.0.0.1")}, nil
	}
	t.Cleanup(func() { lookupSubtitleIPs = originalLookup })

	_, err := dialSubtitleDestination(context.Background(), "tcp", "subtitles.example.com:443")
	if err == nil || !strings.Contains(err.Error(), "local or private") {
		t.Fatalf("expected private DNS answer to be rejected, got %v", err)
	}
}

func TestValidateSubtitleURL(t *testing.T) {
	for _, raw := range []string{
		"http://127.0.0.1:8080/subtitle.srt",
		"http://metadata.internal/subtitle.srt",
		"https://user:password@cdn.example.com/subtitle.srt",
		"file:///etc/passwd",
	} {
		if err := validateSubtitleURL(raw, false); err == nil {
			t.Errorf("expected %q to be rejected", raw)
		}
	}
	if err := validateSubtitleURL("https://cdn.example.com/subtitle.srt", false); err != nil {
		t.Fatalf("expected public subtitle URL to be allowed, got %v", err)
	}
}

func TestReadSubtitleAtMostRejectsOversizedResponse(t *testing.T) {
	if _, err := readSubtitleAtMost(strings.NewReader("123456789"), 8); !errors.Is(err, errSubtitlePayloadTooLarge) {
		t.Fatalf("expected oversized subtitle response to be rejected, got %v", err)
	}
}
