package subtitles

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/streamforge/backend/internal/crypto"
)

// TextTranslator abstracts AI batch text translation (implemented by *ai.Service).
type TextTranslator interface {
	TranslateTexts(ctx context.Context, lines []string, targetLanguage string) ([]string, error)
}

// MediaIDResolver resolves IMDb/TMDB IDs from a movie/show title (implemented by *metadata.Service).
type MediaIDResolver interface {
	ResolveIDs(ctx context.Context, rawTitle string, year int, isSeries bool) (imdbID string, tmdbID int)
}

// SettingsDTO is the public subtitle provider configuration (API key redacted).
type SettingsDTO struct {
	Provider         string    `json:"provider"` // opensubtitles | subdl
	HasAPIKey        bool      `json:"has_api_key"`
	DefaultLanguages []string  `json:"default_languages"`
	AutoInjectHLS    bool      `json:"auto_inject_hls"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// UpdateSettingsInput updates subtitle provider settings.
type UpdateSettingsInput struct {
	Provider         string   `json:"provider"`
	APIKey           *string  `json:"api_key"` // nil = keep existing; "" = clear
	DefaultLanguages []string `json:"default_languages"`
	AutoInjectHLS    bool     `json:"auto_inject_hls"`
}

// SubtitleDTO represents a cached/attached subtitle track stored by StreamForge.
type SubtitleDTO struct {
	ID              uuid.UUID  `json:"id"`
	SourceID        *uuid.UUID `json:"source_id,omitempty"`
	MediaType       string     `json:"media_type"`
	ExternalMediaID string     `json:"external_media_id"`
	MediaTitle      string     `json:"media_title"`
	SeasonNum       *int       `json:"season_num,omitempty"`
	EpisodeNum      *int       `json:"episode_num,omitempty"`
	Language        string     `json:"language"`
	LanguageName    string     `json:"language_name"`
	Provider        string     `json:"provider"`
	CueCount        int        `json:"cue_count"`
	VTTURL          string     `json:"vtt_url"`
	SRTURL          string     `json:"srt_url"`
	HLSURL          string     `json:"hls_url"`
	CreatedAt       time.Time  `json:"created_at"`
}

// ExternalSearchHit represents one downloadable subtitle candidate from OpenSubtitles or SubDL.
type ExternalSearchHit struct {
	Provider        string  `json:"provider"`
	FileID          string  `json:"file_id"`
	DownloadURL     string  `json:"download_url,omitempty"`
	ReleaseName     string  `json:"release_name"`
	Language        string  `json:"language"`
	LanguageName    string  `json:"language_name"`
	DownloadCount   int     `json:"download_count"`
	Rating          float64 `json:"rating"`
	HearingImpaired bool    `json:"hearing_impaired"`
	FPS             float64 `json:"fps,omitempty"`
}

// SearchRequest specifies parameters for searching external subtitle databases.
type SearchRequest struct {
	Query     string   `json:"query"`
	Year      int      `json:"year"`
	Season    int      `json:"season"`
	Episode   int      `json:"episode"`
	IMDbID    string   `json:"imdb_id,omitempty"`
	TMDBID    int      `json:"tmdb_id,omitempty"`
	Languages []string `json:"languages"`
}

// AttachExternalRequest downloads an external search hit and attaches it to a VOD movie/episode.
type AttachExternalRequest struct {
	SourceID        *uuid.UUID `json:"source_id"`
	MediaType       string     `json:"media_type"` // movie | episode | live
	ExternalMediaID string     `json:"external_media_id"`
	MediaTitle      string     `json:"media_title"`
	SeasonNum       *int       `json:"season_num"`
	EpisodeNum      *int       `json:"episode_num"`
	Language        string     `json:"language"`
	LanguageName    string     `json:"language_name"`
	Provider        string     `json:"provider"` // opensubtitles | subdl
	FileID          string     `json:"file_id"`
	DownloadURL     string     `json:"download_url"`
}

// Service manages subtitle search, downloading, SRT/VTT conversion, HLS playlist generation, and AI translation.
type Service struct {
	pool                 *pgxpool.Pool
	cipher               *crypto.Cipher
	subtitlesDir         string
	translator           TextTranslator
	idResolver           MediaIDResolver
	httpClient           *http.Client
	allowPrivateTestURLs bool
	openSubtitlesBaseURL string
	subdlBaseURL         string
}

// SetMediaIDResolver attaches the optional IMDb/TMDB metadata resolver for exact subtitle ID matching.
func (s *Service) SetMediaIDResolver(r MediaIDResolver) {
	s.idResolver = r
}

// NewService constructs a Subtitle Service.
func NewService(pool *pgxpool.Pool, cipher *crypto.Cipher, exportsDir string, translator TextTranslator) *Service {
	subDir := filepath.Join(exportsDir, "subtitles")
	_ = os.MkdirAll(subDir, 0o755)
	return &Service{
		pool:                 pool,
		cipher:               cipher,
		subtitlesDir:         subDir,
		translator:           translator,
		httpClient:           newSubtitleHTTPClient(),
		openSubtitlesBaseURL: "https://api.opensubtitles.com/api/v1",
		subdlBaseURL:         "https://api.subdl.com/api/v1",
	}
}

// SetHTTPClientForTests overrides the guarded outbound client for deterministic
// integration tests. Production code should always use NewService's client.
func (s *Service) SetHTTPClientForTests(client *http.Client) {
	if client != nil {
		s.httpClient = client
		s.allowPrivateTestURLs = true
	}
}

// SetProviderBaseURLs overrides external provider endpoints (used in automated tests).
func (s *Service) SetProviderBaseURLs(openSubURL, subdlURL string) {
	if openSubURL != "" {
		s.openSubtitlesBaseURL = strings.TrimRight(openSubURL, "/")
	}
	if subdlURL != "" {
		s.subdlBaseURL = strings.TrimRight(subdlURL, "/")
	}
}

func (s *Service) GetSettings(ctx context.Context) (SettingsDTO, error) {
	var dto SettingsDTO
	var keyEnc []byte
	err := s.pool.QueryRow(ctx, `
		SELECT provider, api_key_enc, default_languages, auto_inject_hls, updated_at
		FROM subtitle_settings WHERE id = 1
	`).Scan(&dto.Provider, &keyEnc, &dto.DefaultLanguages, &dto.AutoInjectHLS, &dto.UpdatedAt)
	if err != nil {
		return SettingsDTO{
			Provider:         "opensubtitles",
			DefaultLanguages: []string{"en"},
			AutoInjectHLS:    true,
		}, nil
	}
	dto.HasAPIKey = len(keyEnc) > 0
	if len(dto.DefaultLanguages) == 0 {
		dto.DefaultLanguages = []string{"en"}
	}
	return dto, nil
}

func (s *Service) UpdateSettings(ctx context.Context, in UpdateSettingsInput) (SettingsDTO, error) {
	prov := strings.ToLower(strings.TrimSpace(in.Provider))
	if prov == "" {
		prov = "opensubtitles"
	}
	if prov != "opensubtitles" && prov != "subdl" {
		return SettingsDTO{}, errors.New("provider must be opensubtitles or subdl")
	}
	langs := in.DefaultLanguages
	if len(langs) == 0 {
		langs = []string{"en"}
	}

	var keyEnc []byte
	updateKey := false
	if in.APIKey != nil {
		updateKey = true
		if trimmed := strings.TrimSpace(*in.APIKey); trimmed != "" {
			var err error
			keyEnc, err = s.cipher.EncryptString(trimmed)
			if err != nil {
				return SettingsDTO{}, err
			}
		}
	}

	_, err := s.pool.Exec(ctx, `
		INSERT INTO subtitle_settings (id, provider, api_key_enc, default_languages, auto_inject_hls, updated_at)
		VALUES (1, $1, $2, $3, $4, NOW())
		ON CONFLICT (id) DO UPDATE SET
			provider          = EXCLUDED.provider,
			api_key_enc       = CASE WHEN $5 THEN EXCLUDED.api_key_enc ELSE subtitle_settings.api_key_enc END,
			default_languages = EXCLUDED.default_languages,
			auto_inject_hls   = EXCLUDED.auto_inject_hls,
			updated_at        = NOW()
	`, prov, keyEnc, langs, in.AutoInjectHLS, updateKey)
	if err != nil {
		return SettingsDTO{}, err
	}
	return s.GetSettings(ctx)
}

func (s *Service) loadProviderCreds(ctx context.Context) (provider, apiKey string, defaultLangs []string, autoInject bool, err error) {
	var keyEnc []byte
	err = s.pool.QueryRow(ctx, `
		SELECT provider, api_key_enc, default_languages, auto_inject_hls
		FROM subtitle_settings WHERE id = 1
	`).Scan(&provider, &keyEnc, &defaultLangs, &autoInject)
	if err != nil {
		return "opensubtitles", "", []string{"en"}, true, nil
	}
	if len(keyEnc) > 0 {
		apiKey, _ = s.cipher.DecryptString(keyEnc)
	}
	if len(defaultLangs) == 0 {
		defaultLangs = []string{"en"}
	}
	return provider, apiKey, defaultLangs, autoInject, nil
}

// AutoInjectEnabled reports whether HLS subtitle injection is enabled in settings.
func (s *Service) AutoInjectEnabled(ctx context.Context) bool {
	_, _, _, autoInject, _ := s.loadProviderCreds(ctx)
	return autoInject
}

// SearchExternal searches the configured subtitle provider (OpenSubtitles.com or SubDL) for matching subtitles.
func (s *Service) SearchExternal(ctx context.Context, req SearchRequest) (string, ParsedMedia, []ExternalSearchHit, error) {
	parsed := ParseMediaTitle(req.Query)
	if req.Year > 0 {
		parsed.Year = req.Year
	}
	if req.Season > 0 {
		parsed.Season = req.Season
	}
	if req.Episode > 0 {
		parsed.Episode = req.Episode
	}
	if strings.TrimSpace(req.IMDbID) != "" {
		parsed.IMDbID = strings.TrimSpace(req.IMDbID)
	}
	if req.TMDBID > 0 {
		parsed.TMDBID = req.TMDBID
	}
	if strings.TrimSpace(parsed.Title) == "" {
		return "", parsed, nil, errors.New("movie or show title is required")
	}

	// Auto-resolve exact IMDb / TMDB IDs from Content Metadata Hub when not explicitly supplied.
	if parsed.IMDbID == "" && parsed.TMDBID == 0 && s.idResolver != nil {
		imdbID, tmdbID := s.idResolver.ResolveIDs(ctx, parsed.Title, parsed.Year, parsed.Season > 0 || parsed.Episode > 0)
		parsed.IMDbID = imdbID
		parsed.TMDBID = tmdbID
	}

	provider, apiKey, defaultLangs, _, _ := s.loadProviderCreds(ctx)
	langs := req.Languages
	if len(langs) == 0 {
		langs = defaultLangs
	}

	if apiKey == "" {
		return provider, parsed, []ExternalSearchHit{}, fmt.Errorf("configure your free %s API key in Subtitle Settings above (or upload any .srt/.vtt file directly)", provider)
	}

	switch provider {
	case "subdl":
		hits, err := s.searchSubDL(ctx, apiKey, parsed, langs)
		return provider, parsed, hits, err
	default:
		hits, err := s.searchOpenSubtitles(ctx, apiKey, parsed, langs)
		return provider, parsed, hits, err
	}
}

func (s *Service) searchOpenSubtitles(ctx context.Context, apiKey string, media ParsedMedia, langs []string) ([]ExternalSearchHit, error) {
	q := url.Values{}
	if media.IMDbID != "" {
		q.Set("imdb_id", strings.TrimPrefix(strings.ToLower(media.IMDbID), "tt"))
	} else if media.TMDBID > 0 {
		q.Set("tmdb_id", strconv.Itoa(media.TMDBID))
	}
	q.Set("query", media.Title)
	if media.Year > 0 {
		q.Set("year", strconv.Itoa(media.Year))
	}
	if media.Season > 0 {
		q.Set("season_number", strconv.Itoa(media.Season))
	}
	if media.Episode > 0 {
		q.Set("episode_number", strconv.Itoa(media.Episode))
	}
	if len(langs) > 0 {
		q.Set("languages", strings.Join(langs, ","))
	}

	reqURL := s.openSubtitlesBaseURL + "/subtitles?" + q.Encode()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Api-Key", apiKey)
	httpReq.Header.Set("User-Agent", "StreamForge v1.0")
	httpReq.Header.Set("Accept", "application/json")

	resp, err := s.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("opensubtitles request failed: %w", err)
	}
	defer resp.Body.Close()

	body, readErr := readSubtitleAtMost(resp.Body, 4<<20)
	if readErr != nil {
		return nil, fmt.Errorf("opensubtitles response too large or unreadable: %w", readErr)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("opensubtitles returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var parsed struct {
		Data []struct {
			Attributes struct {
				Language        string  `json:"language"`
				DownloadCount   int     `json:"download_count"`
				Ratings         float64 `json:"ratings"`
				HearingImpaired bool    `json:"hearing_impaired"`
				FPS             float64 `json:"fps"`
				Release         string  `json:"release"`
				Files           []struct {
					FileID   int    `json:"file_id"`
					FileName string `json:"file_name"`
				} `json:"files"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decoding opensubtitles response: %w", err)
	}

	hits := make([]ExternalSearchHit, 0, len(parsed.Data))
	for _, d := range parsed.Data {
		if len(d.Attributes.Files) == 0 {
			continue
		}
		f := d.Attributes.Files[0]
		rel := strings.TrimSpace(d.Attributes.Release)
		if rel == "" {
			rel = f.FileName
		}
		lang := strings.ToLower(strings.TrimSpace(d.Attributes.Language))
		hits = append(hits, ExternalSearchHit{
			Provider:        "opensubtitles",
			FileID:          strconv.Itoa(f.FileID),
			ReleaseName:     rel,
			Language:        lang,
			LanguageName:    languageDisplayName(lang),
			DownloadCount:   d.Attributes.DownloadCount,
			Rating:          d.Attributes.Ratings,
			HearingImpaired: d.Attributes.HearingImpaired,
			FPS:             d.Attributes.FPS,
		})
	}
	return hits, nil
}

func (s *Service) searchSubDL(ctx context.Context, apiKey string, media ParsedMedia, langs []string) ([]ExternalSearchHit, error) {
	q := url.Values{}
	q.Set("api_key", apiKey)
	if media.IMDbID != "" {
		q.Set("imdb_id", media.IMDbID)
	} else if media.TMDBID > 0 {
		q.Set("tmdb_id", strconv.Itoa(media.TMDBID))
	}
	q.Set("film_name", media.Title)
	if media.Year > 0 {
		q.Set("year", strconv.Itoa(media.Year))
	}
	if media.Season > 0 {
		q.Set("season_number", strconv.Itoa(media.Season))
	}
	if media.Episode > 0 {
		q.Set("episode_number", strconv.Itoa(media.Episode))
	}
	if len(langs) > 0 {
		upper := make([]string, len(langs))
		for i, l := range langs {
			upper[i] = strings.ToUpper(l)
		}
		q.Set("languages", strings.Join(upper, ","))
	}

	reqURL := s.subdlBaseURL + "/subtitles?" + q.Encode()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("User-Agent", "StreamForge v1.0")
	resp, err := s.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("subdl request failed: %w", err)
	}
	defer resp.Body.Close()

	body, readErr := readSubtitleAtMost(resp.Body, 4<<20)
	if readErr != nil {
		return nil, fmt.Errorf("subdl response too large or unreadable: %w", readErr)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("subdl returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var parsed struct {
		Subtitles []struct {
			ReleaseName string `json:"release_name"`
			Name        string `json:"name"`
			Lang        string `json:"lang"`
			URL         string `json:"url"`
			HI          bool   `json:"hi"`
		} `json:"subtitles"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decoding subdl response: %w", err)
	}

	hits := make([]ExternalSearchHit, 0, len(parsed.Subtitles))
	for i, item := range parsed.Subtitles {
		rel := strings.TrimSpace(item.ReleaseName)
		if rel == "" {
			rel = item.Name
		}
		dlURL := item.URL
		if strings.HasPrefix(dlURL, "/") {
			dlURL = "https://dl.subdl.com" + dlURL
		}
		lang := strings.ToLower(strings.TrimSpace(item.Lang))
		hits = append(hits, ExternalSearchHit{
			Provider:        "subdl",
			FileID:          fmt.Sprintf("subdl-%d", i),
			DownloadURL:     dlURL,
			ReleaseName:     rel,
			Language:        lang,
			LanguageName:    languageDisplayName(lang),
			HearingImpaired: item.HI,
		})
	}
	return hits, nil
}

// DownloadAndAttach downloads a subtitle from OpenSubtitles or SubDL, converts to VTT + SRT, and attaches it.
func (s *Service) DownloadAndAttach(ctx context.Context, req AttachExternalRequest) (SubtitleDTO, error) {
	_, apiKey, _, _, _ := s.loadProviderCreds(ctx)

	var downloadLink string
	if req.Provider == "opensubtitles" {
		if apiKey == "" {
			return SubtitleDTO{}, errors.New("OpenSubtitles API key is required")
		}
		fid, err := strconv.Atoi(strings.TrimSpace(req.FileID))
		if err != nil {
			return SubtitleDTO{}, errors.New("invalid OpenSubtitles file_id")
		}
		payload, _ := json.Marshal(map[string]any{"file_id": fid})
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, s.openSubtitlesBaseURL+"/download", bytes.NewReader(payload))
		if err != nil {
			return SubtitleDTO{}, err
		}
		httpReq.Header.Set("Api-Key", apiKey)
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("User-Agent", "StreamForge v1.0")
		resp, err := s.httpClient.Do(httpReq)
		if err != nil {
			return SubtitleDTO{}, fmt.Errorf("opensubtitles download link failed: %w", err)
		}
		body, readErr := readSubtitleAtMost(resp.Body, 1<<20)
		_ = resp.Body.Close()
		if readErr != nil {
			return SubtitleDTO{}, fmt.Errorf("opensubtitles download response too large or unreadable: %w", readErr)
		}
		if resp.StatusCode != http.StatusOK {
			return SubtitleDTO{}, fmt.Errorf("opensubtitles download returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		}
		var dl struct {
			Link string `json:"link"`
		}
		if err := json.Unmarshal(body, &dl); err != nil || dl.Link == "" {
			return SubtitleDTO{}, errors.New("opensubtitles did not return a download link")
		}
		downloadLink = dl.Link
	} else {
		downloadLink = strings.TrimSpace(req.DownloadURL)
	}

	if downloadLink == "" {
		return SubtitleDTO{}, errors.New("missing subtitle download URL")
	}
	if err := validateSubtitleURL(downloadLink, s.allowPrivateTestURLs); err != nil {
		return SubtitleDTO{}, errors.New("subtitle download URL is not allowed")
	}

	fileReq, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadLink, nil)
	if err != nil {
		return SubtitleDTO{}, err
	}
	fileReq.Header.Set("User-Agent", "StreamForge v1.0")
	fileResp, err := s.httpClient.Do(fileReq)
	if err != nil {
		return SubtitleDTO{}, fmt.Errorf("downloading subtitle file: %w", err)
	}
	rawBytes, err := readSubtitleAtMost(fileResp.Body, 5<<20)
	_ = fileResp.Body.Close()
	if err != nil {
		if errors.Is(err, errSubtitlePayloadTooLarge) {
			return SubtitleDTO{}, errors.New("subtitle file exceeds the 5 MB limit")
		}
		return SubtitleDTO{}, errors.New("subtitle file could not be read")
	}
	if fileResp.StatusCode != http.StatusOK {
		return SubtitleDTO{}, fmt.Errorf("subtitle file fetch failed (HTTP %d)", fileResp.StatusCode)
	}

	return s.SaveSubtitleText(ctx, SaveSubtitleInput{
		SourceID:        req.SourceID,
		MediaType:       req.MediaType,
		ExternalMediaID: req.ExternalMediaID,
		MediaTitle:      req.MediaTitle,
		SeasonNum:       req.SeasonNum,
		EpisodeNum:      req.EpisodeNum,
		Language:        req.Language,
		LanguageName:    req.LanguageName,
		Provider:        req.Provider,
		ProviderFileID:  req.FileID,
		RawText:         string(rawBytes),
	})
}

// SaveSubtitleInput holds raw SRT or VTT text to convert and attach.
type SaveSubtitleInput struct {
	SourceID        *uuid.UUID
	MediaType       string
	ExternalMediaID string
	MediaTitle      string
	SeasonNum       *int
	EpisodeNum      *int
	Language        string
	LanguageName    string
	Provider        string
	ProviderFileID  string
	RawText         string
}

// SaveSubtitleText parses SRT/VTT text, writes both .vtt and .srt files to disk, and upserts the DB row.
func (s *Service) SaveSubtitleText(ctx context.Context, in SaveSubtitleInput) (SubtitleDTO, error) {
	if in.MediaType == "" {
		in.MediaType = "movie"
	}
	in.ExternalMediaID = strings.TrimSpace(in.ExternalMediaID)
	in.MediaTitle = strings.TrimSpace(in.MediaTitle)
	in.Language = strings.ToLower(strings.TrimSpace(in.Language))
	if in.ExternalMediaID == "" || in.MediaTitle == "" || in.Language == "" {
		return SubtitleDTO{}, errors.New("external_media_id, media_title, and language are required")
	}
	if in.LanguageName == "" {
		in.LanguageName = languageDisplayName(in.Language)
	}
	if in.Provider == "" {
		in.Provider = "upload"
	}

	cues := ParseCues(in.RawText)
	if len(cues) == 0 {
		return SubtitleDTO{}, errors.New("no valid SRT or WebVTT subtitle cues found in file")
	}

	_ = os.MkdirAll(s.subtitlesDir, 0o755)
	fileStem := fmt.Sprintf("%s_%s_%s", in.MediaType, sanitizePathToken(in.ExternalMediaID), sanitizePathToken(in.Language))
	vttPath := filepath.Join(s.subtitlesDir, fileStem+".vtt")
	srtPath := filepath.Join(s.subtitlesDir, fileStem+".srt")

	if err := os.WriteFile(vttPath, []byte(RenderVTT(cues)), 0o644); err != nil {
		return SubtitleDTO{}, fmt.Errorf("writing vtt file: %w", err)
	}
	if err := os.WriteFile(srtPath, []byte(RenderSRT(cues)), 0o644); err != nil {
		return SubtitleDTO{}, fmt.Errorf("writing srt file: %w", err)
	}

	var dto SubtitleDTO
	err := s.pool.QueryRow(ctx, `
		INSERT INTO subtitles (
			source_id, media_type, external_media_id, media_title,
			season_num, episode_num, language, language_name,
			provider, provider_file_id, file_path, srt_path, cue_count
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NULLIF($10, ''), $11, $12, $13)
		ON CONFLICT (media_type, external_media_id, language) DO UPDATE SET
			media_title      = EXCLUDED.media_title,
			language_name    = EXCLUDED.language_name,
			provider         = EXCLUDED.provider,
			provider_file_id = EXCLUDED.provider_file_id,
			file_path        = EXCLUDED.file_path,
			srt_path         = EXCLUDED.srt_path,
			cue_count        = EXCLUDED.cue_count,
			created_at       = NOW()
		RETURNING id, source_id, media_type, external_media_id, media_title,
		          season_num, episode_num, language, language_name, provider, cue_count, created_at
	`, in.SourceID, in.MediaType, in.ExternalMediaID, in.MediaTitle,
		in.SeasonNum, in.EpisodeNum, in.Language, in.LanguageName,
		in.Provider, in.ProviderFileID, vttPath, srtPath, len(cues)).Scan(
		&dto.ID, &dto.SourceID, &dto.MediaType, &dto.ExternalMediaID, &dto.MediaTitle,
		&dto.SeasonNum, &dto.EpisodeNum, &dto.Language, &dto.LanguageName, &dto.Provider, &dto.CueCount, &dto.CreatedAt,
	)
	if err != nil {
		return SubtitleDTO{}, err
	}
	populateSubtitleURLs(&dto)
	return dto, nil
}

// TranslateSubtitle translates an attached subtitle track into targetLang using the configured AI provider.
func (s *Service) TranslateSubtitle(ctx context.Context, subtitleID uuid.UUID, targetLang, targetLangName string) (SubtitleDTO, error) {
	if s.translator == nil {
		return SubtitleDTO{}, errors.New("AI translator service is not configured")
	}
	targetLang = strings.ToLower(strings.TrimSpace(targetLang))
	if targetLang == "" {
		return SubtitleDTO{}, errors.New("target_language is required")
	}
	if targetLangName == "" {
		targetLangName = languageDisplayName(targetLang)
	}

	var (
		sourceID        *uuid.UUID
		mediaType       string
		externalMediaID string
		mediaTitle      string
		seasonNum       *int
		episodeNum      *int
		vttPath         string
	)
	err := s.pool.QueryRow(ctx, `
		SELECT source_id, media_type, external_media_id, media_title, season_num, episode_num, file_path
		FROM subtitles WHERE id = $1
	`, subtitleID).Scan(&sourceID, &mediaType, &externalMediaID, &mediaTitle, &seasonNum, &episodeNum, &vttPath)
	if err != nil {
		return SubtitleDTO{}, errors.New("source subtitle not found")
	}

	rawBytes, err := os.ReadFile(vttPath)
	if err != nil {
		return SubtitleDTO{}, fmt.Errorf("reading source subtitle file: %w", err)
	}
	cues := ParseCues(string(rawBytes))
	if len(cues) == 0 {
		return SubtitleDTO{}, errors.New("source subtitle contains no cues")
	}

	// Translate in chunks of 30 cues so long movies stay within LLM context limits
	const batchSize = 30
	translatedCues := make([]Cue, len(cues))
	for start := 0; start < len(cues); start += batchSize {
		end := start + batchSize
		if end > len(cues) {
			end = len(cues)
		}
		texts := make([]string, end-start)
		for i := start; i < end; i++ {
			texts[i-start] = cues[i].Text
		}
		translated, err := s.translator.TranslateTexts(ctx, texts, targetLangName)
		if err != nil {
			return SubtitleDTO{}, fmt.Errorf("AI translation failed at cue %d: %w", start+1, err)
		}
		for i := start; i < end; i++ {
			translatedCues[i] = Cue{
				Start: cues[i].Start,
				End:   cues[i].End,
				Text:  translated[i-start],
			}
		}
	}

	return s.SaveSubtitleText(ctx, SaveSubtitleInput{
		SourceID:        sourceID,
		MediaType:       mediaType,
		ExternalMediaID: externalMediaID,
		MediaTitle:      mediaTitle,
		SeasonNum:       seasonNum,
		EpisodeNum:      episodeNum,
		Language:        targetLang,
		LanguageName:    targetLangName,
		Provider:        "ai_translated",
		RawText:         RenderVTT(translatedCues),
	})
}

// ListSubtitles returns attached subtitles filtered optionally by media_type, external_media_id, query, or language.
func (s *Service) ListSubtitles(ctx context.Context, mediaType, externalMediaID, q, lang string) ([]SubtitleDTO, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, source_id, media_type, external_media_id, media_title,
		       season_num, episode_num, language, language_name, provider, cue_count, created_at
		FROM subtitles
		WHERE ($1 = '' OR media_type = $1)
		  AND ($2 = '' OR external_media_id = $2)
		  AND ($3 = '' OR media_title ILIKE '%' || $3 || '%' OR external_media_id ILIKE '%' || $3 || '%')
		  AND ($4 = '' OR LOWER(language) = LOWER($4))
		ORDER BY created_at DESC
		LIMIT 200
	`, strings.TrimSpace(mediaType), strings.TrimSpace(externalMediaID), strings.TrimSpace(q), strings.TrimSpace(lang))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]SubtitleDTO, 0)
	for rows.Next() {
		var dto SubtitleDTO
		if rows.Scan(
			&dto.ID, &dto.SourceID, &dto.MediaType, &dto.ExternalMediaID, &dto.MediaTitle,
			&dto.SeasonNum, &dto.EpisodeNum, &dto.Language, &dto.LanguageName, &dto.Provider, &dto.CueCount, &dto.CreatedAt,
		) == nil {
			populateSubtitleURLs(&dto)
			out = append(out, dto)
		}
	}
	return out, nil
}

// GetFilePaths resolves the on-disk .vtt and .srt paths for a subtitle ID.
func (s *Service) GetFilePaths(ctx context.Context, id uuid.UUID) (vttPath, srtPath, mediaTitle, lang string, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT file_path, srt_path, media_title, language FROM subtitles WHERE id = $1
	`, id).Scan(&vttPath, &srtPath, &mediaTitle, &lang)
	return
}

// DeleteSubtitle removes both DB record and cached files from disk.
func (s *Service) DeleteSubtitle(ctx context.Context, id uuid.UUID) error {
	var vttPath, srtPath string
	_ = s.pool.QueryRow(ctx, `SELECT file_path, srt_path FROM subtitles WHERE id = $1`, id).Scan(&vttPath, &srtPath)
	if _, err := s.pool.Exec(ctx, `DELETE FROM subtitles WHERE id = $1`, id); err != nil {
		return err
	}
	if vttPath != "" {
		_ = os.Remove(vttPath)
	}
	if srtPath != "" {
		_ = os.Remove(srtPath)
	}
	return nil
}

func populateSubtitleURLs(dto *SubtitleDTO) {
	dto.VTTURL = fmt.Sprintf("/api/v1/subtitles/%s/file.vtt", dto.ID.String())
	dto.SRTURL = fmt.Sprintf("/api/v1/subtitles/%s/file.srt", dto.ID.String())
	dto.HLSURL = fmt.Sprintf("/api/v1/subtitles/%s/hls.m3u8", dto.ID.String())
}

func sanitizePathToken(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := b.String()
	if len(out) > 48 {
		return out[:48]
	}
	return out
}

func languageDisplayName(code string) string {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "en", "eng":
		return "English"
	case "es", "spa":
		return "Spanish"
	case "fr", "fre", "fra":
		return "French"
	case "de", "ger", "deu":
		return "German"
	case "it", "ita":
		return "Italian"
	case "pt", "por", "pb":
		return "Portuguese"
	case "ar", "ara":
		return "Arabic"
	case "tr", "tur":
		return "Turkish"
	case "hi", "hin":
		return "Hindi"
	case "nl", "dut", "nld":
		return "Dutch"
	default:
		if code == "" {
			return "Unknown"
		}
		return strings.ToUpper(code)
	}
}
