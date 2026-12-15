package ai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/streamforge/backend/internal/config"
	"github.com/streamforge/backend/internal/crypto"
)

// SettingsDTO is the public AI provider configuration (never exposes raw API keys).
type SettingsDTO struct {
	Provider              string    `json:"provider"` // gemini | openai_compat | ollama
	Model                 string    `json:"model"`
	BaseURL               string    `json:"base_url"`
	HasAPIKey             bool      `json:"has_api_key"`
	EnableSearchGrounding bool      `json:"enable_search_grounding"`
	UpdatedAt             time.Time `json:"updated_at"`
}

// UpdateSettingsInput updates the active AI provider configuration.
type UpdateSettingsInput struct {
	Provider              string  `json:"provider"`
	Model                 string  `json:"model"`
	BaseURL               string  `json:"base_url"`
	APIKey                *string `json:"api_key"` // nil = keep existing key; empty string = clear key
	EnableSearchGrounding bool    `json:"enable_search_grounding"`
}

// MatchSuggestion represents one AI-recommended Channel -> EPG mapping.
type MatchSuggestion struct {
	LayoutChannelID uuid.UUID `json:"layout_channel_id"`
	ChannelName     string    `json:"channel_name"`
	ProviderRawName string    `json:"provider_raw_name"`
	GroupName       string    `json:"group_name"`
	EPGChannelID    uuid.UUID `json:"epg_channel_id"`
	EPGXMLTVID      string    `json:"epg_xmltv_id"`
	EPGDisplayName  string    `json:"epg_display_name"`
	EPGCountry      *string   `json:"epg_country"`
	Confidence      float64   `json:"confidence"`
	Reason          string    `json:"reason"`
	Applied         bool      `json:"applied"`
}

// SmartMapRequest configures an AI EPG auto-mapping run.
type SmartMapRequest struct {
	DryRun        bool    `json:"dry_run"`
	MinConfidence float64 `json:"min_confidence"`
	Limit         int     `json:"limit"`
	LockMappings  bool    `json:"lock_mappings"`
}

// SmartMapResult summarizes the AI Auto-Mapper output.
type SmartMapResult struct {
	DryRun        bool              `json:"dry_run"`
	Provider      string            `json:"provider"`
	Scanned       int               `json:"scanned"`
	Matched       int               `json:"matched"`
	Applied       int               `json:"applied"`
	Suggestions   []MatchSuggestion `json:"suggestions"`
	DurationMs    int64             `json:"duration_ms"`
}

// ApprovedMatch is submitted by the user after reviewing dry-run suggestions.
type ApprovedMatch struct {
	LayoutChannelID uuid.UUID `json:"layout_channel_id"`
	EPGChannelID    uuid.UUID `json:"epg_channel_id"`
}

// Service manages AI provider settings, client instantiation, and AI EPG features.
type Service struct {
	pool           *pgxpool.Pool
	redisClient    *redis.Client
	cipher         *crypto.Cipher
	cfg            *config.Config
	clientOverride Client // Optional override for offline unit/integration tests
}

// NewService constructs an AI EPG Service.
func NewService(pool *pgxpool.Pool, redisURL string, cipher *crypto.Cipher, cfg *config.Config) *Service {
	var rdb *redis.Client
	if opt, err := redis.ParseURL(redisURL); err == nil {
		rdb = redis.NewClient(opt)
	}
	return &Service{
		pool:        pool,
		redisClient: rdb,
		cipher:      cipher,
		cfg:         cfg,
	}
}

// Close releases optional Redis client connections.
func (s *Service) Close() {
	if s.redisClient != nil {
		_ = s.redisClient.Close()
	}
}

// SetClientOverride injects a mock/custom Client for testing.
func (s *Service) SetClientOverride(c Client) {
	s.clientOverride = c
}

// GetSettings returns the current AI configuration (falling back to .env defaults if no key saved in DB).
func (s *Service) GetSettings(ctx context.Context) (*SettingsDTO, error) {
	var dto SettingsDTO
	var keyEnc []byte
	err := s.pool.QueryRow(ctx, `
		SELECT provider, model, base_url, api_key_enc, enable_search_grounding, updated_at
		FROM ai_settings WHERE id = 1
	`).Scan(&dto.Provider, &dto.Model, &dto.BaseURL, &keyEnc, &dto.EnableSearchGrounding, &dto.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("loading ai_settings: %w", err)
	}
	dto.HasAPIKey = len(keyEnc) > 0 || (s.cfg != nil && s.cfg.AIAPIKey != "")
	return &dto, nil
}

// UpdateSettings validates and saves the AI provider configuration with AES-256-GCM key encryption.
func (s *Service) UpdateSettings(ctx context.Context, in UpdateSettingsInput) (*SettingsDTO, error) {
	in.Provider = strings.TrimSpace(in.Provider)
	if in.Provider != "gemini" && in.Provider != "openai_compat" && in.Provider != "ollama" {
		return nil, fmt.Errorf("provider must be gemini, openai_compat, or ollama")
	}
	in.Model = strings.TrimSpace(in.Model)
	if in.Model == "" {
		switch in.Provider {
		case "gemini":
			in.Model = "gemini-2.5-flash"
		case "ollama":
			in.Model = "llama3.2"
		default:
			in.Model = "gpt-4o-mini"
		}
	}

	updateKey := false
	var keyEnc []byte
	if in.APIKey != nil {
		updateKey = true
		trimmed := strings.TrimSpace(*in.APIKey)
		if trimmed != "" {
			var err error
			keyEnc, err = s.cipher.EncryptString(trimmed)
			if err != nil {
				return nil, fmt.Errorf("encrypting ai api key: %w", err)
			}
		}
	}

	_, err := s.pool.Exec(ctx, `
		UPDATE ai_settings
		SET
			provider                = $1,
			model                   = $2,
			base_url                = $3,
			api_key_enc             = CASE WHEN $4 THEN $5 ELSE api_key_enc END,
			enable_search_grounding = $6,
			updated_at              = NOW()
		WHERE id = 1
	`, in.Provider, in.Model, strings.TrimSpace(in.BaseURL), updateKey, keyEnc, in.EnableSearchGrounding)
	if err != nil {
		return nil, err
	}
	return s.GetSettings(ctx)
}

func (s *Service) resolveClient(ctx context.Context) (Client, bool, error) {
	if s.clientOverride != nil {
		return s.clientOverride, false, nil
	}

	var provider, model, baseURL string
	var keyEnc []byte
	var grounding bool
	err := s.pool.QueryRow(ctx, `
		SELECT provider, model, base_url, api_key_enc, enable_search_grounding
		FROM ai_settings WHERE id = 1
	`).Scan(&provider, &model, &baseURL, &keyEnc, &grounding)
	if err != nil {
		return nil, false, err
	}

	apiKey := ""
	if len(keyEnc) > 0 {
		apiKey, err = s.cipher.DecryptString(keyEnc)
		if err != nil {
			return nil, false, fmt.Errorf("decrypting ai api key: %w", err)
		}
	} else if s.cfg != nil && s.cfg.AIAPIKey != "" {
		apiKey = s.cfg.AIAPIKey
	}
	if baseURL == "" && s.cfg != nil && s.cfg.AIBaseURL != "" {
		baseURL = s.cfg.AIBaseURL
	}

	switch provider {
	case "gemini":
		return NewGeminiClient(apiKey, model, baseURL), grounding, nil
	case "openai_compat", "ollama":
		return NewOpenAICompatClient(provider, apiKey, model, baseURL), false, nil
	default:
		return nil, false, fmt.Errorf("unsupported AI provider: %s", provider)
	}
}

// TestConnection verifies the configured AI provider responds cleanly.
func (s *Service) TestConnection(ctx context.Context) (string, string, int64, error) {
	started := time.Now()
	client, _, err := s.resolveClient(ctx)
	if err != nil {
		return "", "", 0, err
	}
	reply, err := client.Generate(ctx, GenerateRequest{
		SystemPrompt: "Reply with a short JSON object: {\"ok\": true, \"message\": \"ready\"}",
		UserPrompt:   "Ping test from StreamForge IPTV Editor.",
		JSONMode:     true,
	})
	if err != nil {
		return client.Name(), "", time.Since(started).Milliseconds(), err
	}
	return client.Name(), reply, time.Since(started).Milliseconds(), nil
}

// TranslateTexts translates a batch of subtitle cue lines into targetLanguage using the configured AI provider,
// preserving exact array length and order.
func (s *Service) TranslateTexts(ctx context.Context, lines []string, targetLanguage string) ([]string, error) {
	if len(lines) == 0 {
		return nil, nil
	}
	client, _, err := s.resolveClient(ctx)
	if err != nil {
		return nil, err
	}

	inputJSON, _ := json.Marshal(map[string]any{
		"target_language": targetLanguage,
		"lines":           lines,
	})
	raw, err := client.Generate(ctx, GenerateRequest{
		SystemPrompt: "You are a professional subtitle translator. Translate every string in `lines` naturally into `target_language`, preserving line breaks and tone. Return ONLY valid JSON: {\"translations\": [\"...\"]} with the EXACT same array length and order as `lines`.",
		UserPrompt:   string(inputJSON),
		JSONMode:     true,
	})
	if err != nil {
		return nil, err
	}
	cleaned := strings.TrimSpace(raw)
	if idx := strings.Index(cleaned, "{"); idx >= 0 {
		if end := strings.LastIndex(cleaned, "}"); end > idx {
			cleaned = cleaned[idx : end+1]
		}
	}
	var parsed struct {
		Translations []string `json:"translations"`
	}
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		return nil, fmt.Errorf("parsing AI subtitle translation JSON: %w", err)
	}
	if len(parsed.Translations) != len(lines) {
		// Pad or trim gracefully if LLM drifted by 1
		out := make([]string, len(lines))
		for i := range lines {
			if i < len(parsed.Translations) && strings.TrimSpace(parsed.Translations[i]) != "" {
				out[i] = parsed.Translations[i]
			} else {
				out[i] = lines[i]
			}
		}
		return out, nil
	}
	return parsed.Translations, nil
}

type unmappedChannel struct {
	ID              uuid.UUID
	CustomName      string
	ProviderRawName string
	GroupName       string
	TvgID           string
	NormalizedName  string
}

type epgCandidate struct {
	ID          uuid.UUID `json:"epg_channel_id"`
	XMLTVID     string    `json:"xmltv_id"`
	DisplayName string    `json:"display_name"`
	CountryCode *string   `json:"country_code,omitempty"`
}

// SmartMapLayout runs the hybrid candidate retrieval + LLM semantic EPG auto-mapper on unmapped channels.
func (s *Service) SmartMapLayout(ctx context.Context, layoutID uuid.UUID, req SmartMapRequest) (*SmartMapResult, error) {
	started := time.Now()
	if req.MinConfidence <= 0 || req.MinConfidence > 1 {
		req.MinConfidence = 0.70
	}
	if req.Limit <= 0 || req.Limit > 100 {
		req.Limit = 30
	}

	client, _, err := s.resolveClient(ctx)
	if err != nil {
		return nil, err
	}

	// 1. Fetch unmapped, unlocked channels in the layout.
	rows, err := s.pool.Query(ctx, `
		SELECT
			lc.id, lc.custom_name, pc.raw_name, lg.name,
			COALESCE(pc.tvg_id, ''), pc.normalized_name
		FROM layout_channels lc
		JOIN layout_groups lg ON lg.id = lc.layout_group_id
		JOIN provider_channels pc ON pc.id = lc.provider_channel_id
		WHERE lc.layout_id = $1
		  AND lc.epg_channel_id IS NULL
		  AND lc.aed_profile_id IS NULL
		  AND lc.epg_mapping_locked = FALSE
		  AND lc.is_hidden = FALSE
		ORDER BY lg.sort_order ASC, lc.sort_order ASC
		LIMIT $2
	`, layoutID, req.Limit)
	if err != nil {
		return nil, fmt.Errorf("loading unmapped layout channels: %w", err)
	}

	unmapped := make([]unmappedChannel, 0)
	for rows.Next() {
		var u unmappedChannel
		if err := rows.Scan(&u.ID, &u.CustomName, &u.ProviderRawName, &u.GroupName, &u.TvgID, &u.NormalizedName); err != nil {
			rows.Close()
			return nil, err
		}
		unmapped = append(unmapped, u)
	}
	rows.Close()

	result := &SmartMapResult{
		DryRun:      req.DryRun,
		Provider:    client.Name(),
		Scanned:     len(unmapped),
		Suggestions: []MatchSuggestion{},
	}
	if len(unmapped) == 0 {
		result.DurationMs = time.Since(started).Milliseconds()
		return result, nil
	}

	// 2. For each unmapped channel, retrieve top 12 candidate EPG channels via PostgreSQL pg_trgm + token match.
	type promptItem struct {
		LayoutChannelID string         `json:"layout_channel_id"`
		CustomName      string         `json:"custom_name"`
		ProviderRawName string         `json:"provider_raw_name"`
		GroupName       string         `json:"group_name"`
		TvgID           string         `json:"tvg_id,omitempty"`
		Candidates      []epgCandidate `json:"candidates"`
	}

	channelByID := make(map[uuid.UUID]unmappedChannel, len(unmapped))
	candLookup := make(map[uuid.UUID]epgCandidate)
	itemsWithCands := make([]promptItem, 0, len(unmapped))

	for _, ch := range unmapped {
		channelByID[ch.ID] = ch
		cands, err := s.fetchCandidatesForChannel(ctx, ch, 12)
		if err != nil || len(cands) == 0 {
			continue
		}
		for _, c := range cands {
			candLookup[c.ID] = c
		}
		itemsWithCands = append(itemsWithCands, promptItem{
			LayoutChannelID: ch.ID.String(),
			CustomName:      ch.CustomName,
			ProviderRawName: ch.ProviderRawName,
			GroupName:       ch.GroupName,
			TvgID:           ch.TvgID,
			Candidates:      cands,
		})
	}

	if len(itemsWithCands) == 0 {
		result.DurationMs = time.Since(started).Milliseconds()
		return result, nil
	}

	// 3. Process in chunks of 15 channels per LLM call to keep prompts crisp and accurate.
	const chunkSize = 15
	for i := 0; i < len(itemsWithCands); i += chunkSize {
		end := i + chunkSize
		if end > len(itemsWithCands) {
			end = len(itemsWithCands)
		}
		chunk := itemsWithCands[i:end]

		chunkJSON, _ := json.Marshal(chunk)
		rawReply, err := s.callCachedMapperLLM(ctx, client, chunkJSON)
		if err != nil {
			return nil, err
		}

		var llmOut struct {
			Matches []struct {
				LayoutChannelID string  `json:"layout_channel_id"`
				EPGChannelID    string  `json:"epg_channel_id"`
				Confidence      float64 `json:"confidence"`
				Reason          string  `json:"reason"`
			} `json:"matches"`
		}
		if err := json.Unmarshal([]byte(ExtractJSON(rawReply)), &llmOut); err != nil {
			return nil, fmt.Errorf("parsing AI EPG mapper JSON: %w", err)
		}

		for _, m := range llmOut.Matches {
			if m.Confidence < req.MinConfidence {
				continue
			}
			lcID, err1 := uuid.Parse(strings.TrimSpace(m.LayoutChannelID))
			ecID, err2 := uuid.Parse(strings.TrimSpace(m.EPGChannelID))
			if err1 != nil || err2 != nil {
				continue
			}
			ch, okCh := channelByID[lcID]
			cand, okCand := candLookup[ecID]
			// Strictly validate against real candidate IDs — prevents hallucinated IDs.
			if !okCh || !okCand {
				continue
			}
			result.Suggestions = append(result.Suggestions, MatchSuggestion{
				LayoutChannelID: lcID,
				ChannelName:     ch.CustomName,
				ProviderRawName: ch.ProviderRawName,
				GroupName:       ch.GroupName,
				EPGChannelID:    ecID,
				EPGXMLTVID:      cand.XMLTVID,
				EPGDisplayName:  cand.DisplayName,
				EPGCountry:      cand.CountryCode,
				Confidence:      m.Confidence,
				Reason:          strings.TrimSpace(m.Reason),
			})
		}
	}

	result.Matched = len(result.Suggestions)

	// 4. Commit immediately if dry_run == false.
	if !req.DryRun && len(result.Suggestions) > 0 {
		approved := make([]ApprovedMatch, 0, len(result.Suggestions))
		for _, sug := range result.Suggestions {
			approved = append(approved, ApprovedMatch{
				LayoutChannelID: sug.LayoutChannelID,
				EPGChannelID:    sug.EPGChannelID,
			})
		}
		applied, err := s.ApplyMatches(ctx, layoutID, approved, req.LockMappings)
		if err != nil {
			return nil, err
		}
		result.Applied = applied
		for i := range result.Suggestions {
			result.Suggestions[i].Applied = true
		}
	}

	result.DurationMs = time.Since(started).Milliseconds()
	return result, nil
}

// ApplyMatches commits user-approved AI EPG mappings cleanly inside a transaction.
func (s *Service) ApplyMatches(ctx context.Context, layoutID uuid.UUID, matches []ApprovedMatch, lock bool) (int, error) {
	if len(matches) == 0 {
		return 0, nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	applied := 0
	for _, m := range matches {
		tag, err := tx.Exec(ctx, `
			UPDATE layout_channels
			SET epg_channel_id = $3,
			    epg_mapping_locked = CASE WHEN $4 THEN TRUE ELSE epg_mapping_locked END
			WHERE id = $2 AND layout_id = $1
		`, layoutID, m.LayoutChannelID, m.EPGChannelID, lock)
		if err != nil {
			return applied, err
		}
		if tag.RowsAffected() > 0 {
			applied++
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return applied, nil
}

func (s *Service) fetchCandidatesForChannel(ctx context.Context, ch unmappedChannel, limit int) ([]epgCandidate, error) {
	searchTerm := strings.TrimSpace(ch.NormalizedName)
	if searchTerm == "" {
		searchTerm = strings.ToLower(strings.TrimSpace(ch.CustomName))
	}

	// Build a compact acronym/token prefix (e.g. "sky sp me" -> "sky%") so abbreviated names retrieve relevant candidates.
	firstToken := ""
	if fields := strings.Fields(searchTerm); len(fields) > 0 && len(fields[0]) >= 2 {
		firstToken = fields[0]
	}

	rows, err := s.pool.Query(ctx, `
		SELECT ec.id, ec.xmltv_id, ec.display_name, ec.country_code
		FROM epg_channels ec
		JOIN epg_sources es ON es.id = ec.epg_source_id
		WHERE es.is_enabled = TRUE
		ORDER BY
			GREATEST(
				similarity(ec.normalized_name, $1),
				word_similarity($1, ec.normalized_name),
				CASE WHEN $2 <> '' AND ec.normalized_name LIKE $2 || '%' THEN 0.45 ELSE 0 END,
				CASE WHEN $3 <> '' AND LOWER(ec.xmltv_id) LIKE '%' || LOWER($3) || '%' THEN 0.5 ELSE 0 END
			) DESC,
			es.priority ASC,
			ec.display_name ASC
		LIMIT $4
	`, searchTerm, firstToken, ch.TvgID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]epgCandidate, 0, limit)
	for rows.Next() {
		var c epgCandidate
		if err := rows.Scan(&c.ID, &c.XMLTVID, &c.DisplayName, &c.CountryCode); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Service) callCachedMapperLLM(ctx context.Context, client Client, chunkJSON []byte) (string, error) {
	sum := sha256.Sum256(append([]byte(client.Name()+"|"), chunkJSON...))
	cacheKey := "ai:epgmap:" + hex.EncodeToString(sum[:16])

	if s.redisClient != nil {
		if cached, err := s.redisClient.Get(ctx, cacheKey).Result(); err == nil && cached != "" {
			return cached, nil
		}
	}

	systemPrompt := `You are an expert IPTV & broadcast television EPG catalog specialist.
Your job is to match unmapped IPTV channels (which often have country prefixes like "UK |", "US:", quality tags like "4K/FHD/RAW/60FPS", or cryptic abbreviations like "SKY SP ME" = "Sky Sports Main Event", "NBCS" = "NBC Sports", "TSN4" = "TSN 4") to the single best matching candidate from each channel's provided "candidates" list.

Rules:
1. ONLY select an epg_channel_id that appears verbatim in that channel's "candidates" array. Never invent IDs.
2. Pay close attention to regional/country cues (US, UK, CA, DE, East/West feeds, +1 timeshift feeds).
3. If no candidate is a confident real match, OMIT that channel from "matches".
4. Return strict JSON with schema:
{
  "matches": [
    {
      "layout_channel_id": "uuid",
      "epg_channel_id": "uuid",
      "confidence": 0.95,
      "reason": "Short 1-sentence explanation"
    }
  ]
}`

	reply, err := client.Generate(ctx, GenerateRequest{
		SystemPrompt: systemPrompt,
		UserPrompt:   "Match each unmapped channel to its best EPG candidate:\n" + string(chunkJSON),
		JSONMode:     true,
	})
	if err != nil {
		return "", err
	}

	if s.redisClient != nil && reply != "" {
		_ = s.redisClient.Set(ctx, cacheKey, reply, 24*time.Hour).Err()
	}
	return reply, nil
}
