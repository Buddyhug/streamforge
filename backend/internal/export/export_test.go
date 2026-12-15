package export

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestWriteM3UEntry(t *testing.T) {
	num := 101
	var buf bytes.Buffer
	err := WriteM3UEntry(&buf, M3UChannelRow{
		CustomName:    "ESPN HD",
		GroupName:     "US Sports",
		ChannelNumber: &num,
		TvgID:         "espn.us",
		LogoURL:       "https://img.example/espn.png",
		StreamURL:     "http://provider.local/live/u/p/101.ts",
		CatchupAttrs:  map[string]string{"catchup": "default", "catchup-days": "7"},
	})
	if err != nil {
		t.Fatalf("WriteM3UEntry failed: %v", err)
	}
	out := buf.String()
	wantParts := []string{
		`#EXTINF:-1`,
		`tvg-id="espn.us"`,
		`tvg-chno="101"`,
		`tvg-name="ESPN HD"`,
		`tvg-logo="https://img.example/espn.png"`,
		`group-title="US Sports"`,
		`catchup="default"`,
		`catchup-days="7"`,
		",ESPN HD\nhttp://provider.local/live/u/p/101.ts\n",
	}
	for _, part := range wantParts {
		if !strings.Contains(out, part) {
			t.Fatalf("M3U output missing %q:\n%s", part, out)
		}
	}
}

func TestWriteXMLTVProgrammeTwoLine(t *testing.T) {
	var buf bytes.Buffer
	start := time.Date(2026, 12, 15, 1, 0, 0, 0, time.UTC)
	stop := start.Add(2 * time.Hour)

	err := WriteXMLTVProgramme(&buf, XMLTVProgrammeRow{
		ChannelXMLTVID: "espn.us",
		StartTime:      start,
		StopTime:       stop,
		Title:          "Monday Night Football",
		SubTitle:       "Bills vs Chiefs",
		EpisodeNum:     "S02E05",
		Description:    "Live & exclusive coverage",
		IsLive:         true,
	}, EPGFormatConfig{
		TwoLineTitle:       true,
		TitleTemplate:      "{{title}}",
		SecondLineTemplate: "{{episode_num}} - {{sub_title}}",
		PrependLiveTag:     true,
	})
	if err != nil {
		t.Fatalf("WriteXMLTVProgramme failed: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, `<title lang="en">[LIVE] Monday Night Football&#10;S02E05 - Bills vs Chiefs</title>`) {
		t.Fatalf("unexpected two-line title output:\n%s", out)
	}
	if !strings.Contains(out, `Live &amp; exclusive coverage`) {
		t.Fatalf("expected XML-escaped ampersand in desc:\n%s", out)
	}
}
