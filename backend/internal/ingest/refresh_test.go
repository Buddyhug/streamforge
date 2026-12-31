package ingest

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRejectTruncatedRefresh(t *testing.T) {
	// An otherwise complete first record can make a truncated feed look
	// like a successful refresh with all the remaining channels missing.
	accept := func(ParsedChannel) error { return nil }
	m3u := "#EXTM3U\n#EXTINF:-1,First\nhttps://example.invalid/1.ts\n#EXTINF:-1,Second\n"
	if n, err := StreamM3U(strings.NewReader(m3u), accept); err == nil || n != 1 {
		t.Fatalf("truncated M3U: emitted %d, error %v", n, err)
	}

	for _, suffix := range []string{"", "}", "]{}", "] trailing"} {
		streams := `[{"stream_id":1,"name":"First"}` + suffix
		n, err := StreamXCLiveJSON(strings.NewReader(streams), "https://example.invalid", "", "", nil, accept)
		if err == nil || n != 1 {
			t.Errorf("live suffix %q: emitted %d, error %v", suffix, n, err)
		}
		categories := `[{"category_id":1,"category_name":"First"}` + suffix
		if _, err := ParseXCCategories(strings.NewReader(categories)); err == nil {
			t.Errorf("category parser accepted suffix %q", suffix)
		}
	}
}

func TestFetchLiveCategoriesRejectsTruncatedResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"category_id":1,"category_name":"First"}`)
	}))
	defer server.Close()
	if _, err := NewXCClient("").FetchLiveCategories(context.Background(), server.URL, "", ""); err == nil {
		t.Fatal("accepted an incomplete category response")
	}
}
