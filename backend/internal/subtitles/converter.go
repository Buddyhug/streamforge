package subtitles

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Cue represents one parsed subtitle cue with WebVTT-style start/end timestamps.
type Cue struct {
	Start string
	End   string
	Text  string
}

// ParsedMedia holds clean movie/episode search metadata extracted from an IPTV VOD title.
type ParsedMedia struct {
	Title   string `json:"title"`
	Year    int    `json:"year,omitempty"`
	Season  int    `json:"season,omitempty"`
	Episode int    `json:"episode,omitempty"`
	IMDbID  string `json:"imdb_id,omitempty"`
	TMDBID  int    `json:"tmdb_id,omitempty"`
}

var (
	srtTimingLineRegex = regexp.MustCompile(`^(\d{2}:\d{2}:\d{2}[,\.]\d{3})\s*-->\s*(\d{2}:\d{2}:\d{2}[,\.]\d{3})`)
	vttShortTiming     = regexp.MustCompile(`^(\d{2}:\d{2}\.\d{3})\s*-->\s*(\d{2}:\d{2}\.\d{3})`)
	seasonEpRegex      = regexp.MustCompile(`(?i)\bS(\d{1,2})[\s._-]*E(\d{1,3})\b|\b(\d{1,2})x(\d{1,3})\b`)
	yearRegex          = regexp.MustCompile(`[\(\[\s]((?:19|20)\d{2})[\)\]\s]?`)
	vodPrefixRegex     = regexp.MustCompile(`(?i)^(EN|US|UK|ES|FR|DE|IT|PT|AR|4K|UHD|FHD|HD|VOD)\s*[-|:]\s*`)
	vodNoiseRegex      = regexp.MustCompile(`(?i)\b(4k|uhd|fhd|1080p|720p|2160p|hdr|hevc|x265|x264|bluray|webrip|web-dl|multi|dual|sub|dub)\b`)
)

// ParseMediaTitle extracts a clean search title, optional release year, and optional season/episode numbers.
func ParseMediaTitle(raw string) ParsedMedia {
	s := strings.TrimSpace(raw)
	for {
		next := vodPrefixRegex.ReplaceAllString(s, "")
		if next == s {
			break
		}
		s = strings.TrimSpace(next)
	}

	var out ParsedMedia
	if m := seasonEpRegex.FindStringSubmatch(s); len(m) > 0 {
		if m[1] != "" {
			out.Season, _ = strconv.Atoi(m[1])
			out.Episode, _ = strconv.Atoi(m[2])
		} else {
			out.Season, _ = strconv.Atoi(m[3])
			out.Episode, _ = strconv.Atoi(m[4])
		}
		s = seasonEpRegex.ReplaceAllString(s, " ")
	}

	if m := yearRegex.FindStringSubmatch(s); len(m) > 1 {
		out.Year, _ = strconv.Atoi(m[1])
		s = strings.Replace(s, m[0], " ", 1)
	}

	s = strings.NewReplacer(".", " ", "_", " ", "[", " ", "]", " ", "(", " ", ")", " ").Replace(s)
	s = vodNoiseRegex.ReplaceAllString(s, " ")
	out.Title = strings.Join(strings.Fields(s), " ")
	if out.Title == "" {
		out.Title = strings.TrimSpace(raw)
	}
	return out
}

// ParseCues parses either SubRip (.srt) or WebVTT (.vtt) text into normalized Cue structs.
func ParseCues(raw string) []Cue {
	// Strip UTF-8 BOM and normalize line endings
	s := strings.TrimPrefix(raw, "\uFEFF")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")

	lines := strings.Split(s, "\n")
	cues := make([]Cue, 0, len(lines)/4)

	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		var start, end string
		if m := srtTimingLineRegex.FindStringSubmatch(line); len(m) == 3 {
			start = strings.ReplaceAll(m[1], ",", ".")
			end = strings.ReplaceAll(m[2], ",", ".")
		} else if m := vttShortTiming.FindStringSubmatch(line); len(m) == 3 {
			start = "00:" + m[1]
			end = "00:" + m[2]
		} else {
			continue
		}

		var textLines []string
		for j := i + 1; j < len(lines); j++ {
			next := strings.TrimRight(lines[j], " \t")
			if strings.TrimSpace(next) == "" {
				i = j
				break
			}
			// Guard against malformed files missing blank lines between cues
			if srtTimingLineRegex.MatchString(strings.TrimSpace(next)) || vttShortTiming.MatchString(strings.TrimSpace(next)) {
				i = j - 1
				break
			}
			textLines = append(textLines, next)
			if j == len(lines)-1 {
				i = j
			}
		}
		text := strings.TrimSpace(strings.Join(textLines, "\n"))
		if text != "" {
			cues = append(cues, Cue{
				Start: start,
				End:   end,
				Text:  text,
			})
		}
	}
	return cues
}

// RenderVTT serializes cues into a valid WebVTT (.vtt) document.
func RenderVTT(cues []Cue) string {
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for _, c := range cues {
		b.WriteString(c.Start)
		b.WriteString(" --> ")
		b.WriteString(c.End)
		b.WriteByte('\n')
		b.WriteString(c.Text)
		b.WriteString("\n\n")
	}
	return b.String()
}

// RenderSRT serializes cues into a standard SubRip (.srt) document.
func RenderSRT(cues []Cue) string {
	var b strings.Builder
	for idx, c := range cues {
		b.WriteString(strconv.Itoa(idx + 1))
		b.WriteByte('\n')
		b.WriteString(strings.ReplaceAll(c.Start, ".", ","))
		b.WriteString(" --> ")
		b.WriteString(strings.ReplaceAll(c.End, ".", ","))
		b.WriteByte('\n')
		b.WriteString(c.Text)
		b.WriteString("\n\n")
	}
	return b.String()
}

// GenerateHLSWebVTTPlaylist wraps a single WebVTT subtitle file URL as an HLS subtitle media playlist
// so external HLS players (VLC, Apple TV UHF/Infuse, Safari, Kodi) can load it via #EXT-X-MEDIA.
func GenerateHLSWebVTTPlaylist(vttURL string) string {
	return fmt.Sprintf(
		"#EXTM3U\n#EXT-X-TARGETDURATION:14400\n#EXT-X-VERSION:3\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXTINF:14400.0,\n%s\n#EXT-X-ENDLIST\n",
		vttURL,
	)
}
