package xc

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSharedTunerMultiplexerSharesSingleUpstreamConnection(t *testing.T) {
	var upstreamHits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		w.Header().Set("Content-Type", "video/mp2t")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		for i := 0; i < 40; i++ {
			select {
			case <-r.Context().Done():
				return
			default:
				_, _ = w.Write([]byte("TS-PACKET-DATA-0123456789"))
				if flusher != nil {
					flusher.Flush()
				}
				time.Sleep(15 * time.Millisecond)
			}
		}
	}))
	defer upstream.Close()

	mux := NewStreamMultiplexer()
	mux.gracePeriod = 50 * time.Millisecond
	defer mux.Close()

	var wg sync.WaitGroup
	var bytes1, bytes2 int
	var snapDuring MultiplexerSnapshot

	for i := 0; i < 2; i++ {
		wg.Add(1)
		idx := i
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 220*time.Millisecond)
			defer cancel()
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/live/u/p/1.ts", nil).WithContext(ctx)
			_ = mux.ServeStream(rec, req, "ESPN HD", []string{upstream.URL + "/stream.ts"})
			if idx == 0 {
				bytes1 = rec.Body.Len()
			} else {
				bytes2 = rec.Body.Len()
			}
		}()
	}

	time.Sleep(90 * time.Millisecond)
	snapDuring = mux.Snapshot()
	wg.Wait()

	if hits := upstreamHits.Load(); hits != 1 {
		t.Fatalf("expected exactly 1 upstream connection shared by 2 viewers, got %d", hits)
	}
	if bytes1 == 0 || bytes2 == 0 {
		t.Fatalf("expected both viewers to receive stream data, got bytes1=%d bytes2=%d", bytes1, bytes2)
	}
	if snapDuring.ActiveTuners != 1 || snapDuring.TotalViewers != 2 || snapDuring.ConnectionsSaved != 1 {
		t.Fatalf("expected 1 active tuner / 2 viewers / 1 connection saved, got %+v", snapDuring)
	}
}

func TestSharedTunerMultiplexerDeliversFinitePayload(t *testing.T) {
	const payload = "MOCK-TS-STREAM-PAYLOAD"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp2t")
		_, _ = w.Write([]byte(payload))
	}))
	defer upstream.Close()

	mux := NewStreamMultiplexer()
	defer mux.Close()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/live/u/p/1.ts", nil)
	if err := mux.ServeStream(rec, req, "ESPN HD", []string{upstream.URL + "/stream.ts"}); err != nil {
		t.Fatalf("ServeStream returned error: %v", err)
	}
	if got := rec.Body.String(); got != payload {
		t.Fatalf("expected finite payload %q, got %q", payload, got)
	}
}
