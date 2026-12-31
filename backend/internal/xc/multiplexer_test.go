package xc

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/iotest"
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

func TestFiniteStreamDrainsQueueAndSkipsManifest(t *testing.T) {
	const payload = "\x47\x40\x00\x10final packet\x00\xff"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/opaque":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = w.Write([]byte("#EXTM3U\npart.ts\n"))
			return
		case "/generic":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write([]byte("#EXTM3U\nrelative.ts\n"))
			return
		}
		w.Header().Set("Content-Type", "video/mp2t")
		_, _ = w.Write([]byte(payload))
	}))
	defer upstream.Close()
	mux := NewStreamMultiplexer()
	defer mux.Close()
	for i := 0; i < 20; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/fixture.ts", nil)
		err := mux.ServeStream(rec, req, "test", []string{upstream.URL + "/opaque", upstream.URL + "/generic", upstream.URL + "/video"})
		cancel()
		if err != nil || rec.Body.String() != payload {
			t.Fatalf("iteration %d lost or mixed stream data", i)
		}
	}
}

func TestRelayPrefixAcrossReads(t *testing.T) {
	body := bufio.NewReader(iotest.OneByteReader(strings.NewReader("#EXTM3U\nsegment.ts")))
	if canRelayPayload(body) {
		t.Fatal("accepted a playlist split across reads")
	}
	body = bufio.NewReader(iotest.OneByteReader(strings.NewReader("\x47\x40\x00\x10")))
	if !canRelayPayload(body) || body.Buffered() != 1 {
		t.Fatal("expected immediate acceptance after a single TS sync byte")
	}
}
