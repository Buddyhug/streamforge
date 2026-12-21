package metadata

import (
	"encoding/json"
	"github.com/google/uuid"
	"testing"
)

func TestParseXCSourceCatalogPayloadKeepsOnlySafeFields(t *testing.T) {
	raw := []byte(`[
		{"stream_id": "101", "name": "Dune: Part Two (2024)", "category_id": "9", "stream_icon": "https://cdn.example/dune.jpg", "imdb_id": "tt15239678", "tmdb_id": 693134, "plot": "A desert epic.", "stream_url": "https://user:password@example.invalid/movie/101.mp4"},
		{"series_id": "202", "name": "The Bear", "releaseDate": "2022-06-23", "cover": "https://cdn.example/bear.jpg", "tmdb_id": "136315"}
	]`)
	items, err := ParseXCSourceCatalogPayload(raw, "movie")
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if len(items) != 1 || items[0].UpstreamID != "101" || items[0].IMDbID != "tt15239678" || items[0].TMDBID != 693134 {
		t.Fatalf("unexpected movie items: %+v", items)
	}
	if items[0].PosterURL != "https://cdn.example/dune.jpg" || items[0].Overview != "A desert epic." || items[0].ReleaseYear != 2024 {
		t.Fatalf("expected safe metadata fields: %+v", items[0])
	}
	series, err := ParseXCSourceCatalogPayload(raw, "series")
	if err != nil || len(series) != 1 || series[0].ReleaseYear != 2022 || series[0].TMDBID != 136315 {
		t.Fatalf("unexpected series items: %+v (%v)", series, err)
	}
}

func TestFindCatalogMatchPrioritizesIDsAndLeavesFuzzyForReview(t *testing.T) {
	firstID := uuid.New()
	secondID := uuid.New()
	index := sourceMatchIndex{
		byIMDb: map[string][]sourceMatchItem{
			"tt123": {{id: firstID, mediaType: "movie", title: "Different Provider Title", normalized: NormalizeTitle("Different Provider Title"), year: 2024, imdbID: "tt123"}},
		},
		byTMDB: map[int][]sourceMatchItem{},
		byKey:  map[string][]sourceMatchItem{},
		all: []sourceMatchItem{
			{id: firstID, mediaType: "movie", title: "Different Provider Title", normalized: NormalizeTitle("Different Provider Title"), year: 2024, imdbID: "tt123"},
			{id: secondID, mediaType: "movie", title: "Dune Part Twos", normalized: NormalizeTitle("Dune Part Twos"), year: 2024},
		},
	}
	withID, method, score := findCatalogMatch("movie", "Dune: Part Two", 2024, json.RawMessage(`{"ids":{"imdb":"tt123"}}`), index)
	if withID == nil || withID.id != firstID || method != "imdb_id" || score != 1 {
		t.Fatalf("expected IMDb match, got %+v %s %.3f", withID, method, score)
	}
	fuzzy, method, score := findCatalogMatch("movie", "Dune Part Two", 2024, json.RawMessage(`{}`), index)
	if fuzzy == nil || fuzzy.id != secondID || method != "fuzzy_title" || score < fuzzyCatalogMatchMin {
		t.Fatalf("expected fuzzy review match, got %+v %s %.3f", fuzzy, method, score)
	}
}
