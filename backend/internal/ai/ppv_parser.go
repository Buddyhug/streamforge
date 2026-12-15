package ai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/streamforge/backend/internal/aed"
)

// ParseLiveEvent implements aed.AIEventParser: uses the configured LLM (with Gemini Google Search
// Grounding when enabled) to parse messy PPV / live sports channel names with zero regex.
func (s *Service) ParseLiveEvent(
	ctx context.Context,
	rawChannelName, defaultTimezone, leagueHint string,
	now time.Time,
) (*aed.ParsedAIEvent, error) {
	client, useSearch, err := s.resolveClient(ctx)
	if err != nil {
		return nil, err
	}

	dateKey := now.UTC().Format("2006-01-02")
	cacheInput := fmt.Sprintf("%s|%s|%s|%s|%v", client.Name(), rawChannelName, defaultTimezone, leagueHint, useSearch)
	sum := sha256.Sum256([]byte(cacheInput + "|" + dateKey))
	cacheKey := "ai:ppv:" + hex.EncodeToString(sum[:16])

	if s.redisClient != nil {
		if cached, err := s.redisClient.Get(ctx, cacheKey).Bytes(); err == nil && len(cached) > 0 {
			var ev aed.ParsedAIEvent
			if json.Unmarshal(cached, &ev) == nil {
				return &ev, nil
			}
		}
	}

	systemPrompt := `You are a live sports & PPV broadcast schedule parser for an IPTV EPG engine.
Given a raw provider channel name (such as "ESPN+ 14 | 8:30PM ET - Lakers @ Celtics - NBA" or "PPV 02: UFC 320 Main Card Sat 10pm") and the current UTC timestamp, extract structured broadcast metadata.
If web search grounding is available, verify the exact start time, venue, and matchup details.
Return ONLY valid JSON matching this schema:
{
  "has_event": true,
  "title": "Concise event title",
  "league": "League or promotion (e.g. NBA, NFL, UFC, EPL)",
  "team1": "First team or fighter (optional)",
  "team2": "Second team or fighter (optional)",
  "start_time_iso": "RFC3339 UTC timestamp e.g. 2026-12-15T01:30:00Z",
  "duration_min": 180,
  "venue": "Stadium or arena if known (optional)",
  "description": "1-2 sentence TV guide description",
  "category": "Sports or PPV"
}
If the channel name clearly indicates no event is scheduled (e.g., "PPV 09 | Offline" or "No Event"), return {"has_event": false}.`

	userPrompt := fmt.Sprintf(
		"Current UTC time: %s\nDefault timezone if unspecified: %s\nLeague hint: %s\nProvider channel name: %q",
		now.UTC().Format(time.RFC3339),
		defaultTimezone,
		leagueHint,
		rawChannelName,
	)

	reply, err := client.Generate(ctx, GenerateRequest{
		SystemPrompt: systemPrompt,
		UserPrompt:   userPrompt,
		JSONMode:     true,
		UseWebSearch: useSearch,
	})
	if err != nil {
		return nil, err
	}

	var parsed struct {
		HasEvent     bool   `json:"has_event"`
		Title        string `json:"title"`
		League       string `json:"league"`
		Team1        string `json:"team1"`
		Team2        string `json:"team2"`
		StartTimeISO string `json:"start_time_iso"`
		DurationMin  int    `json:"duration_min"`
		Venue        string `json:"venue"`
		Description  string `json:"description"`
		Category     string `json:"category"`
	}
	if err := json.Unmarshal([]byte(ExtractJSON(reply)), &parsed); err != nil {
		return nil, fmt.Errorf("decoding AI PPV event JSON: %w", err)
	}

	out := &aed.ParsedAIEvent{
		HasEvent:    parsed.HasEvent,
		Title:       strings.TrimSpace(parsed.Title),
		League:      strings.TrimSpace(parsed.League),
		Team1:       strings.TrimSpace(parsed.Team1),
		Team2:       strings.TrimSpace(parsed.Team2),
		DurationMin: parsed.DurationMin,
		Venue:       strings.TrimSpace(parsed.Venue),
		Description: strings.TrimSpace(parsed.Description),
		Category:    strings.TrimSpace(parsed.Category),
	}
	if parsed.StartTimeISO != "" {
		for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
			if t, err := time.Parse(layout, strings.TrimSpace(parsed.StartTimeISO)); err == nil {
				out.StartTime = t.UTC()
				break
			}
		}
	}
	if out.StartTime.IsZero() && out.HasEvent {
		out.StartTime = now.UTC().Truncate(time.Hour)
	}
	if out.DurationMin <= 0 {
		out.DurationMin = 180
	}
	if out.Category == "" {
		out.Category = "Sports"
	}

	if s.redisClient != nil {
		if raw, err := json.Marshal(out); err == nil {
			_ = s.redisClient.Set(ctx, cacheKey, raw, 3*time.Hour).Err()
		}
	}
	return out, nil
}
