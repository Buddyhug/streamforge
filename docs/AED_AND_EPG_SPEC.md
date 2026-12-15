# Advanced EPG Dummies (AED) & EPG Formatting Specification

## 1. Two-Line Program Titles & Expanded EPG Formatting

During XMLTV export, each `<programme>` passes through the `EPGFormatter`:

### Supported Template Variables
- `{{title}}` — Original programme title
- `{{sub_title}}` — Episode title / subtitle
- `{{episode_num}}` — Formatted season/episode (e.g., `S02E05`)
- `{{category}}` — Genre / category
- `{{rating}}` — Content rating (e.g., `TV-MA`)
- `{{live_tag}}` — `[LIVE]` if `is_live == true`, else empty
- `{{new_tag}}` — `[NEW]` if `is_new == true`, else empty

### Two-Line Title Logic
When `two_line_title: true`:
1. Render `line1 = render(title_template)`
2. Render `line2 = render(second_line_template)`
3. If `line2` is non-empty, output `<title lang="en">{line1}&#10;{line2}</title>` (newline inside `<title>`).
4. Apply per-channel `epg_time_offset_min` to both `start` and `stop` timestamps before formatting as `YYYYMMDDHHMMSS +0000`.

## 2. Advanced EPG Dummies (AEDs)

AEDs dynamically synthesize XMLTV `<programme>` records for channels that carry live events (PPV, ESPN+, NFL Sunday Ticket, FloSports, etc.) where the event info is embedded in the provider's channel name.

### Mode A: Regex-Only Event Parser
1. Run `aed_profile.channel_name_regex` against `provider_channel.raw_name`.
   - Example channel name: `PPV 04 | UFC 320: Fighter A vs Fighter B (Sat 10:00 PM ET)`
   - Example regex: `(?P<league>UFC\s+\d+):\s+(?P<team1>.+?)\s+vs\s+(?P<team2>.+?)\s+\((?P<time>[^)]+)\)`
2. Parse `time` using `aed_profile.timezone` (e.g., `America/New_York`) and convert to UTC.
3. Set `stop_time = start_time + default_duration_m`.
4. Render `title_template` and `desc_template` using captured groups.
5. Fill time gaps before `start_time` and after `stop_time` (within the export window) with `fallback_title` / `fallback_desc` blocks (chunked into 3-hour blocks so IPTV EPG grids remain scrollable).

### Mode B: Sports / League Schedule Matcher
1. Extract `team1`, `team2`, or `title` from the channel name via regex (or fuzzy-clean the channel name).
2. Query a pluggable `SportsDataProvider` interface (implement TheSportsDB free/premium API first, cached in Redis for 6 hours):

```go
type SportsEvent struct {
    League      string
    HomeTeam    string
    AwayTeam    string
    StartTime   time.Time
    DurationMin int
    Venue       string
    Description string
}
```

3. Match parsed teams against today's/upcoming league events using trigram/token similarity (`>= 0.65` threshold).
4. Use the authoritative schedule `StartTime`, `Venue`, and `Description` to generate accurate `<programme>` blocks.
5. Fall back to Mode A (regex time) or static filler blocks if no schedule match is found.

## 3. Built-in Curated EPG Database Integration

To support an IPTVBoss-style curated multi-day EPG catalog without hardcoding proprietary scrapers:
- Implement a clean `CuratedEPGClient` that consumes a standard compressed catalog index (`index.json` listing available countries, channel IDs, display names, and logos) and compressed XMLTV shards (`{country}.xml.gz`) from `CURATED_EPG_BASE_URL` using `CURATED_EPG_API_KEY`.
- Store catalog entries in `epg_channels` tagged with `epg_type = 'curated_api'` so users can search, filter by country, and map them natively in the UI.
- Include a mock/local curated EPG fixture server in `backend/testdata/` so development and automated tests work offline.
