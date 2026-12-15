package metadata

import "testing"

func TestParseTitle(t *testing.T) {
	cases := []struct {
		raw      string
		hint     string
		wantName string
		wantYear int
		wantType string
	}{
		{"EN | Inception (2010) 4K UHD HEVC", "movie", "Inception", 2010, "movie"},
		{"US: Breaking Bad S03E07 1080p WEB-DL.mkv", "auto", "Breaking Bad", 0, "series"},
		{"[LIVE] Patton (1970) FHD", "movie", "Patton", 1970, "movie"},
		{"4K - The.Dark.Knight.2008.BluRay.x265", "movie", "The Dark Knight", 2008, "movie"},
		{"1917", "movie", "1917", 0, "movie"},
	}

	for _, tc := range cases {
		got := ParseTitle(tc.raw, tc.hint)
		if got.CleanTitle != tc.wantName || got.Year != tc.wantYear || got.MediaType != tc.wantType {
			t.Errorf("ParseTitle(%q, %q) = %+v; want clean=%q year=%d type=%q",
				tc.raw, tc.hint, got, tc.wantName, tc.wantYear, tc.wantType)
		}
	}
}
