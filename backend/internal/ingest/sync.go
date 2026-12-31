package ingest

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/streamforge/backend/internal/crypto"
	"github.com/streamforge/backend/internal/liveurl"
)

const batchSize = 3000

// SourceSyncStats summarizes an IPTV source ingestion run.
type SourceSyncStats struct {
	CategoriesUpserted  int   `json:"categories_upserted"`
	ChannelsUpserted    int   `json:"channels_upserted"`
	ChannelsDeactivated int   `json:"channels_deactivated"`
	DurationMs          int64 `json:"duration_ms"`
}

// EPGSyncStats summarizes an XMLTV ingestion run.
type EPGSyncStats struct {
	ChannelsUpserted   int   `json:"channels_upserted"`
	ProgrammesInserted int   `json:"programmes_inserted"`
	DurationMs         int64 `json:"duration_ms"`
}

// Service handles streaming ingestion of IPTV sources (M3U & XC) and XMLTV EPGs into PostgreSQL.
type Service struct {
	pool       *pgxpool.Pool
	cipher     *crypto.Cipher
	httpClient *http.Client
}

// NewService creates a new ingestion Service.
func NewService(pool *pgxpool.Pool, cipher *crypto.Cipher) *Service {
	// Use HTTP/1.1 transport (TLSNextProto empty map disables HTTP/2) to avoid
	// Cloudflare/nginx HTTP/2 PROTOCOL_ERROR stream resets on large 100MB+ IPTV/XMLTV downloads.
	tr := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   30 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		TLSNextProto:          make(map[string]func(authority string, c *tls.Conn) http.RoundTripper),
		ForceAttemptHTTP2:     false,
	}
	return &Service{
		pool:       pool,
		cipher:     cipher,
		httpClient: &http.Client{Timeout: 10 * time.Minute, Transport: tr},
	}
}

// SyncSource refreshes a configured IPTV source (m3u_url, m3u_file, or xc_api).
func (s *Service) SyncSource(ctx context.Context, sourceID uuid.UUID) (*SourceSyncStats, error) {
	var (
		sourceType string
		baseURLEnc []byte
		userEnc    []byte
		passEnc    []byte
		userAgent  string
	)
	err := s.pool.QueryRow(ctx, `
		SELECT source_type, base_url_enc, username_enc, password_enc, COALESCE(user_agent, 'IPTVEditor/1.0')
		FROM sources WHERE id = $1
	`, sourceID).Scan(&sourceType, &baseURLEnc, &userEnc, &passEnc, &userAgent)
	if err != nil {
		return nil, fmt.Errorf("loading source %s: %w", sourceID, err)
	}

	baseURL, err := s.cipher.DecryptString(baseURLEnc)
	if err != nil {
		return nil, fmt.Errorf("decrypting source url: %w", err)
	}

	var stats *SourceSyncStats
	var syncErr error

	switch sourceType {
	case "m3u_url":
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL, nil)
		if err != nil {
			syncErr = err
			break
		}
		req.Header.Set("User-Agent", userAgent)
		resp, err := s.httpClient.Do(req)
		if err != nil {
			syncErr = fmt.Errorf("fetching m3u url: %w", err)
			break
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			syncErr = fmt.Errorf("m3u url returned HTTP %d", resp.StatusCode)
			break
		}
		stats, syncErr = s.SyncM3UReader(ctx, sourceID, resp.Body)

	case "m3u_file":
		f, err := os.Open(baseURL)
		if err != nil {
			syncErr = fmt.Errorf("opening uploaded m3u file: %w", err)
			break
		}
		defer f.Close()
		stats, syncErr = s.SyncM3UReader(ctx, sourceID, f)

	case "xc_api":
		username, err := s.cipher.DecryptString(userEnc)
		if err != nil {
			syncErr = fmt.Errorf("decrypting xc username: %w", err)
			break
		}
		password, err := s.cipher.DecryptString(passEnc)
		if err != nil {
			syncErr = fmt.Errorf("decrypting xc password: %w", err)
			break
		}
		stats, syncErr = s.syncXCSource(ctx, sourceID, baseURL, username, password, userAgent)

	default:
		syncErr = fmt.Errorf("unsupported source_type: %s", sourceType)
	}

	s.recordSourceStatus(ctx, sourceID, syncErr)
	return stats, syncErr
}

func (s *Service) recordSourceStatus(ctx context.Context, sourceID uuid.UUID, syncErr error) {
	status := "completed"
	var errMsg *string
	if syncErr != nil {
		status = "failed"
		msg := syncErr.Error()
		errMsg = &msg
	}
	_, _ = s.pool.Exec(ctx, `
		UPDATE sources
		SET last_synced_at = NOW(), last_sync_status = $2, last_sync_error = $3, updated_at = NOW()
		WHERE id = $1
	`, sourceID, status, errMsg)
}

// SyncM3UReader streams an M3U playlist from any io.Reader and batch-upserts into PostgreSQL.
func (s *Service) SyncM3UReader(ctx context.Context, sourceID uuid.UUID, r io.Reader) (*SourceSyncStats, error) {
	return s.ingestChannelsStream(ctx, sourceID, func(emit func(ParsedChannel) error) error {
		_, err := StreamM3U(r, emit)
		return err
	})
}

func (s *Service) syncXCSource(ctx context.Context, sourceID uuid.UUID, baseURL, username, password, userAgent string) (*SourceSyncStats, error) {
	xcClient := NewXCClient(userAgent)
	cats, err := xcClient.FetchLiveCategories(ctx, baseURL, username, password)
	if err != nil {
		return nil, err
	}
	return s.ingestChannelsStream(ctx, sourceID, func(emit func(ParsedChannel) error) error {
		_, err := xcClient.StreamLiveChannels(ctx, baseURL, username, password, cats, emit)
		return err
	})
}

func (s *Service) ingestChannelsStream(
	ctx context.Context,
	sourceID uuid.UUID,
	producer func(emit func(ParsedChannel) error) error,
) (*SourceSyncStats, error) {
	started := time.Now().UTC()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("beginning source sync tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Temp staging table for high-speed pgx.CopyFrom batch upserts.
	_, err = tx.Exec(ctx, `
		CREATE TEMP TABLE tmp_provider_channels (
			category_id     UUID,
			external_id     TEXT NOT NULL,
			raw_name        TEXT NOT NULL,
			normalized_name TEXT NOT NULL,
			tvg_id          TEXT,
			tvg_name        TEXT,
			tvg_logo        TEXT,
			stream_url_enc  BYTEA NOT NULL,
			live_url_kind   TEXT NOT NULL,
			catchup_attrs   JSONB NOT NULL
		) ON COMMIT DROP
	`)
	if err != nil {
		return nil, fmt.Errorf("creating temp channels table: %w", err)
	}

	catCache := make(map[string]uuid.UUID)
	ensureCategory := func(extID, name string) (uuid.UUID, error) {
		if id, ok := catCache[extID]; ok {
			return id, nil
		}
		var id uuid.UUID
		err := tx.QueryRow(ctx, `
			INSERT INTO provider_categories (source_id, external_id, name, category_type, is_active)
			VALUES ($1, $2, $3, 'live', TRUE)
			ON CONFLICT (source_id, category_type, external_id)
			DO UPDATE SET name = EXCLUDED.name, is_active = TRUE
			RETURNING id
		`, sourceID, extID, name).Scan(&id)
		if err != nil {
			return uuid.Nil, fmt.Errorf("upserting category %q: %w", name, err)
		}
		catCache[extID] = id
		return id, nil
	}

	seenInBatch := make(map[string]int, batchSize)
	batchRows := make([][]any, 0, batchSize)
	totalUpserted := 0

	flushBatch := func() error {
		if len(batchRows) == 0 {
			return nil
		}
		if _, err := tx.Exec(ctx, `TRUNCATE tmp_provider_channels`); err != nil {
			return fmt.Errorf("truncating temp channels: %w", err)
		}
		_, err := tx.CopyFrom(
			ctx,
			pgx.Identifier{"tmp_provider_channels"},
			[]string{
				"category_id", "external_id", "raw_name", "normalized_name",
				"tvg_id", "tvg_name", "tvg_logo", "stream_url_enc", "live_url_kind", "catchup_attrs",
			},
			pgx.CopyFromRows(batchRows),
		)
		if err != nil {
			return fmt.Errorf("copying channel batch: %w", err)
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO provider_channels (
				source_id, category_id, external_id, raw_name, normalized_name,
				tvg_id, tvg_name, tvg_logo, stream_url_enc, live_url_kind, catchup_attrs, is_active, last_seen_at
			)
			SELECT
				$1, category_id, external_id, raw_name, normalized_name,
				tvg_id, tvg_name, tvg_logo, stream_url_enc, live_url_kind, catchup_attrs, TRUE, $2
			FROM tmp_provider_channels
			ON CONFLICT (source_id, external_id) DO UPDATE SET
				category_id     = EXCLUDED.category_id,
				raw_name        = EXCLUDED.raw_name,
				normalized_name = EXCLUDED.normalized_name,
				tvg_id          = EXCLUDED.tvg_id,
				tvg_name        = EXCLUDED.tvg_name,
				tvg_logo        = EXCLUDED.tvg_logo,
				stream_url_enc  = EXCLUDED.stream_url_enc,
				live_url_kind   = EXCLUDED.live_url_kind,
				catchup_attrs   = EXCLUDED.catchup_attrs,
				is_active       = TRUE,
				last_seen_at    = EXCLUDED.last_seen_at
		`, sourceID, started)
		if err != nil {
			return fmt.Errorf("merging channel batch: %w", err)
		}
		totalUpserted += len(batchRows)
		batchRows = batchRows[:0]
		clear(seenInBatch)
		return nil
	}

	err = producer(func(ch ParsedChannel) error {
		catID, err := ensureCategory(ch.CategoryExternalID, ch.CategoryName)
		if err != nil {
			return err
		}
		encURL, err := s.cipher.EncryptString(ch.StreamURL)
		if err != nil {
			return fmt.Errorf("encrypting stream url: %w", err)
		}
		catchupJSON, _ := json.Marshal(ch.CatchupAttrs)
		if len(catchupJSON) == 0 {
			catchupJSON = []byte("{}")
		}

		kind := liveurl.Generated
		if !ch.GeneratedXC {
			kind = liveurl.FixedKind(ch.StreamURL)
		}
		row := []any{
			catID,
			ch.ExternalID,
			ch.RawName,
			ch.NormalizedName,
			nullableText(ch.TvgID),
			nullableText(ch.TvgName),
			nullableText(ch.TvgLogo),
			encURL,
			kind,
			catchupJSON,
		}

		// Deduplicate external_id within the same batch so ON CONFLICT DO UPDATE never hits the same key twice.
		if idx, exists := seenInBatch[ch.ExternalID]; exists {
			batchRows[idx] = row
		} else {
			seenInBatch[ch.ExternalID] = len(batchRows)
			batchRows = append(batchRows, row)
		}

		if len(batchRows) >= batchSize {
			return flushBatch()
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := flushBatch(); err != nil {
		return nil, err
	}
	if totalUpserted == 0 {
		return nil, fmt.Errorf("source refresh yielded no channels, keeping the previous lineup")
	}

	// Mark channels absent from this sync as inactive (NEVER hard-delete!).
	tag, err := tx.Exec(ctx, `
		UPDATE provider_channels
		SET is_active = FALSE
		WHERE source_id = $1 AND is_active = TRUE AND last_seen_at < $2
	`, sourceID, started)
	if err != nil {
		return nil, fmt.Errorf("deactivating missing provider channels: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("committing source sync tx: %w", err)
	}

	return &SourceSyncStats{
		CategoriesUpserted:  len(catCache),
		ChannelsUpserted:    totalUpserted,
		ChannelsDeactivated: int(tag.RowsAffected()),
		DurationMs:          time.Since(started).Milliseconds(),
	}, nil
}

// SyncEPGSource downloads and ingests an XMLTV EPG source (.xml, .xml.gz, or .zip).
func (s *Service) SyncEPGSource(ctx context.Context, epgSourceID uuid.UUID) (*EPGSyncStats, error) {
	var urlEnc []byte
	err := s.pool.QueryRow(ctx, `SELECT url_enc FROM epg_sources WHERE id = $1`, epgSourceID).Scan(&urlEnc)
	if err != nil {
		return nil, fmt.Errorf("loading epg source %s: %w", epgSourceID, err)
	}
	rawURL, err := s.cipher.DecryptString(urlEnc)
	if err != nil {
		return nil, fmt.Errorf("decrypting epg url: %w", err)
	}

	var reader io.ReadCloser
	if strings.HasPrefix(rawURL, "http://") || strings.HasPrefix(rawURL, "https://") {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			s.recordEPGStatus(ctx, epgSourceID, "failed")
			return nil, err
		}
		req.Header.Set("User-Agent", "TiviMate/4.7.0")
		resp, err := s.httpClient.Do(req)
		if err != nil {
			s.recordEPGStatus(ctx, epgSourceID, "failed")
			return nil, fmt.Errorf("fetching xmltv url: %w", err)
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			s.recordEPGStatus(ctx, epgSourceID, "failed")
			return nil, fmt.Errorf("xmltv url returned HTTP %d", resp.StatusCode)
		}
		// Stream download straight to a temporary disk file (32KB buffer, zero RAM bloat) so the
		// upstream HTTP connection closes cleanly before PostgreSQL batch inserts begin.
		tmp, tmpErr := os.CreateTemp("", "streamforge-xmltv-*")
		if tmpErr != nil {
			_ = resp.Body.Close()
			s.recordEPGStatus(ctx, epgSourceID, "failed")
			return nil, fmt.Errorf("creating temp spool file for xmltv: %w", tmpErr)
		}
		tmpName := tmp.Name()
		defer os.Remove(tmpName)

		_, copyErr := io.Copy(tmp, resp.Body)
		_ = resp.Body.Close()
		if copyErr != nil {
			_ = tmp.Close()
			s.recordEPGStatus(ctx, epgSourceID, "failed")
			return nil, fmt.Errorf("downloading xmltv stream: %w", copyErr)
		}
		if _, seekErr := tmp.Seek(0, io.SeekStart); seekErr != nil {
			_ = tmp.Close()
			s.recordEPGStatus(ctx, epgSourceID, "failed")
			return nil, seekErr
		}
		reader = tmp
	} else {
		f, err := os.Open(rawURL)
		if err != nil {
			s.recordEPGStatus(ctx, epgSourceID, "failed")
			return nil, fmt.Errorf("opening local xmltv file: %w", err)
		}
		reader = f
	}
	defer reader.Close()

	stats, err := s.SyncXMLTVReader(ctx, epgSourceID, reader)
	if err != nil {
		s.recordEPGStatus(ctx, epgSourceID, "failed")
		return nil, err
	}
	s.recordEPGStatus(ctx, epgSourceID, "completed")
	return stats, nil
}

func (s *Service) recordEPGStatus(ctx context.Context, epgSourceID uuid.UUID, status string) {
	_, _ = s.pool.Exec(ctx, `
		UPDATE epg_sources SET last_synced_at = NOW(), last_sync_status = $2 WHERE id = $1
	`, epgSourceID, status)
}

// SyncXMLTVReader token-streams an XMLTV payload and batch-inserts channels & programmes via pgx.CopyFrom.
func (s *Service) SyncXMLTVReader(ctx context.Context, epgSourceID uuid.UUID, r io.Reader) (*EPGSyncStats, error) {
	started := time.Now().UTC()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("beginning epg sync tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Serialize replacements for a single source, even when the feed omits
	// <channel> tags. A failed import rolls all changes back together.
	if _, err := tx.Exec(ctx, `SELECT id FROM epg_sources WHERE id = $1 FOR UPDATE`, epgSourceID); err != nil {
		return nil, fmt.Errorf("locking epg source: %w", err)
	}

	// Keep unexpired listings for any channels missing from the new guide.
	_, err = tx.Exec(ctx, `
		DELETE FROM epg_programmes
		WHERE is_aed_generated = FALSE
		  AND stop_time <= NOW()
		  AND epg_channel_id IN (SELECT id FROM epg_channels WHERE epg_source_id = $1)
	`, epgSourceID)
	if err != nil {
		return nil, fmt.Errorf("clearing stale programmes: %w", err)
	}

	channelIDMap := make(map[string]uuid.UUID)
	// Preload existing epg_channels for this source.
	rows, err := tx.Query(ctx, `SELECT id, xmltv_id FROM epg_channels WHERE epg_source_id = $1`, epgSourceID)
	if err != nil {
		return nil, fmt.Errorf("loading existing epg channels: %w", err)
	}
	for rows.Next() {
		var id uuid.UUID
		var xmltvID string
		if err := rows.Scan(&id, &xmltvID); err != nil {
			rows.Close()
			return nil, err
		}
		channelIDMap[xmltvID] = id
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading existing epg channels: %w", err)
	}

	ensureEPGChannel := func(ch ParsedEPGChannel) (uuid.UUID, error) {
		var id uuid.UUID
		err := tx.QueryRow(ctx, `
			INSERT INTO epg_channels (epg_source_id, xmltv_id, display_name, normalized_name, icon_url)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (epg_source_id, xmltv_id) DO UPDATE SET
				display_name    = EXCLUDED.display_name,
				normalized_name = EXCLUDED.normalized_name,
				icon_url        = COALESCE(EXCLUDED.icon_url, epg_channels.icon_url)
			RETURNING id
		`, epgSourceID, ch.XMLTVID, ch.DisplayName, ch.NormalizedName, nullableText(ch.IconURL)).Scan(&id)
		if err != nil {
			return uuid.Nil, fmt.Errorf("upserting epg channel %q: %w", ch.XMLTVID, err)
		}
		channelIDMap[ch.XMLTVID] = id
		return id, nil
	}

	progRows := make([][]any, 0, batchSize)
	replaced := make(map[uuid.UUID]bool)
	var toReplace []uuid.UUID
	programmesInserted := 0
	channelsUpserted := 0

	flushProgrammes := func() error {
		if len(progRows) == 0 {
			return nil
		}
		// Replace each channel once, before its first batch. A channel may
		// occur in many batches, and a channel tag alone is not a schedule.
		if len(toReplace) > 0 {
			if _, err := tx.Exec(ctx, `
				DELETE FROM epg_programmes
				WHERE is_aed_generated = FALSE AND epg_channel_id = ANY($1::uuid[])
			`, toReplace); err != nil {
				return fmt.Errorf("replacing channel programmes: %w", err)
			}
			toReplace = toReplace[:0]
		}
		_, err := tx.CopyFrom(
			ctx,
			pgx.Identifier{"epg_programmes"},
			[]string{
				"epg_channel_id", "start_time", "stop_time", "title",
				"sub_title", "description", "category", "episode_num",
				"icon_url", "rating", "is_live", "is_new", "is_aed_generated",
			},
			pgx.CopyFromRows(progRows),
		)
		if err != nil {
			return fmt.Errorf("copying epg programmes batch: %w", err)
		}
		programmesInserted += len(progRows)
		progRows = progRows[:0]
		return nil
	}

	_, _, err = StreamXMLTV(
		r,
		func(ch ParsedEPGChannel) error {
			if _, err := ensureEPGChannel(ch); err != nil {
				return err
			}
			channelsUpserted++
			return nil
		},
		func(p ParsedEPGProgramme) error {
			chUUID, ok := channelIDMap[p.ChannelXMLTVID]
			if !ok {
				// Some XMLTV feeds emit <programme> without a preceding <channel> tag.
				var err error
				chUUID, err = ensureEPGChannel(ParsedEPGChannel{
					XMLTVID:        p.ChannelXMLTVID,
					DisplayName:    p.ChannelXMLTVID,
					NormalizedName: NormalizeName(p.ChannelXMLTVID),
				})
				if err != nil {
					return err
				}
				channelsUpserted++
			}
			if !replaced[chUUID] {
				replaced[chUUID] = true
				toReplace = append(toReplace, chUUID)
			}
			progRows = append(progRows, []any{
				chUUID,
				p.StartTime,
				p.StopTime,
				p.Title,
				nullableText(p.SubTitle),
				nullableText(p.Description),
				nullableText(p.Category),
				nullableText(p.EpisodeNum),
				nullableText(p.IconURL),
				nullableText(p.Rating),
				p.IsLive,
				p.IsNew,
				false,
			})
			if len(progRows) >= batchSize {
				return flushProgrammes()
			}
			return nil
		},
	)
	if err != nil {
		return nil, err
	}
	if err := flushProgrammes(); err != nil {
		return nil, err
	}
	if programmesInserted == 0 {
		// A channel-only catalog is valid input for guide matching, but
		// must not replace a source that already has usable listings.
		var hasListings bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM epg_programmes p JOIN epg_channels c ON c.id = p.epg_channel_id
				WHERE c.epg_source_id = $1 AND NOT p.is_aed_generated
			)
		`, epgSourceID).Scan(&hasListings); err != nil {
			return nil, fmt.Errorf("checking existing guide: %w", err)
		}
		if channelsUpserted == 0 || hasListings {
			return nil, fmt.Errorf("guide refresh yielded no programmes, keeping the previous guide")
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("committing epg sync tx: %w", err)
	}

	return &EPGSyncStats{
		ChannelsUpserted:   channelsUpserted,
		ProgrammesInserted: programmesInserted,
		DurationMs:         time.Since(started).Milliseconds(),
	}, nil
}

func nullableText(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}
