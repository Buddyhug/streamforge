package subtitles

import (
	"strings"
	"testing"
)

func TestParseMediaTitleAndSRTVTTConversion(t *testing.T) {
	m1 := ParseMediaTitle("EN - Inception (2010) [4K UHD HDR]")
	if m1.Title != "Inception" || m1.Year != 2010 {
		t.Fatalf("unexpected movie parse: %+v", m1)
	}

	m2 := ParseMediaTitle("US | Breaking.Bad.S02E05.1080p.HEVC")
	if m2.Title != "Breaking Bad" || m2.Season != 2 || m2.Episode != 5 {
		t.Fatalf("unexpected episode parse: %+v", m2)
	}

	srt := "1\r\n00:00:01,500 --> 00:00:04,000\r\nHello world!\r\nSecond line\r\n\r\n2\r\n00:00:05,000 --> 00:00:07,250\r\nWelcome to StreamForge.\r\n"
	cues := ParseCues(srt)
	if len(cues) != 2 {
		t.Fatalf("expected 2 cues, got %d", len(cues))
	}
	vtt := RenderVTT(cues)
	if !strings.HasPrefix(vtt, "WEBVTT\n\n") || !strings.Contains(vtt, "00:00:01.500 --> 00:00:04.000") {
		t.Fatalf("unexpected VTT output:\n%s", vtt)
	}
	roundTripSRT := RenderSRT(ParseCues(vtt))
	if !strings.Contains(roundTripSRT, "00:00:05,000 --> 00:00:07,250") {
		t.Fatalf("unexpected round-trip SRT:\n%s", roundTripSRT)
	}
}
