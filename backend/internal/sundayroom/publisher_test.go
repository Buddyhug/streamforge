package sundayroom

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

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

	ack, err := (Publisher{Client: server.Client(), BaseURL: server.URL}).Publish(context.Background(), NewManifest("rev-8", "publish-8", time.Now().UTC(), nil), "secret")
	if err != nil || ack.Status != StatusAccepted {
		t.Fatalf("publish failed: ack=%+v err=%v", ack, err)
	}
}
