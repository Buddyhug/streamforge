package api

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestManifestFromGuide(t *testing.T) {
	channelID := uuid.New()
	manifest, err := manifestFromGuide([]guideChannelDTO{{
		ID: channelID, CustomName: "News", LogoURL: "https://example.com/news.png",
		Programmes: []guideProgrammeDTO{{ID: 42, Title: "Morning", StartTime: time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC), StopTime: time.Date(2026, 1, 2, 4, 0, 0, 0, time.UTC)}},
	}}, time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Channels) != 1 || manifest.Channels[0].ID != channelID.String() || manifest.Channels[0].Programs[0].ID != "42" {
		t.Fatalf("unexpected mapped manifest: %+v", manifest)
	}
}
