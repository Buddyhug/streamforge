package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// GenerateRequest represents a provider-agnostic LLM prompt request.
type GenerateRequest struct {
	SystemPrompt string
	UserPrompt   string
	JSONMode     bool
	UseWebSearch bool // Enables Google Search Grounding on Gemini
}

// Client is a pluggable LLM backend (Google Gemini, OpenAI-compatible, or local Ollama).
type Client interface {
	Generate(ctx context.Context, req GenerateRequest) (string, error)
	Name() string
}

// GeminiClient calls Google's Gemini REST API (generativelanguage.googleapis.com)
// with optional Google Search Grounding.
type GeminiClient struct {
	APIKey     string
	Model      string
	BaseURL    string
	HTTPClient *http.Client
}

func NewGeminiClient(apiKey, model, baseURL string) *GeminiClient {
	if strings.TrimSpace(model) == "" {
		model = "gemini-2.5-flash"
	}
	if strings.TrimSpace(baseURL) == "" {
		baseURL = "https://generativelanguage.googleapis.com"
	}
	return &GeminiClient{
		APIKey:     strings.TrimSpace(apiKey),
		Model:      strings.TrimSpace(model),
		BaseURL:    strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		HTTPClient: &http.Client{Timeout: 60 * time.Second},
	}
}

func (c *GeminiClient) Name() string { return "gemini:" + c.Model }

func (c *GeminiClient) Generate(ctx context.Context, req GenerateRequest) (string, error) {
	if c.APIKey == "" {
		return "", fmt.Errorf("Gemini API key is required (configure in AI EPG Settings or GEMINI_API_KEY in .env)")
	}

	payload := map[string]any{
		"contents": []map[string]any{
			{
				"role":  "user",
				"parts": []map[string]string{{"text": req.UserPrompt}},
			},
		},
	}
	if strings.TrimSpace(req.SystemPrompt) != "" {
		payload["systemInstruction"] = map[string]any{
			"parts": []map[string]string{{"text": req.SystemPrompt}},
		}
	}

	genCfg := map[string]any{
		"temperature": 0.1,
	}
	// Gemini disallows responseMimeType="application/json" when combined with google_search tool.
	if req.JSONMode && !req.UseWebSearch {
		genCfg["responseMimeType"] = "application/json"
	}
	payload["generationConfig"] = genCfg

	if req.UseWebSearch {
		payload["tools"] = []map[string]any{
			{"google_search": map[string]any{}},
		}
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	endpoint := fmt.Sprintf("%s/v1beta/models/%s:generateContent?key=%s",
		c.BaseURL,
		url.PathEscape(c.Model),
		url.QueryEscape(c.APIKey),
	)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTPClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("gemini request failed: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("gemini API returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", fmt.Errorf("decoding gemini response: %w", err)
	}
	if len(parsed.Candidates) == 0 || len(parsed.Candidates[0].Content.Parts) == 0 {
		return "", fmt.Errorf("gemini returned an empty response")
	}

	var sb strings.Builder
	for _, part := range parsed.Candidates[0].Content.Parts {
		sb.WriteString(part.Text)
	}
	return strings.TrimSpace(sb.String()), nil
}

// OpenAICompatClient calls any OpenAI-compatible Chat Completions API (OpenAI, OpenRouter, Groq, vLLM, or local Ollama).
type OpenAICompatClient struct {
	Provider   string // openai_compat | ollama
	APIKey     string
	Model      string
	BaseURL    string
	HTTPClient *http.Client
}

func NewOpenAICompatClient(provider, apiKey, model, baseURL string) *OpenAICompatClient {
	if strings.TrimSpace(baseURL) == "" {
		if provider == "ollama" {
			baseURL = "http://host.docker.internal:11434/v1"
		} else {
			baseURL = "https://api.openai.com/v1"
		}
	}
	if strings.TrimSpace(model) == "" {
		if provider == "ollama" {
			model = "llama3.2"
		} else {
			model = "gpt-4o-mini"
		}
	}
	return &OpenAICompatClient{
		Provider:   provider,
		APIKey:     strings.TrimSpace(apiKey),
		Model:      strings.TrimSpace(model),
		BaseURL:    strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		HTTPClient: &http.Client{Timeout: 90 * time.Second},
	}
}

func (c *OpenAICompatClient) Name() string { return c.Provider + ":" + c.Model }

func (c *OpenAICompatClient) Generate(ctx context.Context, req GenerateRequest) (string, error) {
	if c.Provider != "ollama" && c.APIKey == "" {
		return "", fmt.Errorf("API key is required for %s provider", c.Provider)
	}

	messages := make([]map[string]string, 0, 2)
	if strings.TrimSpace(req.SystemPrompt) != "" {
		messages = append(messages, map[string]string{"role": "system", "content": req.SystemPrompt})
	}
	messages = append(messages, map[string]string{"role": "user", "content": req.UserPrompt})

	payload := map[string]any{
		"model":       c.Model,
		"messages":    messages,
		"temperature": 0.1,
	}
	if req.JSONMode {
		payload["response_format"] = map[string]string{"type": "json_object"}
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	endpoint := c.BaseURL + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.APIKey)
	}

	resp, err := c.HTTPClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("%s request failed: %w", c.Provider, err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s API returned HTTP %d: %s", c.Provider, resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", fmt.Errorf("decoding %s response: %w", c.Provider, err)
	}
	if len(parsed.Choices) == 0 {
		return "", fmt.Errorf("%s returned no choices", c.Provider)
	}
	return strings.TrimSpace(parsed.Choices[0].Message.Content), nil
}

// ExtractJSON strips optional markdown code fences and extracts the outermost JSON object or array.
func ExtractJSON(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "```") {
		if nl := strings.IndexByte(s, '\n'); nl >= 0 {
			s = s[nl+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
		s = strings.TrimSpace(s)
	}
	startObj := strings.IndexByte(s, '{')
	endObj := strings.LastIndexByte(s, '}')
	if startObj >= 0 && endObj > startObj {
		return s[startObj : endObj+1]
	}
	return s
}
