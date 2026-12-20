package aed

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

func TestDialSportsDestinationRejectsPrivateDNSAnswers(t *testing.T) {
	originalLookup := lookupSportsIPs
	lookupSportsIPs = func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("127.0.0.1")}, nil
	}
	t.Cleanup(func() { lookupSportsIPs = originalLookup })

	_, err := dialSportsDestination(context.Background(), "tcp", "sports.example.com:443", false)
	if err == nil || !strings.Contains(err.Error(), "local or private") {
		t.Fatalf("expected private DNS answer to be rejected, got %v", err)
	}
}

func TestValidateSportsURL(t *testing.T) {
	for _, raw := range []string{
		"http://127.0.0.1:8080/events",
		"http://sports.internal/events",
		"https://user:password@sports.example.com/events",
		"file:///etc/passwd",
	} {
		if err := validateSportsURL(raw, false); err == nil {
			t.Errorf("expected %q to be rejected", raw)
		}
	}
	if err := validateSportsURL("https://sports.example.com/events", false); err != nil {
		t.Fatalf("expected public sports URL to be allowed, got %v", err)
	}
}

func TestSportsClientRejectsUnsafeRedirect(t *testing.T) {
	client := newSportsHTTPClient(false)
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/events", nil)
	if err := client.CheckRedirect(req, nil); err == nil || !strings.Contains(err.Error(), "local or private") {
		t.Fatalf("expected unsafe sports redirect to be rejected, got %v", err)
	}
}

func TestReadSportsAtMostRejectsOversizedResponse(t *testing.T) {
	if _, err := readSportsAtMost(strings.NewReader("123456789"), 8); !errors.Is(err, errSportsPayloadTooLarge) {
		t.Fatalf("expected oversized sports response to be rejected, got %v", err)
	}
}

func TestTheSportsDBProviderFetchEventsWithInjectedClient(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/json/3/eventsday.php" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"events":[{"strEvent":"Team A vs Team B","strLeague":"Test League","strHomeTeam":"Team A","strAwayTeam":"Team B","dateEvent":"2026-12-20","strTime":"19:30:00","strVenue":"Test Arena"}]}`))
	}))
	defer server.Close()

	provider := NewTheSportsDBProvider("", "")
	defer provider.Close()
	provider.BaseURL = server.URL
	provider.SetHTTPClientForTests(server.Client())

	events, err := provider.FetchEvents(context.Background(), "", time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("FetchEvents failed: %v", err)
	}
	if len(events) != 1 || events[0].Title != "Team A vs Team B" || events[0].Venue != "Test Arena" {
		t.Fatalf("unexpected sports events: %+v", events)
	}
}
