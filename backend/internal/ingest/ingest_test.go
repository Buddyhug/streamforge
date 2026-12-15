package ingest

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"strings"
	"testing"
)

func TestStreamM3U(t *testing.T) {
	sample := "\uFEFF#EXTM3U\n" +
		"#EXTINF:-1 tvg-id=\"espn.us\" tvg-name=\"US | ESPN FHD\" tvg-logo=\"https://img.example/espn.png\" group-title=\"US Sports\" catchup=\"default\" catchup-days=\"7\",US | ESPN FHD\n" +
		"http://provider.local:8080/live/alice/pass123/9001.ts\n" +
		"#EXTINF:-1 tvg-id=\"cnn.us\" tvg-logo=\"https://img.example/cnn.png\",CNN, News & Politics\n" +
		"#EXTGRP:US News\n" +
		"http://provider.local:8080/live/alice/pass123/9002.m3u8\n"

	var channels []ParsedChannel
	count, err := StreamM3U(strings.NewReader(sample), func(ch ParsedChannel) error {
		channels = append(channels, ch)
		return nil
	})
	if err != nil {
		t.Fatalf("StreamM3U failed: %v", err)
	}
	if count != 2 || len(channels) != 2 {
		t.Fatalf("expected 2 channels, got count=%d len=%d", count, len(channels))
	}

	if channels[0].TvgID != "espn.us" || channels[0].CategoryName != "US Sports" {
		t.Fatalf("unexpected channel[0]: %+v", channels[0])
	}
	if channels[0].NormalizedName != "espn" {
		t.Fatalf("expected normalized name 'espn', got %q", channels[0].NormalizedName)
	}
	if channels[0].CatchupAttrs["catchup-days"] != "7" {
		t.Fatalf("expected catchup-days=7, got %+v", channels[0].CatchupAttrs)
	}
	if channels[1].RawName != "CNN, News & Politics" || channels[1].CategoryName != "US News" {
		t.Fatalf("unexpected channel[1]: %+v", channels[1])
	}

	// Verify credential rotation does not change stable external_id for XC-formatted stream URLs.
	id1 := ComputeStableExternalID("http://host1.tv:8080/live/userA/passA/9001.ts", "US | ESPN FHD")
	id2 := ComputeStableExternalID("http://host2.tv:8080/live/userB/passB/9001.ts", "US | ESPN FHD")
	if id1 != id2 {
		t.Fatalf("expected stable external ID across XC credential changes, got %s vs %s", id1, id2)
	}
}

func TestStreamXCLiveJSON(t *testing.T) {
	catsJSON := `[{"category_id": 10, "category_name": "US Sports", "parent_id": 0}, {"category_id": "20", "category_name": "Movies", "parent_id": "0"}]`
	cats, err := ParseXCCategories(strings.NewReader(catsJSON))
	if err != nil {
		t.Fatalf("ParseXCCategories failed: %v", err)
	}
	if cats["10"] != "US Sports" || cats["20"] != "Movies" {
		t.Fatalf("unexpected categories map: %+v", cats)
	}

	streamsJSON := `[
		{"num": 1, "name": "US | ESPN HD", "stream_type": "live", "stream_id": 5001, "stream_icon": "https://logo/espn.png", "epg_channel_id": "espn.us", "category_id": "10", "tv_archive": 1, "tv_archive_duration": 3},
		{"num": "2", "name": "HBO East", "stream_type": "live", "stream_id": "5002", "stream_icon": "", "epg_channel_id": "hbo.us", "category_id": 20, "tv_archive": 0, "tv_archive_duration": 0}
	]`
	var channels []ParsedChannel
	n, err := StreamXCLiveJSON(strings.NewReader(streamsJSON), "http://xc.example.com:8080/", "bob", "secret", cats, func(ch ParsedChannel) error {
		channels = append(channels, ch)
		return nil
	})
	if err != nil {
		t.Fatalf("StreamXCLiveJSON failed: %v", err)
	}
	if n != 2 || len(channels) != 2 {
		t.Fatalf("expected 2 channels, got %d", n)
	}
	if channels[0].ExternalID != "5001" || channels[0].StreamURL != "http://xc.example.com:8080/live/bob/secret/5001.ts" {
		t.Fatalf("unexpected xc channel[0]: %+v", channels[0])
	}
	if channels[0].CatchupAttrs["catchup-days"] != "3" {
		t.Fatalf("expected catchup-days=3, got %+v", channels[0].CatchupAttrs)
	}
	if channels[1].CategoryName != "Movies" {
		t.Fatalf("expected category Movies, got %q", channels[1].CategoryName)
	}
}

func TestStreamXMLTVFormats(t *testing.T) {
	xmlPayload := `<?xml version="1.0" encoding="UTF-8"?>
<tv>
  <channel id="espn.us">
    <display-name>ESPN HD</display-name>
    <icon src="https://img.example/espn.png" />
  </channel>
  <programme start="20261214200000 -0500" stop="20261214230000 -0500" channel="espn.us">
    <title lang="en">Monday Night Football</title>
    <sub-title lang="en">Bills vs Chiefs</sub-title>
    <desc lang="en">Live NFL action.</desc>
    <category lang="en">Sports</category>
    <episode-num system="xmltv_ns">1.4.</episode-num>
    <rating><value>TV-G</value></rating>
    <live />
    <new />
  </programme>
</tv>`

	verify := func(name string, payload []byte) {
		t.Helper()
		var chans []ParsedEPGChannel
		var progs []ParsedEPGProgramme
		cCount, pCount, err := StreamXMLTV(
			bytes.NewReader(payload),
			func(ch ParsedEPGChannel) error { chans = append(chans, ch); return nil },
			func(p ParsedEPGProgramme) error { progs = append(progs, p); return nil },
		)
		if err != nil {
			t.Fatalf("%s: StreamXMLTV failed: %v", name, err)
		}
		if cCount != 1 || pCount != 1 {
			t.Fatalf("%s: expected 1 channel & 1 programme, got %d & %d", name, cCount, pCount)
		}
		if chans[0].XMLTVID != "espn.us" || chans[0].DisplayName != "ESPN HD" {
			t.Fatalf("%s: unexpected channel: %+v", name, chans[0])
		}
		if progs[0].Title != "Monday Night Football" || progs[0].EpisodeNum != "S02E05" || !progs[0].IsLive || !progs[0].IsNew {
			t.Fatalf("%s: unexpected programme: %+v", name, progs[0])
		}
	}

	// 1. Plain XML
	verify("plain-xml", []byte(xmlPayload))

	// 2. Gzip (.xml.gz)
	var gzBuf bytes.Buffer
	gzw := gzip.NewWriter(&gzBuf)
	_, _ = gzw.Write([]byte(xmlPayload))
	_ = gzw.Close()
	verify("gzip-xml", gzBuf.Bytes())

	// 3. Zip (.zip)
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	f, _ := zw.Create("guide.xml")
	_, _ = f.Write([]byte(xmlPayload))
	_ = zw.Close()
	verify("zip-xml", zipBuf.Bytes())
}
