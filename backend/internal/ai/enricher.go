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
)

// EnrichRequest configures an AI EPG description enrichment and/or translation run.
type EnrichRequest struct {
	DryRun                  bool   `json:"dry_run"`
	FillMissingDescriptions bool   `json:"fill_missing_descriptions"`
	TargetLanguage          string `json:"target_language"` // e.g. "", "English", "Spanish", "French"
	Limit                   int    `json:"limit"`
}

// EnrichSuggestion shows before/after metadata for one programme.
type EnrichSuggestion struct {
	ProgrammeID    int64  `json:"programme_id"`
	ChannelName    string `json:"channel_name"`
	OldTitle       string `json:"old_title"`
	NewTitle       string `json:"new_title"`
	OldSubTitle    string `json:"old_sub_title"`
	NewSubTitle    string `json:"new_sub_title"`
	OldDescription string `json:"old_description"`
	NewDescription string `json:"new_description"`
	OldCategory    string `json:"old_category"`
	NewCategory    string `json:"new_category"`
	Applied        bool   `json:"applied"`
}

// ApprovedEnrichment is submitted by the user to persist approved enrichments/translations.
type ApprovedEnrichment struct {
	ProgrammeID    int64  `json:"programme_id"`
	NewTitle       string `json:"new_title"`
	NewSubTitle    string `json:"new_sub_title"`
	NewDescription string `json:"new_description"`
	NewCategory    string `json:"new_category"`
}

// EnrichResult summarizes an AI guide enrichment/translation run.
type EnrichResult struct {
	DryRun      bool               `json:"dry_run"`
	Provider    string             `json:"provider"`
	Scanned     int                `json:"scanned"`
	Enriched    int                `json:"enriched"`
	Applied     int                `json:"applied"`
	Suggestions []EnrichSuggestion `json:"suggestions"`
	DurationMs  int64              `json:"duration_ms"`
}

// EnrichLayoutGuide generates missing TV guide descriptions/categories and/or translates
// foreign-language programme metadata for visible channels in a layout.
func (s *Service) EnrichLayoutGuide(ctx context.Context, layoutID uuid.UUID, req EnrichRequest) (*EnrichResult, error) {
	started := time.Now()
	targetLang := strings.TrimSpace(req.TargetLanguage)
	if !req.FillMissingDescriptions && targetLang == "" {
		return nil, fmt.Errorf("enable fill_missing_descriptions or specify a target_language")
	}
	if req.Limit <= 0 || req.Limit > 100 {
		req.Limit = 30
	}

	client, _, err := s.resolveClient(ctx)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	winStart := now.Add(-6 * time.Hour)
	winStop := now.Add(7 * 24 * time.Hour)

	// Fetch candidate programmes belonging to visible channels in the layout.
	// If only filling missing descriptions (no translation), filter directly in SQL for sparse rows.
	onlySparse := req.FillMissingDescriptions && targetLang == ""
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT ON (ep.id)
			ep.id, lc.custom_name, ep.title,
			COALESCE(ep.sub_title, ''), COALESCE(ep.description, ''), COALESCE(ep.category, '')
		FROM epg_programmes ep
		JOIN layout_channels lc ON lc.epg_channel_id = ep.epg_channel_id
		JOIN layout_groups lg ON lg.id = lc.layout_group_id
		WHERE lc.layout_id = $1
		  AND lc.is_hidden = FALSE
		  AND lg.is_hidden = FALSE
		  AND ep.stop_time >= $2
		  AND ep.start_time <= $3
		  AND (NOT $4 OR COALESCE(LENGTH(TRIM(ep.description)), 0) < 15 OR COALESCE(TRIM(ep.category), '') = '')
		ORDER BY ep.id, ep.start_time ASC
		LIMIT $5
	`, layoutID, winStart, winStop, onlySparse, req.Limit)
	if err != nil {
		return nil, fmt.Errorf("loading programmes for AI enrichment: %w", err)
	}

	type progRow struct {
		id          int64
		channelName string
		title       string
		subTitle    string
		description string
		category    string
	}
	progs := make([]progRow, 0)
	for rows.Next() {
		var r progRow
		if err := rows.Scan(&r.id, &r.channelName, &r.title, &r.subTitle, &r.description, &r.category); err != nil {
			rows.Close()
			return nil, err
		}
		progs = append(progs, r)
	}
	rows.Close()

	res := &EnrichResult{
		DryRun:      req.DryRun,
		Provider:    client.Name(),
		Scanned:     len(progs),
		Suggestions: []EnrichSuggestion{},
	}
	if len(progs) == 0 {
		res.DurationMs = time.Since(started).Milliseconds()
		return res, nil
	}

	type promptProg struct {
		ProgrammeID int64  `json:"programme_id"`
		ChannelName string `json:"channel_name"`
		Title       string `json:"title"`
		SubTitle    string `json:"sub_title,omitempty"`
		Description string `json:"description,omitempty"`
		Category    string `json:"category,omitempty"`
	}

	progByID := make(map[int64]progRow, len(progs))
	promptItems := make([]promptProg, 0, len(progs))
	for _, p := range progs {
		progByID[p.id] = p
		promptItems = append(promptItems, promptProg{
			ProgrammeID: p.id,
			ChannelName: p.channelName,
			Title:       p.title,
			SubTitle:    p.subTitle,
			Description: p.description,
			Category:    p.category,
		})
	}

	const chunkSize = 15
	for i := 0; i < len(promptItems); i += chunkSize {
		end := i + chunkSize
		if end > len(promptItems) {
			end = len(promptItems)
		}
		chunk := promptItems[i:end]
		chunkJSON, _ := json.Marshal(chunk)

		reply, err := s.callCachedEnrichLLM(ctx, client, req.FillMissingDescriptions, targetLang, chunkJSON)
		if err != nil {
			return nil, err
		}

		var llmOut struct {
			Programmes []struct {
				ProgrammeID int64  `json:"programme_id"`
				Title       string `json:"title"`
				SubTitle    string `json:"sub_title"`
				Description string `json:"description"`
				Category    string `json:"category"`
			} `json:"programmes"`
		}
		if err := json.Unmarshal([]byte(ExtractJSON(reply)), &llmOut); err != nil {
			return nil, fmt.Errorf("parsing AI enrichment JSON: %w", err)
		}

		for _, item := range llmOut.Programmes {
			orig, ok := progByID[item.ProgrammeID]
			if !ok {
				continue
			}
			newTitle := strings.TrimSpace(item.Title)
			if newTitle == "" {
				newTitle = orig.title
			}
			newSub := strings.TrimSpace(item.SubTitle)
			if newSub == "" {
				newSub = orig.subTitle
			}
			newDesc := strings.TrimSpace(item.Description)
			if newDesc == "" {
				newDesc = orig.description
			}
			newCat := strings.TrimSpace(item.Category)
			if newCat == "" {
				newCat = orig.category
			}

			if newTitle == orig.title && newSub == orig.subTitle && newDesc == orig.description && newCat == orig.category {
				continue
			}

			res.Suggestions = append(res.Suggestions, EnrichSuggestion{
				ProgrammeID:    orig.id,
				ChannelName:    orig.channelName,
				OldTitle:       orig.title,
				NewTitle:       newTitle,
				OldSubTitle:    orig.subTitle,
				NewSubTitle:    newSub,
				OldDescription: orig.description,
				NewDescription: newDesc,
				OldCategory:    orig.category,
				NewCategory:    newCat,
			})
		}
	}

	res.Enriched = len(res.Suggestions)

	if !req.DryRun && len(res.Suggestions) > 0 {
		approved := make([]ApprovedEnrichment, 0, len(res.Suggestions))
		for _, sug := range res.Suggestions {
			approved = append(approved, ApprovedEnrichment{
				ProgrammeID:    sug.ProgrammeID,
				NewTitle:       sug.NewTitle,
				NewSubTitle:    sug.NewSubTitle,
				NewDescription: sug.NewDescription,
				NewCategory:    sug.NewCategory,
			})
		}
		applied, err := s.ApplyEnrichments(ctx, approved)
		if err != nil {
			return nil, err
		}
		res.Applied = applied
		for i := range res.Suggestions {
			res.Suggestions[i].Applied = true
		}
	}

	res.DurationMs = time.Since(started).Milliseconds()
	return res, nil
}

// ApplyEnrichments updates epg_programmes cleanly inside a transaction.
func (s *Service) ApplyEnrichments(ctx context.Context, updates []ApprovedEnrichment) (int, error) {
	if len(updates) == 0 {
		return 0, nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	applied := 0
	for _, u := range updates {
		var subPtr, descPtr, catPtr *string
		if s := strings.TrimSpace(u.NewSubTitle); s != "" {
			subPtr = &s
		}
		if s := strings.TrimSpace(u.NewDescription); s != "" {
			descPtr = &s
		}
		if s := strings.TrimSpace(u.NewCategory); s != "" {
			catPtr = &s
		}
		tag, err := tx.Exec(ctx, `
			UPDATE epg_programmes
			SET
				title       = COALESCE(NULLIF($2, ''), title),
				sub_title   = COALESCE($3, sub_title),
				description = COALESCE($4, description),
				category    = COALESCE($5, category)
			WHERE id = $1
		`, u.ProgrammeID, strings.TrimSpace(u.NewTitle), subPtr, descPtr, catPtr)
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

func (s *Service) callCachedEnrichLLM(
	ctx context.Context,
	client Client,
	fillMissing bool,
	targetLang string,
	chunkJSON []byte,
) (string, error) {
	keyRaw := fmt.Sprintf("%s|%v|%s|", client.Name(), fillMissing, strings.ToLower(targetLang))
	sum := sha256.Sum256(append([]byte(keyRaw), chunkJSON...))
	cacheKey := "ai:epgenrich:" + hex.EncodeToString(sum[:16])

	if s.redisClient != nil {
		if cached, err := s.redisClient.Get(ctx, cacheKey).Result(); err == nil && cached != "" {
			return cached, nil
		}
	}

	var tasks []string
	if fillMissing {
		tasks = append(tasks, "For any programme with an empty or very short description (<15 chars), write a concise, informative 1-2 sentence TV guide description and assign a standard TV genre category (e.g., Sports, News, Movie, Drama, Comedy, Documentary, Kids).")
	}
	if targetLang != "" {
		tasks = append(tasks, fmt.Sprintf("Translate title, sub_title, description, and category naturally into %s (keep proper nouns and sports team/network names recognizable).", targetLang))
	}

	systemPrompt := fmt.Sprintf(`You are an expert television EPG guide editor and translator.
Tasks:
- %s

Return ONLY strict JSON matching this schema:
{
  "programmes": [
    {
      "programme_id": 123,
      "title": "...",
      "sub_title": "...",
      "description": "...",
      "category": "..."
    }
  ]
}`, strings.Join(tasks, "\n- "))

	reply, err := client.Generate(ctx, GenerateRequest{
		SystemPrompt: systemPrompt,
		UserPrompt:   "Process these EPG programmes:\n" + string(chunkJSON),
		JSONMode:     true,
	})
	if err != nil {
		return "", err
	}

	if s.redisClient != nil && reply != "" {
		_ = s.redisClient.Set(ctx, cacheKey, reply, 7*24*time.Hour).Err()
	}
	return reply, nil
}
