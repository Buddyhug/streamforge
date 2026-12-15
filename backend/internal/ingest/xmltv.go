package ingest

import (
	"archive/zip"
	"bufio"
	"compress/gzip"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

// ParsedEPGChannel represents a <channel> element streamed from an XMLTV file.
type ParsedEPGChannel struct {
	XMLTVID        string
	DisplayName    string
	NormalizedName string
	IconURL        string
}

// ParsedEPGProgramme represents a <programme> element streamed from an XMLTV file.
type ParsedEPGProgramme struct {
	ChannelXMLTVID string
	StartTime      time.Time
	StopTime       time.Time
	Title          string
	SubTitle       string
	Description    string
	Category       string
	EpisodeNum     string
	IconURL        string
	Rating         string
	IsLive         bool
	IsNew          bool
}

type xmlChannel struct {
	ID           string      `xml:"id,attr"`
	DisplayNames []string    `xml:"display-name"`
	Icons        []xmlIcon   `xml:"icon"`
}

type xmlIcon struct {
	Src string `xml:"src,attr"`
}

type xmlEpisodeNum struct {
	System string `xml:"system,attr"`
	Value  string `xml:",chardata"`
}

type xmlRating struct {
	Value string `xml:"value"`
}

type xmlProgramme struct {
	Start       string          `xml:"start,attr"`
	Stop        string          `xml:"stop,attr"`
	Channel     string          `xml:"channel,attr"`
	Title       []string        `xml:"title"`
	SubTitle    []string        `xml:"sub-title"`
	Desc        []string        `xml:"desc"`
	Category    []string        `xml:"category"`
	EpisodeNums []xmlEpisodeNum `xml:"episode-num"`
	Icons       []xmlIcon       `xml:"icon"`
	Ratings     []xmlRating     `xml:"rating"`
	Live        *struct{}       `xml:"live"`
	New         *struct{}       `xml:"new"`
}

// StreamXMLTV detects plain XML, gzip (.xml.gz), or zip (.zip) streams and token-parses
// <channel> and <programme> elements without loading the entire document into memory.
func StreamXMLTV(
	r io.Reader,
	onChannel func(ch ParsedEPGChannel) error,
	onProgramme func(p ParsedEPGProgramme) error,
) (int, int, error) {
	br := bufio.NewReaderSize(r, 64*1024)
	magic, err := br.Peek(4)
	if err != nil && err != io.EOF {
		return 0, 0, fmt.Errorf("peeking xmltv stream header: %w", err)
	}

	// Gzip magic bytes: 0x1f 0x8b
	if len(magic) >= 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return 0, 0, fmt.Errorf("opening gzip xmltv reader: %w", err)
		}
		defer gz.Close()
		return decodeXMLTVStream(gz, onChannel, onProgramme)
	}

	// Zip magic bytes: PK\x03\x04 — spool to a temp file so zip.NewReader can seek without RAM bloat.
	if len(magic) >= 4 && magic[0] == 'P' && magic[1] == 'K' && magic[2] == 0x03 && magic[3] == 0x04 {
		tmp, err := os.CreateTemp("", "streamforge-epg-*.zip")
		if err != nil {
			return 0, 0, fmt.Errorf("creating temp file for zip xmltv: %w", err)
		}
		tmpName := tmp.Name()
		defer func() {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}()

		size, err := io.Copy(tmp, br)
		if err != nil {
			return 0, 0, fmt.Errorf("spooling zip xmltv to disk: %w", err)
		}
		zr, err := zip.NewReader(tmp, size)
		if err != nil {
			return 0, 0, fmt.Errorf("opening zip xmltv archive: %w", err)
		}
		for _, f := range zr.File {
			if f.FileInfo().IsDir() {
				continue
			}
			lower := strings.ToLower(f.Name)
			if strings.HasSuffix(lower, ".xml") || strings.HasSuffix(lower, ".xmltv") {
				rc, err := f.Open()
				if err != nil {
					return 0, 0, fmt.Errorf("opening zip entry %s: %w", f.Name, err)
				}
				chCount, pCount, err := decodeXMLTVStream(rc, onChannel, onProgramme)
				_ = rc.Close()
				return chCount, pCount, err
			}
		}
		return 0, 0, fmt.Errorf("no .xml file found inside zip archive")
	}

	return decodeXMLTVStream(br, onChannel, onProgramme)
}

func decodeXMLTVStream(
	r io.Reader,
	onChannel func(ch ParsedEPGChannel) error,
	onProgramme func(p ParsedEPGProgramme) error,
) (int, int, error) {
	dec := xml.NewDecoder(r)
	dec.Strict = false
	dec.CharsetReader = func(charset string, input io.Reader) (io.Reader, error) {
		// Gracefully handle ISO-8859-1 / Windows-1252 streams common in third-party XMLTV feeds.
		return &latin1Reader{r: input}, nil
	}

	channelCount := 0
	programmeCount := 0

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return channelCount, programmeCount, fmt.Errorf("decoding xmltv token: %w", err)
		}

		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}

		switch se.Name.Local {
		case "channel":
			var xc xmlChannel
			if err := dec.DecodeElement(&xc, &se); err != nil {
				return channelCount, programmeCount, fmt.Errorf("decoding <channel>: %w", err)
			}
			id := strings.TrimSpace(xc.ID)
			if id == "" {
				continue
			}
			displayName := id
			for _, dn := range xc.DisplayNames {
				if trimmed := strings.TrimSpace(dn); trimmed != "" {
					displayName = trimmed
					break
				}
			}
			var iconURL string
			if len(xc.Icons) > 0 {
				iconURL = strings.TrimSpace(xc.Icons[0].Src)
			}
			if onChannel != nil {
				if err := onChannel(ParsedEPGChannel{
					XMLTVID:        id,
					DisplayName:    displayName,
					NormalizedName: NormalizeName(displayName),
					IconURL:        iconURL,
				}); err != nil {
					return channelCount, programmeCount, err
				}
			}
			channelCount++

		case "programme":
			var xp xmlProgramme
			if err := dec.DecodeElement(&xp, &se); err != nil {
				return channelCount, programmeCount, fmt.Errorf("decoding <programme>: %w", err)
			}
			chID := strings.TrimSpace(xp.Channel)
			if chID == "" {
				continue
			}
			startTime, err := ParseXMLTVTime(xp.Start)
			if err != nil {
				continue
			}
			stopTime, err := ParseXMLTVTime(xp.Stop)
			if err != nil {
				stopTime = startTime.Add(30 * time.Minute)
			}
			title := firstNonEmpty(xp.Title)
			if title == "" {
				continue
			}
			var iconURL string
			if len(xp.Icons) > 0 {
				iconURL = strings.TrimSpace(xp.Icons[0].Src)
			}
			var rating string
			if len(xp.Ratings) > 0 {
				rating = strings.TrimSpace(xp.Ratings[0].Value)
			}
			if onProgramme != nil {
				if err := onProgramme(ParsedEPGProgramme{
					ChannelXMLTVID: chID,
					StartTime:      startTime.UTC(),
					StopTime:       stopTime.UTC(),
					Title:          title,
					SubTitle:       firstNonEmpty(xp.SubTitle),
					Description:    firstNonEmpty(xp.Desc),
					Category:       firstNonEmpty(xp.Category),
					EpisodeNum:     formatEpisodeNum(xp.EpisodeNums),
					IconURL:        iconURL,
					Rating:         rating,
					IsLive:         xp.Live != nil,
					IsNew:          xp.New != nil,
				}); err != nil {
					return channelCount, programmeCount, err
				}
			}
			programmeCount++
		}
	}
	return channelCount, programmeCount, nil
}

// ParseXMLTVTime parses standard XMLTV timestamps such as "20261214200000 -0500" or "20261214200000".
func ParseXMLTVTime(raw string) (time.Time, error) {
	s := strings.TrimSpace(raw)
	layouts := []string{
		"20060102150405 -0700",
		"20060102150405-0700",
		"20060102150405 MST",
		"20060102150405",
		"200601021504 -0700",
		"200601021504",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognized xmltv timestamp: %q", raw)
}

func firstNonEmpty(items []string) string {
	for _, s := range items {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func formatEpisodeNum(nums []xmlEpisodeNum) string {
	for _, ep := range nums {
		if strings.EqualFold(ep.System, "onscreen") {
			if v := strings.TrimSpace(ep.Value); v != "" {
				return v
			}
		}
	}
	for _, ep := range nums {
		if strings.EqualFold(ep.System, "xmltv_ns") {
			parts := strings.Split(strings.TrimSpace(ep.Value), ".")
			if len(parts) >= 2 {
				sPart := strings.Split(strings.TrimSpace(parts[0]), "/")[0]
				ePart := strings.Split(strings.TrimSpace(parts[1]), "/")[0]
				sNum, sErr := strconv.Atoi(strings.TrimSpace(sPart))
				eNum, eErr := strconv.Atoi(strings.TrimSpace(ePart))
				if sErr == nil && eErr == nil {
					return fmt.Sprintf("S%02dE%02d", sNum+1, eNum+1)
				}
			}
		}
	}
	if len(nums) > 0 {
		return strings.TrimSpace(nums[0].Value)
	}
	return ""
}

// latin1Reader converts ISO-8859-1 bytes directly to UTF-8 on the fly.
type latin1Reader struct {
	r   io.Reader
	buf []byte
}

func (l *latin1Reader) Read(p []byte) (int, error) {
	if len(p) < 2 {
		return 0, io.ErrShortBuffer
	}
	raw := make([]byte, len(p)/2)
	n, err := l.r.Read(raw)
	out := 0
	for i := 0; i < n; i++ {
		b := raw[i]
		if b < 0x80 {
			p[out] = b
			out++
		} else {
			p[out] = 0xC0 | (b >> 6)
			p[out+1] = 0x80 | (b & 0x3F)
			out += 2
		}
	}
	return out, err
}
