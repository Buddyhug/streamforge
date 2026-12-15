package sundayroom

import (
	"encoding/json"
	"testing"
	"time"
)

func TestManifestJSONContract(t *testing.T) {
	now := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	manifest := Manifest{
		Version: ManifestVersion, Revision: "rev-7", PublishedAt: now, Idempotency: "publish-7",
		Channels: []Channel{{ID: "news", Name: "News", Position: 1, Programs: []Program{{ID: "p1", Title: "Morning", StartsAt: now, EndsAt: now.Add(time.Hour)}}}},
	}
	b, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Manifest
	if err := json.Unmarshal(b, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Version != ManifestVersion || decoded.Revision != "rev-7" || decoded.Channels[0].Programs[0].Title != "Morning" {
		t.Fatalf("manifest round trip lost contract fields: %+v", decoded)
	}
}

func TestAcknowledgementStatuses(t *testing.T) {
	for _, status := range []string{StatusAccepted, StatusRejected, StatusSuperseded} {
		if status == "" {
			t.Fatal("acknowledgement status must not be empty")
		}
	}
}

func TestManifestValidateRejectsInvalidProgramRange(t *testing.T) {
	now := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	manifest := NewManifest("rev-1", "publish-1", now, []Channel{{ID: "news", Name: "News", Programs: []Program{{ID: "p1", Title: "Morning", StartsAt: now, EndsAt: now}}}})
	if err := manifest.Validate(); err == nil {
		t.Fatal("expected invalid program range to be rejected")
	}
}

func TestRevisionAndIdempotencyAreDeterministic(t *testing.T) {
	channels := []Channel{{ID: "news", Name: "News", Position: 1}}
	revision, err := RevisionFor(channels)
	if err != nil {
		t.Fatal(err)
	}
	other, err := RevisionFor(channels)
	if err != nil || revision != other || IdempotencyKey(revision) != IdempotencyKey(revision) {
		t.Fatalf("expected deterministic publish identifiers: %q %q", revision, other)
	}
}

func TestBuildManifestAssignsPublishIdentity(t *testing.T) {
	now := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	manifest, err := BuildManifest(now, []Channel{{ID: "news", Name: "News", Position: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Revision == "" || manifest.Idempotency != IdempotencyKey(manifest.Revision) {
		t.Fatalf("unexpected manifest identity: %+v", manifest)
	}
}
