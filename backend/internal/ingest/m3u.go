package ingest

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
)

// ParsedChannel represents a single channel yielded by a streaming M3U or XC parser.
type ParsedChannel struct {
	ExternalID         string
	CategoryExternalID string
	CategoryName       string
	RawName            string
	NormalizedName     string
	TvgID              string
	TvgName            string
	TvgLogo            string
	StreamURL          string
	GeneratedXC        bool
	CatchupAttrs       map[string]string
}

var (
	attrRegex       = regexp.MustCompile(`([a-zA-Z0-9_-]+)="([^"]*)"`)
	prefixTagRegex  = regexp.MustCompile(`(?i)^\s*(?:[A-Z]{2,3}\s*[\|:\-]\s*)+`)
	qualityTagRegex = regexp.MustCompile(`(?i)\b(?:UHD|FHD|HD|SD|4K|8K|HEVC|H\.?265|H\.?264|RAW|60FPS|50FPS|VIP|BACKUP|LOW)\b`)
	bracketRegex    = regexp.MustCompile(`[\[\(\{][^\]\)\}]*[\]\)\}]`)
	nonAlnumRegex   = regexp.MustCompile(`[^a-z0-9\s]+`)
	multiSpaceRegex = regexp.MustCompile(`\s+`)
)

// NormalizeName cleans an IPTV channel name for fuzzy matching and consistent lookup.
func NormalizeName(raw string) string {
	s := strings.TrimSpace(raw)
	s = prefixTagRegex.ReplaceAllString(s, "")
	s = bracketRegex.ReplaceAllString(s, " ")
	s = qualityTagRegex.ReplaceAllString(s, " ")
	s = strings.ToLower(s)
	s = nonAlnumRegex.ReplaceAllString(s, " ")
	s = strings.TrimSpace(multiSpaceRegex.ReplaceAllString(s, " "))
	if s == "" {
		return strings.ToLower(strings.TrimSpace(raw))
	}
	return s
}

// ComputeStableExternalID derives a deterministic external_id for an M3U channel.
// For Xtream-style live URLs (/live/{u}/{p}/{id}.ts), it hashes the stream filename + raw name
// so credential/domain rotations don't break custom layout links.
func ComputeStableExternalID(streamURL, rawName string) string {
	key := strings.TrimSpace(streamURL)
	if u, err := url.Parse(key); err == nil && u.Path != "" {
		segs := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(segs) >= 4 && (segs[0] == "live" || segs[0] == "movie" || segs[0] == "series") {
			// Strip credentials (segs[1], segs[2]) and keep media type + stream file.
			key = segs[0] + "/" + segs[len(segs)-1]
		} else {
			key = u.Path
		}
	}
	sum := sha256.Sum256([]byte(key + "|" + strings.TrimSpace(rawName)))
	return hex.EncodeToString(sum[:16])
}

// StreamM3U parses an M3U/M3U8 playlist strictly line-by-line using bufio.Scanner.
// It never loads the whole file into memory.
func StreamM3U(r io.Reader, onChannel func(ch ParsedChannel) error) (int, error) {
	scanner := bufio.NewScanner(r)
	// Allow up to 2 MB lines for unusually long #EXTINF metadata lines.
	scanner.Buffer(make([]byte, 64*1024), 2*1024*1024)

	var pending *ParsedChannel
	var pendingExtGrp string
	count := 0
	firstLine := true

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if firstLine {
			firstLine = false
			line = strings.TrimPrefix(line, "\uFEFF")
		}
		if line == "" || strings.HasPrefix(line, "#EXTM3U") {
			continue
		}

		if strings.HasPrefix(line, "#EXTINF:") {
			ch := parseExtInf(line)
			pending = &ch
			pendingExtGrp = ""
			continue
		}

		if strings.HasPrefix(line, "#EXTGRP:") {
			grp := strings.TrimSpace(strings.TrimPrefix(line, "#EXTGRP:"))
			if pending != nil && pending.CategoryName == "" {
				pending.CategoryName = grp
			} else {
				pendingExtGrp = grp
			}
			continue
		}

		if strings.HasPrefix(line, "#") {
			// Skip other M3U directives (#EXTVLCOPT, #KODIPROP, etc.)
			continue
		}

		// Non-comment line is the stream URL.
		if pending == nil {
			continue
		}
		pending.StreamURL = line
		if pending.CategoryName == "" && pendingExtGrp != "" {
			pending.CategoryName = pendingExtGrp
		}
		if pending.CategoryName == "" {
			pending.CategoryName = "Uncategorized"
		}
		pending.CategoryExternalID = NormalizeName(pending.CategoryName)
		if pending.CategoryExternalID == "" {
			pending.CategoryExternalID = "uncategorized"
		}
		if pending.RawName == "" {
			if pending.TvgName != "" {
				pending.RawName = pending.TvgName
			} else {
				pending.RawName = fmt.Sprintf("Channel %d", count+1)
			}
		}
		pending.NormalizedName = NormalizeName(pending.RawName)
		pending.ExternalID = ComputeStableExternalID(pending.StreamURL, pending.RawName)

		if err := onChannel(*pending); err != nil {
			return count, err
		}
		count++
		pending = nil
		pendingExtGrp = ""
	}

	if err := scanner.Err(); err != nil {
		return count, fmt.Errorf("scanning m3u stream: %w", err)
	}
	if pending != nil {
		return count, fmt.Errorf("incomplete m3u entry at end of playlist")
	}
	return count, nil
}

func parseExtInf(line string) ParsedChannel {
	ch := ParsedChannel{
		CatchupAttrs: make(map[string]string),
	}

	// Find the first unquoted comma separating #EXTINF attributes from the channel display name,
	// preserving any commas inside the display name itself (e.g. "CNN, News & Politics").
	inQuotes := false
	commaIdx := -1
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '"':
			inQuotes = !inQuotes
		case ',':
			if !inQuotes {
				commaIdx = i
			}
		}
		if commaIdx >= 0 {
			break
		}
	}

	metaPart := line
	if commaIdx >= 0 {
		metaPart = line[:commaIdx]
		ch.RawName = strings.TrimSpace(line[commaIdx+1:])
	}

	matches := attrRegex.FindAllStringSubmatch(metaPart, -1)
	for _, m := range matches {
		key := strings.ToLower(m[1])
		val := strings.TrimSpace(m[2])
		switch key {
		case "tvg-id":
			ch.TvgID = val
		case "tvg-name":
			ch.TvgName = val
		case "tvg-logo":
			ch.TvgLogo = val
		case "group-title":
			ch.CategoryName = val
		case "catchup", "catchup-days", "catchup-source", "catchup-type", "timeshift":
			if val != "" {
				ch.CatchupAttrs[key] = val
			}
		}
	}

	return ch
}
