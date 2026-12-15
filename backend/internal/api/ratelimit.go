package api

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// slidingRateLimiter tracks per-key request/failure counts in a sliding window.
type slidingRateLimiter struct {
	mu      sync.Mutex
	buckets map[string][]time.Time
	limit   int
	window  time.Duration
}

func newSlidingRateLimiter(limit int, window time.Duration) *slidingRateLimiter {
	return &slidingRateLimiter{
		buckets: make(map[string][]time.Time),
		limit:   limit,
		window:  window,
	}
}

// Allow checks whether key is currently under the rate limit without recording an event.
func (rl *slidingRateLimiter) Allow(key string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := time.Now()
	cutoff := now.Add(-rl.window)
	list := pruneTimes(rl.buckets[key], cutoff)
	if len(list) == 0 {
		delete(rl.buckets, key)
		return true
	}
	rl.buckets[key] = list
	return len(list) < rl.limit
}

// Record records a failed attempt for key and returns whether the key is now rate-limited.
func (rl *slidingRateLimiter) Record(key string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := time.Now()
	cutoff := now.Add(-rl.window)
	list := append(pruneTimes(rl.buckets[key], cutoff), now)
	rl.buckets[key] = list
	return len(list) >= rl.limit
}

// Reset clears recorded attempts for key (e.g. after a successful login).
func (rl *slidingRateLimiter) Reset(key string) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	delete(rl.buckets, key)
}

func pruneTimes(in []time.Time, cutoff time.Time) []time.Time {
	if len(in) == 0 {
		return nil
	}
	out := in[:0]
	for _, ts := range in {
		if ts.After(cutoff) {
			out = append(out, ts)
		}
	}
	return out
}

// nonceStore tracks consumed one-time OAuth state nonces with automatic TTL expiry.
type nonceStore struct {
	mu   sync.Mutex
	used map[string]time.Time
}

func newNonceStore() *nonceStore {
	return &nonceStore{used: make(map[string]time.Time)}
}

// Consume records a nonce and returns false if it was already consumed (replay).
func (ns *nonceStore) Consume(nonce string, ttl time.Duration) bool {
	if nonce == "" {
		return false
	}
	ns.mu.Lock()
	defer ns.mu.Unlock()
	now := time.Now()
	for k, exp := range ns.used {
		if now.After(exp) {
			delete(ns.used, k)
		}
	}
	if _, exists := ns.used[nonce]; exists {
		return false
	}
	ns.used[nonce] = now.Add(ttl)
	return true
}

func clientIPFromRequest(r *http.Request) string {
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		parts := strings.Split(xff, ",")
		if ip := strings.TrimSpace(parts[0]); ip != "" {
			return ip
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}
