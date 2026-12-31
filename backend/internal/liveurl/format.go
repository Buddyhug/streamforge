// Package liveurl handles live format selection independently of provider secrets.
package liveurl

import (
	"net/url"
	"strings"
)

const (
	Generated = "xc"
	TS        = "ts"
	HLS       = "m3u8"
	Unknown   = "unknown"
)

// FixedKind infers only a path hint. Never inspect a token or a query value
// for an extension, and never infer permission to rewrite from a path.
func FixedKind(raw string) string {
	u, err := url.Parse(raw)
	if err == nil {
		path := strings.ToLower(u.Path)
		switch {
		case strings.HasSuffix(path, ".m3u8"):
			return HLS
		case strings.HasSuffix(path, ".ts"):
			return TS
		}
	}
	return Unknown
}

// Select resolves a single candidate, including backups. An omitted extension
// preserves the original URL for legacy short links. A relay that only copies
// bytes cannot serve relative HLS playlists or keep child URLs private.
func Select(raw, kind, requested string, proxy bool) (string, bool) {
	if requested != "" && requested != TS && requested != HLS {
		return "", false
	}
	if kind == Unknown {
		kind = FixedKind(raw)
	}
	if proxy && (requested == HLS || kind == HLS) {
		return "", false
	}
	if kind == Generated && requested == HLS {
		// Only generated XC links can have their final suffix swapped.
		if !strings.HasSuffix(raw, ".ts") || strings.ContainsAny(raw, "?#") {
			return "", false
		}
		return strings.TrimSuffix(raw, ".ts") + ".m3u8", true
	}
	if (kind == HLS || kind == TS) && requested != "" && requested != kind {
		return "", false
	}
	return raw, raw != ""
}
