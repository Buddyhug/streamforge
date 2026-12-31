package liveurl

import "testing"

func TestSelect(t *testing.T) {
	const ts = "https://example.invalid/base/live/a%20b/c%2Fd/101.ts"
	const hls = "https://example.invalid/base/live/a%20b/c%2Fd/101.m3u8"
	const fixed = "https://example.invalid/fixed.M3U8?x=a%2Bb&path=alt.ts"
	const opaque = "https://example.invalid/feed?x=.m3u8"
	for _, test := range []struct {
		label, raw, kind, request string
		proxy                     bool
		want                      string
	}{
		{"generated HLS", ts, Generated, HLS, false, hls},
		{"generated TS", ts, Generated, TS, false, ts},
		{"TS relay", ts, Generated, TS, true, ts},
		{"no HLS relay", ts, Generated, HLS, true, ""},
		{"legacy fixed", ts, Unknown, HLS, false, ""},
		{"fixed XC-shaped URL", ts, TS, HLS, false, ""},
		{"signed", fixed, FixedKind(fixed), HLS, false, fixed},
		{"wrong fixed format", fixed, FixedKind(fixed), TS, false, ""},
		{"short link", fixed, HLS, "", false, fixed},
		{"fixed HLS relay", fixed, HLS, "", true, ""},
		{"opaque", opaque, FixedKind(opaque), TS, false, opaque},
		{"signed cannot be generated", ts + "?sig=.ts", Generated, HLS, false, ""},
		{"unsupported", ts, Generated, "mp4", false, ""},
	} {
		t.Run(test.label, func(t *testing.T) {
			got, ok := Select(test.raw, test.kind, test.request, test.proxy)
			if ok != (test.want != "") || got != test.want {
				t.Fatal("unexpected live URL or format decision")
			}
		})
	}
}
