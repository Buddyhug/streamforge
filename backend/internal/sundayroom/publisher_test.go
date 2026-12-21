package sundayroom

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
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

func TestPublisherRetriesWithSameIdempotencyKey(t *testing.T) {
	attempts := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if r.Header.Get("Idempotency-Key") != "publish-retry" {
			t.Fatalf("missing stable idempotency key")
		}
		if attempts == 1 {
			http.Error(w, "temporary failure", http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(Acknowledgement{Revision: "rev-retry", Idempotency: "publish-retry", Status: StatusAccepted})
	}))
	defer server.Close()
	client := &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
		mapped := req.Clone(req.Context())
		mapped.URL.Scheme = "https"
		mapped.URL.Host = serverURLHost(server.URL)
		return server.Client().Transport.RoundTrip(mapped)
	})}
	ack, err := (Publisher{Client: client, BaseURL: "https://room.example.com"}).PublishWithRetry(context.Background(), NewManifest("rev-retry", "publish-retry", time.Now().UTC(), nil), "", 2, 0)
	if err != nil || ack.Status != StatusAccepted || attempts != 2 {
		t.Fatalf("retry failed: ack=%+v attempts=%d err=%v", ack, attempts, err)
	}
}

func TestPublisherRejectsOversizedAcknowledgement(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"revision":"rev-oversized","status":"accepted","idempotency_key":"publish-oversized","message":"` + strings.Repeat("x", maxAcknowledgementBodyBytes) + `"}`))
	}))
	defer server.Close()
	client := &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
		mapped := req.Clone(req.Context())
		mapped.URL.Scheme = "https"
		mapped.URL.Host = serverURLHost(server.URL)
		return server.Client().Transport.RoundTrip(mapped)
	})}
	_, err := (Publisher{Client: client, BaseURL: "https://room.example.com"}).Publish(context.Background(), NewManifest("rev-oversized", "publish-oversized", time.Now().UTC(), nil), "")
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("expected oversized acknowledgement to be rejected, got %v", err)
	}
}
