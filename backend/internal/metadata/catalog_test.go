package metadata

import (
	"testing"
)

func TestParseTraktCatalogPayload(t *testing.T) {
	raw := []byte(`[
		{"watchers":123,"movie":{"title":"Dune: Part Two","year":2024,"overview":"A desert epic.","rating":8.7,"ids":{"trakt":1234,"imdb":"tt15239678","slug":"dune-part-two"},"images":{"poster":{"full":"https://image.example/dune.jpg"}}}},
		{"show":{"title":"Severance","year":2022,"ids":{"trakt":5678,"slug":"severance"}}}
	]`)
	items, err := parseTraktCatalogPayload(raw, "mixed", 10)
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items))
	}
	if items[0].MediaType != "movie" || items[0].ExternalID != "trakt:trakt:1234" {
		t.Fatalf("unexpected movie identity: %+v", items[0])
	}
	if items[0].PosterURL != "https://image.example/dune.jpg" || items[0].Rating != 8.7 {
		t.Fatalf("expected poster/rating to normalize: %+v", items[0])
	}
	if items[1].MediaType != "series" || items[1].ExternalURL != "https://trakt.tv/shows/severance" {
		t.Fatalf("unexpected show identity/link: %+v", items[1])
	}
}

func TestParseChillLinkCatalogPayload(t *testing.T) {
	raw := []byte(`{"items":[
		{"type":"movie","id":"chill-1","title":"Arrival","release_year":2016,"poster_url":"https://cdn.example/arrival.jpg","rating":8.0},
		{"type":"show","ids":{"tmdb":987},"name":"The Bear","year":2022,"description":"A Chicago kitchen."}
	]}`)
	items, err := parseChillLinkCatalogPayload(raw, "mixed", 10)
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items))
	}
	if items[0].MediaType != "movie" || items[0].ExternalID != "chilllink:id:chill-1" {
		t.Fatalf("unexpected movie item: %+v", items[0])
	}
	if items[1].MediaType != "series" || items[1].Overview != "A Chicago kitchen." {
		t.Fatalf("unexpected show item: %+v", items[1])
	}
}

func TestCatalogParsersRespectMaxItems(t *testing.T) {
	raw := []byte(`[{"title":"One","year":2024,"ids":{"trakt":1}},{"title":"Two","year":2024,"ids":{"trakt":2}}]`)
	items, err := parseTraktCatalogPayload(raw, "movie", 1)
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if len(items) != 1 || items[0].Title != "One" {
		t.Fatalf("expected first item only, got %+v", items)
	}
}

func TestValidateTraktSourceRef(t *testing.T) {
	for _, ref := range []string{"movies/trending", "shows/popular", "lists/42/items/movie", "users/me/lists/42/items/show"} {
		if err := validateTraktSourceRef(ref); err != nil {
			t.Fatalf("expected %q to be valid: %v", ref, err)
		}
	}
	for _, ref := range []string{"https://api.trakt.tv/movies/popular", "movies/../secrets", "movies/popular?limit=1", "albums/popular"} {
		if err := validateTraktSourceRef(ref); err == nil {
			t.Fatalf("expected %q to be rejected", ref)
		}
	}
}
