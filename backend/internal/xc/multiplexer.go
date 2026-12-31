package xc

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// TunerStreamInfo describes one active shared upstream tuner connection.
type TunerStreamInfo struct {
	StreamKey    string    `json:"stream_key"`
	ChannelName  string    `json:"channel_name"`
	Viewers      int       `json:"viewers"`
	BytesRelayed int64     `json:"bytes_relayed"`
	StartedAt    time.Time `json:"started_at"`
}

// MultiplexerSnapshot reports real-time shared-tuner usage and upstream connections saved.
type MultiplexerSnapshot struct {
	ActiveTuners     int               `json:"active_tuners"`
	TotalViewers     int               `json:"total_viewers"`
	ConnectionsSaved int               `json:"connections_saved"`
	Streams          []TunerStreamInfo `json:"streams"`
}

type subscriber struct {
	ch     chan []byte
	closed atomic.Bool
}

type sharedTuner struct {
	key          string
	channelName  string
	startedAt    time.Time
	contentType  string
	bytesRelayed atomic.Int64

	mu          sync.Mutex
	subs        map[*subscriber]struct{}
	ready       chan struct{}
	startErr    error
	cancelUp    context.CancelFunc
	graceTimer  *time.Timer
	stopped     bool
}

// StreamMultiplexer shares a single upstream HTTP stream connection across multiple concurrent
// downstream viewers watching the same live channel, saving provider connection slots.
type StreamMultiplexer struct {
	mu          sync.Mutex
	tuners      map[string]*sharedTuner
	httpClient  *http.Client
	gracePeriod time.Duration
}

// NewStreamMultiplexer creates a StreamMultiplexer with a 3-second idle grace period.
func NewStreamMultiplexer() *StreamMultiplexer {
	return &StreamMultiplexer{
		tuners:      make(map[string]*sharedTuner),
		httpClient:  &http.Client{}, // live streams governed by upstream context cancellation
		gracePeriod: 3 * time.Second,
	}
}

// Close shuts down all active shared tuners cleanly.
func (m *StreamMultiplexer) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, t := range m.tuners {
		t.mu.Lock()
		if t.graceTimer != nil {
			t.graceTimer.Stop()
		}
		if t.cancelUp != nil {
			t.cancelUp()
		}
		t.stopped = true
		t.mu.Unlock()
		delete(m.tuners, k)
	}
}

// Snapshot returns live telemetry about active shared tuners and connections saved.
func (m *StreamMultiplexer) Snapshot() MultiplexerSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()

	snap := MultiplexerSnapshot{
		Streams: make([]TunerStreamInfo, 0, len(m.tuners)),
	}
	for _, t := range m.tuners {
		t.mu.Lock()
		vCount := len(t.subs)
		t.mu.Unlock()
		if vCount == 0 {
			continue
		}
		snap.ActiveTuners++
		snap.TotalViewers += vCount
		snap.Streams = append(snap.Streams, TunerStreamInfo{
			StreamKey:    t.key[:12],
			ChannelName:  t.channelName,
			Viewers:      vCount,
			BytesRelayed: t.bytesRelayed.Load(),
			StartedAt:    t.startedAt,
		})
	}
	if snap.TotalViewers > snap.ActiveTuners {
		snap.ConnectionsSaved = snap.TotalViewers - snap.ActiveTuners
	}
	return snap
}

func streamKeyFor(candidates []string) string {
	sum := sha256.Sum256([]byte(candidates[0]))
	return hex.EncodeToString(sum[:])
}

// ServeStream attaches the HTTP response writer to an existing shared tuner for candidates[0]
// or opens a new upstream connection (trying failover candidates in order) and fans chunks out.
func (m *StreamMultiplexer) ServeStream(
	w http.ResponseWriter,
	r *http.Request,
	channelName string,
	candidates []string,
) error {
	if len(candidates) == 0 {
		return errors.New("no upstream candidates")
	}
	key := streamKeyFor(candidates)

	sub := &subscriber{ch: make(chan []byte, 64)}

	m.mu.Lock()
	t, exists := m.tuners[key]
	if exists {
		t.mu.Lock()
		if t.stopped {
			exists = false
		} else {
			if t.graceTimer != nil {
				t.graceTimer.Stop()
				t.graceTimer = nil
			}
			t.subs[sub] = struct{}{}
		}
		t.mu.Unlock()
	}
	if !exists {
		upCtx, cancelUp := context.WithCancel(context.Background())
		t = &sharedTuner{
			key:         key,
			channelName: channelName,
			startedAt:   time.Now().UTC(),
			subs:        map[*subscriber]struct{}{sub: {}},
			ready:       make(chan struct{}),
			cancelUp:    cancelUp,
		}
		m.tuners[key] = t
		go m.pumpUpstream(upCtx, t, candidates, r.Header.Get("User-Agent"))
	}
	m.mu.Unlock()

	defer m.detach(t, sub)

	// Wait for upstream connection to become ready (or fail, or client to cancel)
	select {
	case <-r.Context().Done():
		return r.Context().Err()
	case <-t.ready:
		if t.startErr != nil {
			return t.startErr
		}
	}

	ct := t.contentType
	if ct == "" {
		ct = "video/mp2t"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-StreamForge-Shared-Tuner", "active")
	w.WriteHeader(http.StatusOK)

	flusher, _ := w.(http.Flusher)

	for {
		select {
		case <-r.Context().Done():
			return nil
		case chunk, ok := <-sub.ch:
			if !ok {
				return nil
			}
			if _, err := w.Write(chunk); err != nil {
				return nil
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}

// Some origins label HLS playlists as generic binary data. Peek only while
// the marker still matches, so a TS sync byte is enough to start playback.
// Read from this same buffer afterwards to preserve every byte.
func canRelayPayload(body *bufio.Reader) bool {
	const marker = "#EXTM3U"
	for i := 0; i < len(marker); i++ {
		prefix, err := body.Peek(i + 1)
		if err != nil {
			return false
		}
		if prefix[i] != marker[i] {
			return true
		}
	}
	return false
}

func (m *StreamMultiplexer) pumpUpstream(ctx context.Context, t *sharedTuner, candidates []string, ua string) {
	var resp *http.Response
	var body *bufio.Reader
	for _, target := range candidates {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			continue
		}
		if ua != "" {
			req.Header.Set("User-Agent", ua)
		} else {
			req.Header.Set("User-Agent", "StreamForge-SharedTuner/1.0")
		}
		tryResp, err := m.httpClient.Do(req)
		if err == nil && tryResp.StatusCode >= 200 && tryResp.StatusCode < 300 &&
			!strings.Contains(strings.ToLower(tryResp.Header.Get("Content-Type")), "mpegurl") {
			body = bufio.NewReader(tryResp.Body)
			if canRelayPayload(body) {
				resp = tryResp
				break
			}
		}
		if tryResp != nil {
			_ = tryResp.Body.Close()
		}
	}

	if resp == nil {
		t.startErr = errors.New("upstream stream unavailable")
		close(t.ready)
		m.removeTuner(t)
		return
	}
	t.contentType = resp.Header.Get("Content-Type")
	close(t.ready)
	defer resp.Body.Close()
	defer m.removeTuner(t)

	buf := make([]byte, 32*1024)
	for {
		n, err := body.Read(buf)
		if n > 0 {
			t.bytesRelayed.Add(int64(n))
			pkt := make([]byte, n)
			copy(pkt, buf[:n])

			t.mu.Lock()
			for sub := range t.subs {
				if sub.closed.Load() {
					continue
				}
				// Non-blocking send: slow viewer drops frame instead of stalling other TVs.
				select {
				case sub.ch <- pkt:
				default:
				}
			}
			t.mu.Unlock()
		}
		if err != nil {
			if err != io.EOF {
				return
			}
			return
		}
	}
}

func (m *StreamMultiplexer) detach(t *sharedTuner, sub *subscriber) {
	sub.closed.Store(true)
	t.mu.Lock()
	delete(t.subs, sub)
	remaining := len(t.subs)
	if remaining == 0 && !t.stopped {
		grace := m.gracePeriod
		if grace <= 0 {
			t.stopped = true
			if t.cancelUp != nil {
				t.cancelUp()
			}
		} else {
			t.graceTimer = time.AfterFunc(grace, func() {
				m.mu.Lock()
				t.mu.Lock()
				if len(t.subs) == 0 && !t.stopped {
					t.stopped = true
					if t.cancelUp != nil {
						t.cancelUp()
					}
					delete(m.tuners, t.key)
				}
				t.mu.Unlock()
				m.mu.Unlock()
			})
		}
	}
	t.mu.Unlock()
}

func (m *StreamMultiplexer) removeTuner(t *sharedTuner) {
	m.mu.Lock()
	t.mu.Lock()
	t.stopped = true
	// Only the pump sends to these queues. Closing them after its last
	// write lets each viewer drain queued data before seeing EOF.
	for sub := range t.subs {
		close(sub.ch)
	}
	if t.graceTimer != nil {
		t.graceTimer.Stop()
		t.graceTimer = nil
	}
	if cur, ok := m.tuners[t.key]; ok && cur == t {
		delete(m.tuners, t.key)
	}
	t.mu.Unlock()
	m.mu.Unlock()
}
