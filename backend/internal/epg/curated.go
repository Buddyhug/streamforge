package epg

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/streamforge/backend/internal/ingest"
)

// CuratedCatalogIndex mirrors the upstream curated EPG catalog index.json contract.
type CuratedCatalogIndex struct {
	Version   string                `json:"version"`
	UpdatedAt string                `json:"updated_at"`
	Countries []CuratedCountryShard `json:"countries"`
}

// CuratedCountryShard describes one regional compressed XMLTV shard ({country}.xml.gz).
type CuratedCountryShard struct {
	Code     string                `json:"code"`      // e.g. "US", "UK", "CA"
	Name     string                `json:"name"`      // e.g. "United States"
	ShardURL string                `json:"shard_url"` // relative or absolute URL to {country}.xml.gz
	Channels []CuratedCatalogEntry `json:"channels"`
}

// CuratedCatalogEntry is a channel listing inside index.json.
type CuratedCatalogEntry struct {
	XMLTVID     string `json:"xmltv_id"`
	DisplayName string `json:"display_name"`
	IconURL     string `json:"icon_url,omitempty"`
}

// CuratedSyncStats summarizes a curated EPG sync run.
type CuratedSyncStats struct {
	CountriesSynced    int   `json:"countries_synced"`
	ChannelsUpserted   int   `json:"channels_upserted"`
	ProgrammesInserted int   `json:"programmes_inserted"`
	DurationMs         int64 `json:"duration_ms"`
}

// CuratedEPGClient consumes a curated EPG catalog index.json and compressed {country}.xml.gz shards.
type CuratedEPGClient struct {
	BaseURL              string
	APIKey               string
	HTTPClient           *http.Client
	allowPrivateTestURLs bool
}

// NewCuratedEPGClient constructs a CuratedEPGClient.
func NewCuratedEPGClient(baseURL, apiKey string) *CuratedEPGClient {
	return &CuratedEPGClient{
		BaseURL:    strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		APIKey:     strings.TrimSpace(apiKey),
		HTTPClient: newCuratedHTTPClient(false),
	}
}

// SetHTTPClientForTests overrides the guarded outbound client for deterministic
// integration tests. Production code should always use NewCuratedEPGClient's client.
func (c *CuratedEPGClient) SetHTTPClientForTests(client *http.Client) {
	if client != nil {
		c.HTTPClient = client
		c.allowPrivateTestURLs = true
	}
}

func (c *CuratedEPGClient) newRequest(ctx context.Context, rawURL string) (*http.Request, error) {
	if err := validateCuratedURL(rawURL, c.allowPrivateTestURLs); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "StreamForge-CuratedEPG/1.0")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
		req.Header.Set("X-API-Key", c.APIKey)
	}
	return req, nil
}

// FetchIndex downloads and decodes index.json from the curated EPG endpoint.
func (c *CuratedEPGClient) FetchIndex(ctx context.Context) (*CuratedCatalogIndex, error) {
	indexURL := c.BaseURL
	if !strings.HasSuffix(strings.ToLower(indexURL), ".json") {
		indexURL = indexURL + "/index.json"
	}
	req, err := c.newRequest(ctx, indexURL)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching curated index: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("curated index returned HTTP %d", resp.StatusCode)
	}
	var idx CuratedCatalogIndex
	if err := decodeCuratedIndex(resp, &idx); err != nil {
		return nil, fmt.Errorf("decoding curated index.json: %w", err)
	}
	return &idx, nil
}

// SyncCuratedSource fetches the curated index and streams every country shard into PostgreSQL.
func (s *Service) SyncCuratedSource(ctx context.Context, epgSourceID uuid.UUID, baseURL, apiKey string) (*CuratedSyncStats, error) {
	started := time.Now().UTC()
	client := NewCuratedEPGClient(baseURL, apiKey)
	if s.curatedHTTPClient != nil {
		client.SetHTTPClientForTests(s.curatedHTTPClient)
	}

	idx, err := client.FetchIndex(ctx)
	if err != nil {
		_, _ = s.pool.Exec(ctx, `UPDATE epg_sources SET last_synced_at = NOW(), last_sync_status = 'failed' WHERE id = $1`, epgSourceID)
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Clear previous non-AED programmes for this curated EPG source.
	if _, err := tx.Exec(ctx, `
		DELETE FROM epg_programmes
		WHERE is_aed_generated = FALSE
		  AND epg_channel_id IN (SELECT id FROM epg_channels WHERE epg_source_id = $1)
	`, epgSourceID); err != nil {
		return nil, fmt.Errorf("clearing old curated programmes: %w", err)
	}

	channelIDByXMLTV := make(map[string]uuid.UUID)
	channelsUpserted := 0

	upsertChan := func(countryCode, xmltvID, displayName, iconURL string) (uuid.UUID, error) {
		var id uuid.UUID
		var iconPtr *string
		if strings.TrimSpace(iconURL) != "" {
			v := strings.TrimSpace(iconURL)
			iconPtr = &v
		}
		var countryPtr *string
		if strings.TrimSpace(countryCode) != "" {
			v := strings.ToUpper(strings.TrimSpace(countryCode))
			countryPtr = &v
		}
		err := tx.QueryRow(ctx, `
			INSERT INTO epg_channels (epg_source_id, xmltv_id, display_name, normalized_name, country_code, icon_url)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (epg_source_id, xmltv_id) DO UPDATE SET
				display_name    = EXCLUDED.display_name,
				normalized_name = EXCLUDED.normalized_name,
				country_code    = COALESCE(EXCLUDED.country_code, epg_channels.country_code),
				icon_url        = COALESCE(EXCLUDED.icon_url, epg_channels.icon_url)
			RETURNING id
		`, epgSourceID, xmltvID, displayName, ingest.NormalizeName(displayName), countryPtr, iconPtr).Scan(&id)
		if err != nil {
			return uuid.Nil, err
		}
		channelIDByXMLTV[xmltvID] = id
		channelsUpserted++
		return id, nil
	}

	// Upsert index catalog entries first (with country_code!).
	for _, country := range idx.Countries {
		for _, ch := range country.Channels {
			if _, err := upsertChan(country.Code, ch.XMLTVID, ch.DisplayName, ch.IconURL); err != nil {
				return nil, fmt.Errorf("upserting curated catalog channel %q: %w", ch.XMLTVID, err)
			}
		}
	}

	const batchLimit = 3000
	progBatch := make([][]any, 0, batchLimit)
	programmesInserted := 0

	flushProgs := func() error {
		if len(progBatch) == 0 {
			return nil
		}
		_, err := tx.CopyFrom(
			ctx,
			pgx.Identifier{"epg_programmes"},
			[]string{
				"epg_channel_id", "start_time", "stop_time", "title",
				"sub_title", "description", "category", "episode_num",
				"icon_url", "rating", "is_live", "is_new", "is_aed_generated",
			},
			pgx.CopyFromRows(progBatch),
		)
		if err != nil {
			return fmt.Errorf("copying curated programmes: %w", err)
		}
		programmesInserted += len(progBatch)
		progBatch = progBatch[:0]
		return nil
	}

	// Stream each country's compressed XMLTV shard.
	baseTrimmed := strings.TrimSuffix(client.BaseURL, "/index.json")
	for _, country := range idx.Countries {
		shardURL := strings.TrimSpace(country.ShardURL)
		if shardURL == "" {
			shardURL = fmt.Sprintf("%s/%s.xml.gz", baseTrimmed, strings.ToLower(country.Code))
		} else if !strings.HasPrefix(shardURL, "http://") && !strings.HasPrefix(shardURL, "https://") {
			shardURL = baseTrimmed + "/" + strings.TrimLeft(shardURL, "/")
		}

		req, err := client.newRequest(ctx, shardURL)
		if err != nil {
			return nil, err
		}
		resp, err := client.HTTPClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("fetching curated shard %s: %w", country.Code, err)
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			return nil, fmt.Errorf("curated shard %s returned HTTP %d", country.Code, resp.StatusCode)
		}

		_, _, streamErr := ingest.StreamXMLTV(
			resp.Body,
			func(ch ingest.ParsedEPGChannel) error {
				if _, exists := channelIDByXMLTV[ch.XMLTVID]; !exists {
					_, err := upsertChan(country.Code, ch.XMLTVID, ch.DisplayName, ch.IconURL)
					return err
				}
				return nil
			},
			func(p ingest.ParsedEPGProgramme) error {
				chUUID, ok := channelIDByXMLTV[p.ChannelXMLTVID]
				if !ok {
					var err error
					chUUID, err = upsertChan(country.Code, p.ChannelXMLTVID, p.ChannelXMLTVID, "")
					if err != nil {
						return err
					}
				}
				progBatch = append(progBatch, []any{
					chUUID, p.StartTime, p.StopTime, p.Title,
					nullStr(p.SubTitle), nullStr(p.Description), nullStr(p.Category),
					nullStr(p.EpisodeNum), nullStr(p.IconURL), nullStr(p.Rating),
					p.IsLive, p.IsNew, false,
				})
				if len(progBatch) >= batchLimit {
					return flushProgs()
				}
				return nil
			},
		)
		_ = resp.Body.Close()
		if streamErr != nil {
			return nil, fmt.Errorf("streaming curated shard %s: %w", country.Code, streamErr)
		}
	}

	if err := flushProgs(); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	_, _ = s.pool.Exec(ctx, `UPDATE epg_sources SET last_synced_at = NOW(), last_sync_status = 'completed' WHERE id = $1`, epgSourceID)

	return &CuratedSyncStats{
		CountriesSynced:    len(idx.Countries),
		ChannelsUpserted:   channelsUpserted,
		ProgrammesInserted: programmesInserted,
		DurationMs:         time.Since(started).Milliseconds(),
	}, nil
}

func nullStr(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}
