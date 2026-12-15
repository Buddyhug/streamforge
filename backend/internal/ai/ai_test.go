package ai_test

import (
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

	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/ai"
	"github.com/streamforge/backend/internal/config"
	"github.com/streamforge/backend/internal/crypto"
	"github.com/streamforge/backend/internal/db"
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
