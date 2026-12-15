package metadata

import (
	"regexp"
	"strconv"
	"strings"
)

// ParsedTitle holds cleaned movie/series metadata extracted from noisy IPTV/VOD/EPG names.
type ParsedTitle struct {
	Raw             string `json:"raw"`
	CleanTitle      string `json:"clean_title"`
	NormalizedTitle string `json:"normalized_title"`
	Year            int    `json:"year,omitempty"`
	Season          int    `json:"season,omitempty"`
	Episode         int    `json:"episode,omitempty"`
	MediaType       string `json:"media_type"` // movie | series | auto
}

var (
	rePrefixTag    = regexp.MustCompile(`(?i)^(?:\[[^\]]+\]\s*|[A-Z]{2,4}\s*[-|:/]\s*|(?:LIVE|NEW|VOD|MOVIES?|SERIES|4K|UHD|FHD|HD|SD|MULTI|SUB|DUB)\s*[-|:/]\s*)+`)
	reLiveNewTag   = regexp.MustCompile(`(?i)^\[(?:LIVE|NEW|ENCORE|REPLAY|HD|4K)\]\s*`)
	reFileExt      = regexp.MustCompile(`(?i)\.(mkv|mp4|avi|ts|m3u8|mov|wmv)$`)
	reSeasonEp     = regexp.MustCompile(`(?i)\bS(\d{1,2})\s*E(\d{1,3})\b|\b(\d{1,2})x(\d{1,3})\b|\bSeason\s+(\d{1,2})\b`)
	reYearParen    = regexp.MustCompile(`[\(\[\s]((?:19|20)\d{2})[\)\]]`)
	reYearTrailing = regexp.MustCompile(`\s+((?:19|20)\d{2})$`)
	reBracketNoise = regexp.MustCompile(`[\[\(][^\]\)]*(?:4K|UHD|FHD|HD|SD|1080p|720p|2160p|HEVC|H\.?26[45]|x26[45]|HDR|DV|MULTI|SUB|DUB|ENG|ESP|FRA|ITA|GER|WEB[- ]?DL|BluRay|CAM|TS|60fps)[^\]\)]*[\]\)]`)
	reQualityWords = regexp.MustCompile(`(?i)\b(?:4K|UHD|FHD|HD|SD|2160p|1080p|720p|480p|HEVC|H\.?265|H\.?264|x265|x264|HDR10?\+?|DV|Dolby|Atmos|AAC|AC3|DTS|MULTI|DUAL|SUBBED|DUBBED|WEB[- ]?DL|WEBRip|BluRay|BDRip|DVDRip|REMUX|EXTENDED|UNRATED|DIRECTORS\.?CUT)\b`)
	reNonAlnum     = regexp.MustCompile(`[^a-z0-9]+`)
	reMultiSpace   = regexp.MustCompile(`\s+`)
)

// ParseTitle cleans noisy IPTV VOD/Series/EPG titles into a clean searchable title + optional year & media type.
func ParseTitle(raw string, typeHint string) ParsedTitle {
	out := ParsedTitle{
		Raw:       strings.TrimSpace(raw),
		MediaType: normalizeMediaType(typeHint),
	}
	s := out.Raw
	if s == "" {
		return out
	}

	s = reFileExt.ReplaceAllString(s, "")
	for i := 0; i < 3; i++ {
		next := reLiveNewTag.ReplaceAllString(s, "")
		next = rePrefixTag.ReplaceAllString(next, "")
		if next == s {
			break
		}
		s = strings.TrimSpace(next)
	}

	// Detect season/episode markers -> hints series
	if m := reSeasonEp.FindStringSubmatchIndex(s); m != nil {
		sub := reSeasonEp.FindStringSubmatch(s)
		if sub[1] != "" {
			out.Season, _ = strconv.Atoi(sub[1])
			out.Episode, _ = strconv.Atoi(sub[2])
		} else if sub[3] != "" {
			out.Season, _ = strconv.Atoi(sub[3])
			out.Episode, _ = strconv.Atoi(sub[4])
		} else if sub[5] != "" {
			out.Season, _ = strconv.Atoi(sub[5])
		}
		if out.MediaType == "auto" {
			out.MediaType = "series"
		}
		// Keep title portion before SxxExx
		if m[0] > 0 {
			s = strings.TrimSpace(s[:m[0]])
		} else {
			s = strings.TrimSpace(reSeasonEp.ReplaceAllString(s, " "))
		}
	}

	// Replace underscores/dots used as separators when no spaces exist
	if !strings.Contains(s, " ") && (strings.Contains(s, ".") || strings.Contains(s, "_")) {
		s = strings.NewReplacer(".", " ", "_", " ").Replace(s)
	}

	// Strip bracketed quality/language noise and trailing quality tokens first
	s = reBracketNoise.ReplaceAllString(s, " ")
	s = reQualityWords.ReplaceAllString(s, " ")
	s = reMultiSpace.ReplaceAllString(s, " ")
	s = strings.TrimSpace(s)

	// Extract release year e.g. "(2010)" or trailing " 2010"
	if ym := reYearParen.FindStringSubmatch(s); len(ym) > 1 {
		out.Year, _ = strconv.Atoi(ym[1])
		s = reYearParen.ReplaceAllString(s, " ")
	} else if ym := reYearTrailing.FindStringSubmatch(strings.TrimSpace(s)); len(ym) > 1 {
		y, _ := strconv.Atoi(ym[1])
		// Avoid stripping numeric titles like "1917" or "2012"
		trimmed := strings.TrimSpace(reYearTrailing.ReplaceAllString(strings.TrimSpace(s), ""))
		if trimmed != "" && y >= 1920 && y <= 2030 {
			out.Year = y
			s = trimmed
		}
	}

	s = strings.Trim(s, " -|:._•/")
	s = reMultiSpace.ReplaceAllString(s, " ")
	s = strings.TrimSpace(s)

	out.CleanTitle = s
	out.NormalizedTitle = NormalizeTitle(s)
	return out
}

// NormalizeTitle produces a lowercase alphanumeric key for fast cache matching.
func NormalizeTitle(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = reNonAlnum.ReplaceAllString(s, " ")
	s = reMultiSpace.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

func normalizeMediaType(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "movie", "movies", "vod", "film":
		return "movie"
	case "series", "tv", "show", "episode":
		return "series"
	default:
		return "auto"
	}
}
