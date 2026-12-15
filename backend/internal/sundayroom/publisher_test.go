package sundayroom

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func serverURLHost(raw string) string {
	u, _ := url.Parse(raw)
	return u.Host
}

func TestPublisherSendsManifestAndAcceptsMatchingAck(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/manifest" || r.Header.Get("Idempotency-Key") != "publish-8" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
		var manifest Manifest
		if err := json.NewDecoder(r.Body).Decode(&manifest); err != nil || manifest.Revision != "rev-8" {
			t.Fatalf("unexpected manifest: %+v, err=%v", manifest, err)
		}
		_ = json.NewEncoder(w).Encode(Acknowledgement{Revision: "rev-8", Idempotency: "publish-8", Status: StatusAccepted})
	}))
	defer server.Close()

	client := &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
		mapped := req.Clone(req.Context())
		mapped.URL.Scheme = "https"
		mapped.URL.Host = serverURLHost(server.URL)
		return server.Client().Transport.RoundTrip(mapped)
	})}
	ack, err := (Publisher{Client: client, BaseURL: "https://room.example.com"}).Publish(context.Background(), NewManifest("rev-8", "publish-8", time.Now().UTC(), nil), "secret")
	if err != nil || ack.Status != StatusAccepted {
		t.Fatalf("publish failed: ack=%+v err=%v", ack, err)
	}
}
