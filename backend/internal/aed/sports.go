package aed

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// SportsEvent represents an authoritative upcoming sporting event from an external schedule feed.
type SportsEvent struct {
	League      string    `json:"league"`
	HomeTeam    string    `json:"home_team"`
	AwayTeam    string    `json:"away_team"`
	Title       string    `json:"title"`
	StartTime   time.Time `json:"start_time"`
	DurationMin int       `json:"duration_min"`
	Venue       string    `json:"venue"`
	Description string    `json:"description"`
}

// SportsDataProvider is a pluggable interface for sports schedule APIs (TheSportsDB, ESPN, etc.).
type SportsDataProvider interface {
	FetchEvents(ctx context.Context, leagueID string, day time.Time) ([]SportsEvent, error)
}

// TheSportsDBProvider fetches daily sports schedules from TheSportsDB with 6-hour Redis caching.
type TheSportsDBProvider struct {
	APIKey               string
	BaseURL              string
	HTTPClient           *http.Client
	RedisClient          *redis.Client
	allowPrivateTestURLs bool
}

// NewTheSportsDBProvider creates a TheSportsDB sports schedule client.
func NewTheSportsDBProvider(apiKey, redisURL string) *TheSportsDBProvider {
	if strings.TrimSpace(apiKey) == "" {
		apiKey = "3" // TheSportsDB public free tier key
	}
	var rdb *redis.Client
	if opt, err := redis.ParseURL(redisURL); err == nil {
		rdb = redis.NewClient(opt)
	}
	return &TheSportsDBProvider{
		APIKey:      apiKey,
		BaseURL:     "https://www.thesportsdb.com",
		HTTPClient:  newSportsHTTPClient(false),
		RedisClient: rdb,
	}
}

// SetHTTPClientForTests overrides the guarded outbound client for deterministic
// integration tests. Production code should always use NewTheSportsDBProvider's client.
func (p *TheSportsDBProvider) SetHTTPClientForTests(client *http.Client) {
	if client != nil {
		p.HTTPClient = client
		p.allowPrivateTestURLs = true
	}
}

// Close closes the optional Redis client.
func (p *TheSportsDBProvider) Close() {
	if p.RedisClient != nil {
		_ = p.RedisClient.Close()
	}
}

// FetchEvents queries TheSportsDB eventsday.php for a given date and optional league filter.
func (p *TheSportsDBProvider) FetchEvents(ctx context.Context, leagueID string, day time.Time) ([]SportsEvent, error) {
	dateStr := day.UTC().Format("2006-01-02")
	leagueKey := strings.TrimSpace(leagueID)
	cacheKey := fmt.Sprintf("aed:sports:%s:%s", strings.ToLower(leagueKey), dateStr)

	if p.RedisClient != nil {
		if cached, err := p.RedisClient.Get(ctx, cacheKey).Bytes(); err == nil && len(cached) > 0 {
			var events []SportsEvent
			if json.Unmarshal(cached, &events) == nil {
				return events, nil
			}
		}
	}

	q := url.Values{}
	q.Set("d", dateStr)
	if leagueKey != "" {
		q.Set("l", leagueKey)
	}
	endpoint := fmt.Sprintf("%s/api/v1/json/%s/eventsday.php?%s",
		strings.TrimRight(p.BaseURL, "/"),
		url.PathEscape(p.APIKey),
		q.Encode(),
	)
	if err := validateSportsURL(endpoint, p.allowPrivateTestURLs); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "StreamForge-AED/1.0")

	resp, err := p.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching sports schedule: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("sports schedule API returned HTTP %d", resp.StatusCode)
	}

	var raw struct {
		Events []struct {
			StrEvent       string `json:"strEvent"`
			StrLeague      string `json:"strLeague"`
			StrHomeTeam    string `json:"strHomeTeam"`
			StrAwayTeam    string `json:"strAwayTeam"`
			DateEvent      string `json:"dateEvent"`
			StrTime        string `json:"strTime"`
			StrTimestamp   string `json:"strTimestamp"`
			StrVenue       string `json:"strVenue"`
			StrDescription string `json:"strDescriptionEN"`
		} `json:"events"`
	}
	if err := decodeSportsJSON(resp, &raw); err != nil {
		return nil, fmt.Errorf("decoding sports schedule: %w", err)
	}

	out := make([]SportsEvent, 0, len(raw.Events))
	for _, ev := range raw.Events {
		start := parseSportsEventTime(ev.StrTimestamp, ev.DateEvent, ev.StrTime)
		if start.IsZero() {
			continue
		}
		desc := strings.TrimSpace(ev.StrDescription)
		if desc == "" && ev.StrVenue != "" {
			desc = fmt.Sprintf("%s live from %s", ev.StrLeague, ev.StrVenue)
		}
		out = append(out, SportsEvent{
			League:      strings.TrimSpace(ev.StrLeague),
			HomeTeam:    strings.TrimSpace(ev.StrHomeTeam),
			AwayTeam:    strings.TrimSpace(ev.StrAwayTeam),
			Title:       strings.TrimSpace(ev.StrEvent),
			StartTime:   start.UTC(),
			DurationMin: 180,
			Venue:       strings.TrimSpace(ev.StrVenue),
			Description: desc,
		})
	}

	if p.RedisClient != nil {
		if rawJSON, err := json.Marshal(out); err == nil {
			_ = p.RedisClient.Set(ctx, cacheKey, rawJSON, 6*time.Hour).Err()
		}
	}
	return out, nil
}

func parseSportsEventTime(ts, dateStr, timeStr string) time.Time {
	if s := strings.TrimSpace(ts); s != "" {
		for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
			if t, err := time.Parse(layout, s); err == nil {
				return t.UTC()
			}
		}
	}
	if d := strings.TrimSpace(dateStr); d != "" {
		tPart := strings.TrimSpace(timeStr)
		if tPart == "" {
			tPart = "20:00:00"
		}
		if len(tPart) == 5 {
			tPart += ":00"
		}
		if t, err := time.Parse("2006-01-02 15:04:05", d+" "+tPart); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// TeamSimilarity computes Dice-Sørensen character bigram + token similarity in [0.0, 1.0].
func TeamSimilarity(a, b string) float64 {
	na := normalizeSportsToken(a)
	nb := normalizeSportsToken(b)
	if na == "" || nb == "" {
		return 0
	}
	if na == nb {
		return 1.0
	}
	if strings.Contains(na, nb) || strings.Contains(nb, na) {
		return 0.85
	}

	bigrams := func(s string) map[string]int {
		m := make(map[string]int)
		runes := []rune(s)
		for i := 0; i+1 < len(runes); i++ {
			bg := string(runes[i : i+2])
			m[bg]++
		}
		return m
	}

	ba := bigrams(na)
	bb := bigrams(nb)
	if len(ba) == 0 || len(bb) == 0 {
		return 0
	}
	inter := 0
	totalA := 0
	totalB := 0
	for k, va := range ba {
		totalA += va
		if vb, ok := bb[k]; ok {
			if va < vb {
				inter += va
			} else {
				inter += vb
			}
		}
	}
	for _, vb := range bb {
		totalB += vb
	}
	return (2.0 * float64(inter)) / float64(totalA+totalB)
}

func normalizeSportsToken(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == ' ' {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// MatchBestSportsEvent finds the highest-scoring SportsEvent matching team1 & team2 (>= 0.65 threshold).
func MatchBestSportsEvent(team1, team2, rawTitle string, events []SportsEvent) (*SportsEvent, float64) {
	var best *SportsEvent
	bestScore := 0.0

	for i := range events {
		ev := &events[i]
		var score float64
		if team1 != "" && team2 != "" && ev.HomeTeam != "" && ev.AwayTeam != "" {
			direct := (TeamSimilarity(team1, ev.HomeTeam) + TeamSimilarity(team2, ev.AwayTeam)) / 2.0
			swapped := (TeamSimilarity(team1, ev.AwayTeam) + TeamSimilarity(team2, ev.HomeTeam)) / 2.0
			score = direct
			if swapped > score {
				score = swapped
			}
		} else {
			candidate := rawTitle
			if candidate == "" {
				candidate = strings.TrimSpace(team1 + " vs " + team2)
			}
			score = TeamSimilarity(candidate, ev.Title)
		}

		if score >= 0.65 && score > bestScore {
			bestScore = score
			best = ev
		}
	}
	return best, bestScore
}
