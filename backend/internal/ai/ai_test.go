package ai_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/aed"
	"github.com/streamforge/backend/internal/ai"
	"github.com/streamforge/backend/internal/config"
	"github.com/streamforge/backend/internal/crypto"
	"github.com/streamforge/backend/internal/db"
	"github.com/streamforge/backend/internal/export"
	"github.com/streamforge/backend/internal/ingest"
	"github.com/streamforge/backend/internal/layout"
)

func TestGeminiAndOpenAIClients(t *testing.T) {
	// 1. Test Gemini API client (JSON mode + Google Search Grounding mode).
	var gotSearchTool bool
	geminiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), `"google_search"`) {
			gotSearchTool = true
		}
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"{\"ok\":true}"}]}}]}`))
	}))
	defer geminiSrv.Close()

	gc := ai.NewGeminiClient("test-gemini-key", "gemini-2.5-flash", geminiSrv.URL)
	out, err := gc.Generate(context.Background(), ai.GenerateRequest{
		SystemPrompt: "Be concise",
		UserPrompt:   "Hello",
		JSONMode:     true,
		UseWebSearch: true,
	})
	if err != nil || out != `{"ok":true}` || !gotSearchTool {
		t.Fatalf("GeminiClient failed: out=%q search=%v err=%v", out, gotSearchTool, err)
	}

	// 2. Test OpenAI-compatible / Ollama client + markdown fence JSON extraction.
	ollamaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"` + "```json\\n{\\\"matches\\\":[]}\\n```" + `"}}]}`))
	}))
	defer ollamaSrv.Close()

	oc := ai.NewOpenAICompatClient("ollama", "", "llama3.2", ollamaSrv.URL)
	out2, err := oc.Generate(context.Background(), ai.GenerateRequest{
		UserPrompt: "Match channels",
		JSONMode:   true,
	})
	if err != nil {
		t.Fatalf("Ollama client failed: %v", err)
	}
	if extracted := ai.ExtractJSON(out2); extracted != `{"matches":[]}` {
		t.Fatalf("ExtractJSON failed: got %q", extracted)
	}
}

type mockSemanticLLM struct {
	callCount int
}

func (m *mockSemanticLLM) Name() string { return "mock:gemini-2.5-flash" }

func (m *mockSemanticLLM) Generate(_ context.Context, req ai.GenerateRequest) (string, error) {
	m.callCount++
	// Parse the candidate list from the prompt so we match cryptic names to real candidate UUIDs!
	idx := strings.IndexByte(req.UserPrompt, '[')
	if idx < 0 {
		return `{"matches":[]}`, nil
	}
	var items []struct {
		LayoutChannelID string `json:"layout_channel_id"`
		ProviderRawName string `json:"provider_raw_name"`
		Candidates      []struct {
			EPGChannelID string `json:"epg_channel_id"`
			DisplayName  string `json:"display_name"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal([]byte(req.UserPrompt[idx:]), &items); err != nil {
		return "", err
	}

	type match struct {
		LayoutChannelID string  `json:"layout_channel_id"`
		EPGChannelID    string  `json:"epg_channel_id"`
		Confidence      float64 `json:"confidence"`
		Reason          string  `json:"reason"`
	}
	var matches []match
	for _, it := range items {
		raw := strings.ToLower(it.ProviderRawName)
		for _, c := range it.Candidates {
			dn := strings.ToLower(c.DisplayName)
			if strings.Contains(raw, "sky sp me") && strings.Contains(dn, "sky sports main event") {
				matches = append(matches, match{
					LayoutChannelID: it.LayoutChannelID,
					EPGChannelID:    c.EPGChannelID,
					Confidence:      0.96,
					Reason:          "Abbreviation 'SKY SP ME' maps to UK 'Sky Sports Main Event'",
				})
				break
			}
			if strings.Contains(raw, "nbcs bay") && strings.Contains(dn, "nbc sports bay area") {
				matches = append(matches, match{
					LayoutChannelID: it.LayoutChannelID,
					EPGChannelID:    c.EPGChannelID,
					Confidence:      0.93,
					Reason:          "Abbreviation 'NBCS Bay Area+' maps to 'NBC Sports Bay Area'",
				})
				break
			}
		}
	}
	b, _ := json.Marshal(map[string]any{"matches": matches})
	return string(b), nil
}

func TestAISmartEPGAutoMapperEndToEnd(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL AI EPG integration test")
	}

	ctx := context.Background()
	pool, err := db.Connect(ctx, dbURL)
	if err != nil {
		t.Fatalf("db.Connect failed: %v", err)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("db.Migrate failed: %v", err)
	}

	key := make([]byte, 32)
	_, _ = rand.Read(key)
	cipher, _ := crypto.NewCipher(key)

	ingestSvc := ingest.NewService(pool, cipher)
	layoutSvc := layout.NewService(pool)
	aiSvc := ai.NewService(pool, "redis://redis:6379/3", cipher, &config.Config{})
	defer aiSvc.Close()

	mockLLM := &mockSemanticLLM{}
	aiSvc.SetClientOverride(mockLLM)

	// 1. Seed cryptic/abbreviated IPTV channels with empty tvg-id.
	srcID := uuid.New()
	sEnc, _ := cipher.EncryptString("http://ai-test.local/p.m3u8")
	_, _ = pool.Exec(ctx, `INSERT INTO sources (id, name, source_type, base_url_enc, sync_interval_mins) VALUES ($1, 'AI Test Source', 'm3u_url', $2, 0)`, srcID, sEnc)
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM sources WHERE id = $1`, srcID) }()

	m3u := `#EXTM3U
#EXTINF:-1 group-title="UK Sports",UK | SKY SP ME 4K RAW
http://ai-test.local/live/u/p/1.ts
#EXTINF:-1 group-title="US Regional Sports",US: NBCS Bay Area+ 60FPS
http://ai-test.local/live/u/p/2.ts
`
	if _, err := ingestSvc.SyncM3UReader(ctx, srcID, strings.NewReader(m3u)); err != nil {
		t.Fatalf("SyncM3UReader failed: %v", err)
	}

	// 2. Seed EPG catalog with full official names.
	epgID := uuid.New()
	eEnc, _ := cipher.EncryptString("http://ai-test.local/epg.xml")
	_, _ = pool.Exec(ctx, `INSERT INTO epg_sources (id, name, epg_type, url_enc, priority) VALUES ($1, 'AI Test EPG', 'xmltv_url', $2, 1)`, epgID, eEnc)
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM epg_sources WHERE id = $1`, epgID) }()

	suf := uuid.New().String()[:6]
	xml := fmt.Sprintf(`<?xml version="1.0"?><tv>
		<channel id="skysports.main.%s.uk"><display-name>Sky Sports Main Event</display-name></channel>
		<channel id="nbcsports.bayarea.%s.us"><display-name>NBC Sports Bay Area</display-name></channel>
	</tv>`, suf, suf)
	if _, err := ingestSvc.SyncXMLTVReader(ctx, epgID, strings.NewReader(xml)); err != nil {
		t.Fatalf("SyncXMLTVReader failed: %v", err)
	}

	// 3. Create layout with both unmapped cryptic channels.
	lay, _ := layoutSvc.CreateLayout(ctx, "AI EPG Test Layout", nil, 1, 7)
	defer func() { _ = layoutSvc.DeleteLayout(ctx, lay.ID) }()
	grp, _ := layoutSvc.CreateGroup(ctx, lay.ID, "Sports", nil)

	rows, _ := pool.Query(ctx, `SELECT id FROM provider_channels WHERE source_id = $1`, srcID)
	var pcIDs []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		_ = rows.Scan(&id)
		pcIDs = append(pcIDs, id)
	}
	rows.Close()
	_, _ = layoutSvc.BulkAddChannels(ctx, lay.ID, grp.ID, pcIDs)

	// 4. Dry-run AI Smart Auto-Mapper — must find BOTH cryptic matches without mutating DB!
	dryRes, err := aiSvc.SmartMapLayout(ctx, lay.ID, ai.SmartMapRequest{
		DryRun:        true,
		MinConfidence: 0.70,
		Limit:         20,
	})
	if err != nil {
		t.Fatalf("SmartMapLayout dry-run failed: %v", err)
	}
	if dryRes.Matched != 2 || dryRes.Applied != 0 {
		t.Fatalf("expected 2 AI suggestions & 0 applied in dry-run, got %+v", dryRes)
	}

	// 5. Commit approved matches & verify persisted in layout_channels!
	var approved []ai.ApprovedMatch
	for _, s := range dryRes.Suggestions {
		approved = append(approved, ai.ApprovedMatch{
			LayoutChannelID: s.LayoutChannelID,
			EPGChannelID:    s.EPGChannelID,
		})
	}
	applied, err := aiSvc.ApplyMatches(ctx, lay.ID, approved, true)
	if err != nil || applied != 2 {
		t.Fatalf("ApplyMatches failed: applied=%d err=%v", applied, err)
	}

	chans, _ := layoutSvc.ListChannels(ctx, lay.ID, &grp.ID, "", nil)
	for _, ch := range chans {
		if ch.EPGChannelID == nil || !ch.EPGMappingLocked {
			t.Fatalf("expected channel %q to be mapped & locked after AI apply", ch.CustomName)
		}
	}
	t.Log("Verified AI Smart EPG Auto-Mapper: cryptic abbreviations matched semantically with dry-run preview and transactional apply")
}

type mockPPVAndEnrichLLM struct {
	eventTime time.Time
}

func (m *mockPPVAndEnrichLLM) Name() string { return "mock:gemini-grounding" }

func (m *mockPPVAndEnrichLLM) Generate(_ context.Context, req ai.GenerateRequest) (string, error) {
	if strings.Contains(req.UserPrompt, "Provider channel name:") {
		payload := map[string]any{
			"has_event":      true,
			"title":          "NBA: Los Angeles Lakers at Boston Celtics",
			"league":         "NBA",
			"team1":          "Los Angeles Lakers",
			"team2":          "Boston Celtics",
			"start_time_iso": m.eventTime.UTC().Format(time.RFC3339),
			"duration_min":   150,
			"venue":          "TD Garden",
			"description":    "Historic NBA rivalry clash live from TD Garden in Boston.",
			"category":       "Sports",
		}
		b, _ := json.Marshal(payload)
		return string(b), nil
	}

	// Guide enrichment & translation mock
	idx := strings.IndexByte(req.UserPrompt, '[')
	var progs []struct {
		ProgrammeID int64  `json:"programme_id"`
		Title       string `json:"title"`
	}
	_ = json.Unmarshal([]byte(req.UserPrompt[idx:]), &progs)

	out := make([]map[string]any, 0, len(progs))
	for _, p := range progs {
		if strings.Contains(p.Title, "El Clásico") {
			out = append(out, map[string]any{
				"programme_id": p.ProgrammeID,
				"title":        "El Clásico Live",
				"sub_title":    "Real Madrid vs Barcelona",
				"description":  "Live coverage of Spanish football's biggest derby.",
				"category":     "Sports",
			})
		}
	}
	b, _ := json.Marshal(map[string]any{"programmes": out})
	return string(b), nil
}

func TestAIPPVParserAndEnricherEndToEnd(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL AI PPV & Enricher test")
	}

	ctx := context.Background()
	pool, err := db.Connect(ctx, dbURL)
	if err != nil {
		t.Fatalf("db.Connect failed: %v", err)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("db.Migrate failed: %v", err)
	}

	key := make([]byte, 32)
	_, _ = rand.Read(key)
	cipher, _ := crypto.NewCipher(key)

	eventTime := time.Now().UTC().Truncate(time.Hour).Add(2 * time.Hour)
	ingestSvc := ingest.NewService(pool, cipher)
	layoutSvc := layout.NewService(pool)
	exportSvc := export.NewService(pool, cipher)
	aedSvc := aed.NewService(pool, cipher, nil)
	aiSvc := ai.NewService(pool, "redis://redis:6379/3", cipher, &config.Config{})
	defer aiSvc.Close()

	aiSvc.SetClientOverride(&mockPPVAndEnrichLLM{eventTime: eventTime})
	aedSvc.SetAIParser(aiSvc)

	// 1. Test Zero-Regex AI PPV Parser wired into AED -> XMLTV export!
	srcID := uuid.New()
	sEnc, _ := cipher.EncryptString("http://aippv.local/p.m3u8")
	_, _ = pool.Exec(ctx, `INSERT INTO sources (id, name, source_type, base_url_enc, sync_interval_mins) VALUES ($1, 'AI PPV Src', 'm3u_url', $2, 0)`, srcID, sEnc)
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM sources WHERE id = $1`, srcID) }()

	suf := uuid.New().String()[:6]
	esTag := "laliga." + suf + ".es"
	m3u := fmt.Sprintf(`#EXTM3U
#EXTINF:-1 group-title="ESPN+",ESPN+ 14 | 8:30PM ET - Lakers @ Celtics - NBA
http://aippv.local/live/u/p/14.ts
#EXTINF:-1 tvg-id="%s" group-title="LaLiga",ES | LaLiga TV HD
http://aippv.local/live/u/p/15.ts
`, esTag)
	_, _ = ingestSvc.SyncM3UReader(ctx, srcID, strings.NewReader(m3u))

	// Upload sparse Spanish XMLTV guide for channel 2.
	epgID := uuid.New()
	eEnc, _ := cipher.EncryptString("http://aippv.local/e.xml")
	_, _ = pool.Exec(ctx, `INSERT INTO epg_sources (id, name, epg_type, url_enc, priority) VALUES ($1, 'Spanish Sparse EPG', 'xmltv_url', $2, 1)`, epgID, eEnc)
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM epg_sources WHERE id = $1`, epgID) }()

	now := time.Now().UTC().Truncate(time.Hour)
	xmlData := fmt.Sprintf(`<?xml version="1.0"?><tv><channel id="%s"><display-name>LaLiga TV</display-name></channel><programme start="%s" stop="%s" channel="%s"><title>El Clásico en Vivo</title></programme></tv>`,
		esTag, now.Format("20060102150405 +0000"), now.Add(2*time.Hour).Format("20060102150405 +0000"), esTag)
	_, _ = ingestSvc.SyncXMLTVReader(ctx, epgID, strings.NewReader(xmlData))

	// Create Zero-Regex ai_parser AED profile.
	prof, err := aedSvc.CreateProfile(ctx, aed.Profile{
		Name:             "Zero-Regex AI Sports",
		Mode:             "ai_parser",
		DefaultDurationM: 180,
		Timezone:         "America/New_York",
		TitleTemplate:    "{{title}}",
		DescTemplate:     "{{desc}}",
		FallbackTitle:    "No Live Event",
		FallbackDesc:     "Standby",
	})
	if err != nil {
		t.Fatalf("CreateProfile(ai_parser) failed: %v", err)
	}
	defer func() { _ = aedSvc.DeleteProfile(ctx, prof.ID) }()

	lay, _ := layoutSvc.CreateLayout(ctx, "AI PPV & Translate Layout", nil, 1, 2)
	defer func() { _ = layoutSvc.DeleteLayout(ctx, lay.ID) }()
	grp, _ := layoutSvc.CreateGroup(ctx, lay.ID, "Sports", nil)

	rows, _ := pool.Query(ctx, `SELECT id FROM provider_channels WHERE source_id = $1`, srcID)
	var pcIDs []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		_ = rows.Scan(&id)
		pcIDs = append(pcIDs, id)
	}
	rows.Close()
	_, _ = layoutSvc.BulkAddChannels(ctx, lay.ID, grp.ID, pcIDs)

	chans, _ := layoutSvc.ListChannels(ctx, lay.ID, &grp.ID, "", nil)
	for _, ch := range chans {
		if strings.Contains(ch.CustomName, "Lakers") {
			if err := layoutSvc.UpdateChannel(ctx, lay.ID, ch.ID, layout.ChannelUpdate{AEDProfileID: &prof.ID}); err != nil {
				t.Fatalf("assigning ai_parser profile failed: %v", err)
			}
		}
	}

	aedStats, err := aedSvc.SyncLayoutAEDs(ctx, lay.ID)
	if err != nil || aedStats.ChannelsProcessed != 1 {
		t.Fatalf("SyncLayoutAEDs(ai_parser) failed: stats=%+v err=%v", aedStats, err)
	}

	// 2. Test AI Guide Enricher & Translator (dry-run + commit)!
	enrichRes, err := aiSvc.EnrichLayoutGuide(ctx, lay.ID, ai.EnrichRequest{
		DryRun:                  false,
		FillMissingDescriptions: true,
		TargetLanguage:          "English",
		Limit:                   20,
	})
	if err != nil || enrichRes.Applied < 1 {
		t.Fatalf("EnrichLayoutGuide failed: res=%+v err=%v", enrichRes, err)
	}

	// 3. Export trimmed XMLTV and verify BOTH the AI-parsed NBA event AND the translated/enriched El Clásico appear!
	var xmlBuf bytes.Buffer
	if _, _, err := exportSvc.StreamLayoutXMLTV(ctx, lay.ID, &xmlBuf, false); err != nil {
		t.Fatalf("StreamLayoutXMLTV failed: %v", err)
	}
	xmlOut := xmlBuf.String()
	if !strings.Contains(xmlOut, "Los Angeles Lakers at Boston Celtics") || !strings.Contains(xmlOut, "TD Garden") {
		t.Fatalf("trimmed XMLTV missing AI-parsed PPV event:\n%s", xmlOut)
	}
	if !strings.Contains(xmlOut, "El Clásico Live") || !strings.Contains(xmlOut, "Spanish football") {
		t.Fatalf("trimmed XMLTV missing AI-translated & enriched programme:\n%s", xmlOut)
	}
	t.Log("Verified AI EPG #2 (Zero-Regex AI PPV Parser) and #3 (AI Guide Enricher & Translator) end-to-end into trimmed XMLTV")
}
