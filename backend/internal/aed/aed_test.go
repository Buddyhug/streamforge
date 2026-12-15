package aed

import (
	"context"
	"strings"
	"testing"
	"time"
)

type stubSportsProvider struct {
	events []SportsEvent
}

func (s *stubSportsProvider) FetchEvents(_ context.Context, _ string, _ time.Time) ([]SportsEvent, error) {
	return s.events, nil
}

func TestAEDRegexOnlyParsing(t *testing.T) {
	svc := NewService(nil, nil, nil)
	re := `(?P<league>UFC\s+\d+):\s+(?P<team1>.+?)\s+vs\s+(?P<team2>.+?)\s+\((?P<time>[^)]+)\)`
	profile := Profile{
		Name:             "UFC PPV",
		Mode:             "regex_only",
		ChannelNameRegex: &re,
		DefaultDurationM: 180,
		Timezone:         "America/New_York",
		TitleTemplate:    "{{league}}: {{team1}} vs {{team2}}",
		DescTemplate:     "Main Card PPV - {{team1}} vs {{team2}}",
		FallbackTitle:    "No Event Scheduled",
		FallbackDesc:     "Upcoming PPV soon.",
	}

	now := time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)
	res, err := svc.EvaluateChannel(
		context.Background(),
		profile,
		"PPV 04 | UFC 320: Fighter A vs Fighter B (Sat 10:00 PM ET)",
		now,
		6*time.Hour,
		18*time.Hour,
	)
	if err != nil {
		t.Fatalf("EvaluateChannel failed: %v", err)
	}
	if res.MatchedCaptures["league"] != "UFC 320" || res.MatchedCaptures["team1"] != "Fighter A" || res.MatchedCaptures["team2"] != "Fighter B" {
		t.Fatalf("unexpected captures: %+v", res.MatchedCaptures)
	}

	foundLive := false
	foundFallback := false
	for _, p := range res.Programmes {
		if p.IsLive && p.Title == "UFC 320: Fighter A vs Fighter B" {
			foundLive = true
			// 10:00 PM EST = 03:00 UTC next day
			if p.StartTime.Hour() != 3 {
				t.Fatalf("expected 10:00 PM ET -> 03:00 UTC, got %v", p.StartTime)
			}
		}
		if p.IsFallback && p.Title == "No Event Scheduled" {
			foundFallback = true
		}
	}
	if !foundLive || !foundFallback {
		t.Fatalf("expected both live event and fallback filler blocks, got %+v", res.Programmes)
	}
	if !strings.Contains(res.XMLTVPreview, "<programme") {
		t.Fatalf("expected XMLTV preview output, got %q", res.XMLTVPreview)
	}
}

func TestAEDSportsMatcherEnrichment(t *testing.T) {
	eventTime := time.Date(2026, 12, 15, 1, 15, 0, 0, time.UTC)
	provider := &stubSportsProvider{
		events: []SportsEvent{
			{
				League:      "NFL",
				HomeTeam:    "Kansas City Chiefs",
				AwayTeam:    "Buffalo Bills",
				Title:       "Buffalo Bills at Kansas City Chiefs",
				StartTime:   eventTime,
				DurationMin: 210,
				Venue:       "Arrowhead Stadium",
				Description: "Primetime AFC clash at Arrowhead Stadium.",
			},
		},
	}
	svc := NewService(nil, nil, provider)
	league := "NFL"
	profile := Profile{
		Name:             "NFL Sunday Ticket",
		Mode:             "sports_matcher",
		SportsLeagueID:   &league,
		DefaultDurationM: 210,
		Timezone:         "America/New_York",
		TitleTemplate:    "{{league}}: {{team1}} vs {{team2}}",
		DescTemplate:     "{{desc}} ({{venue}})",
		FallbackTitle:    "No Game",
		FallbackDesc:     "Standby",
	}

	now := time.Date(2026, 12, 14, 20, 0, 0, 0, time.UTC)
	res, err := svc.EvaluateChannel(context.Background(), profile, "NFL 01: Buffalo Bills vs Kansas City Chiefs", now, 4*time.Hour, 12*time.Hour)
	if err != nil {
		t.Fatalf("EvaluateChannel sports matcher failed: %v", err)
	}
	if res.MatchedSport == nil || res.MatchedSport.Venue != "Arrowhead Stadium" {
		t.Fatalf("expected sports match with Arrowhead Stadium, got %+v", res.MatchedSport)
	}
	foundEnriched := false
	for _, p := range res.Programmes {
		if p.IsLive && p.StartTime.Equal(eventTime) && strings.Contains(p.Description, "Arrowhead Stadium") {
			foundEnriched = true
		}
	}
	if !foundEnriched {
		t.Fatalf("expected enriched live programme with authoritative schedule time, got %+v", res.Programmes)
	}
}
