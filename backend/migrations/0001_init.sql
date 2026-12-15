-- StreamForge PostgreSQL 16 Schema (Migration 0001)
-- Requires extensions: pgcrypto, pg_trgm

CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- ============================================================================
-- 1. USERS & AUTHENTICATION
-- ============================================================================
CREATE TABLE users (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    username            TEXT NOT NULL UNIQUE,
    email               TEXT UNIQUE,
    password_hash       TEXT NOT NULL,
    role                TEXT NOT NULL CHECK (role IN ('admin', 'user')) DEFAULT 'user',
    is_active           BOOLEAN NOT NULL DEFAULT TRUE,
    -- Dedicated Xtream Codes API credentials for IPTV clients
    xc_username         TEXT NOT NULL UNIQUE,
    xc_password_enc     BYTEA NOT NULL,          -- AES-256-GCM encrypted
    max_connections     INT NOT NULL DEFAULT 2,
    expires_at          TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- ============================================================================
-- 2. UPSTREAM IPTV SOURCES & RAW SNAPSHOTS
-- ============================================================================
CREATE TABLE sources (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name                TEXT NOT NULL,
    source_type         TEXT NOT NULL CHECK (source_type IN ('m3u_url', 'm3u_file', 'xc_api')),
    base_url_enc        BYTEA NOT NULL,          -- Encrypted M3U URL or XC host URL
    username_enc        BYTEA,                   -- Encrypted XC username
    password_enc        BYTEA,                   -- Encrypted XC password
    user_agent          TEXT DEFAULT 'IPTVEditor/1.0',
    sync_interval_mins  INT NOT NULL DEFAULT 720,
    last_synced_at      TIMESTAMPTZ,
    last_sync_status    TEXT,
    last_sync_error     TEXT,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Per-user upstream credential overrides (allows multiple users to share 1 layout
-- while authenticating to the provider with their own login)
CREATE TABLE user_source_credentials (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id             UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    source_id           UUID NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    username_enc        BYTEA NOT NULL,
    password_enc        BYTEA NOT NULL,
    UNIQUE (user_id, source_id)
);

CREATE TABLE provider_categories (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    source_id           UUID NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    external_id         TEXT NOT NULL,           -- XC category_id or normalized group-title
    name                TEXT NOT NULL,
    category_type       TEXT NOT NULL CHECK (category_type IN ('live', 'vod', 'series')) DEFAULT 'live',
    is_active           BOOLEAN NOT NULL DEFAULT TRUE,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (source_id, category_type, external_id)
);

CREATE TABLE provider_channels (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    source_id           UUID NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    category_id         UUID REFERENCES provider_categories(id) ON DELETE SET NULL,
    external_id         TEXT NOT NULL,           -- XC stream_id or stable URL/name hash
    raw_name            TEXT NOT NULL,
    normalized_name     TEXT NOT NULL,
    tvg_id              TEXT,
    tvg_name            TEXT,
    tvg_logo            TEXT,
    stream_url_enc      BYTEA NOT NULL,
    stream_icon_ext     TEXT,
    catchup_attrs       JSONB DEFAULT '{}'::jsonb,
    is_active           BOOLEAN NOT NULL DEFAULT TRUE,
    last_seen_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (source_id, external_id)
);

CREATE INDEX idx_provider_channels_source ON provider_channels(source_id);
CREATE INDEX idx_provider_channels_category ON provider_channels(category_id);
CREATE INDEX idx_provider_channels_norm_trgm ON provider_channels USING GIN (normalized_name gin_trgm_ops);

-- ============================================================================
-- 3. EPG SOURCES, CURATED EPG, & PROGRAMMES
-- ============================================================================
CREATE TABLE epg_sources (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name                TEXT NOT NULL,
    epg_type            TEXT NOT NULL CHECK (epg_type IN ('xmltv_url', 'curated_api')),
    url_enc             BYTEA NOT NULL,
    api_key_enc         BYTEA,
    priority            INT NOT NULL DEFAULT 100, -- Lower = higher auto-map priority
    is_enabled          BOOLEAN NOT NULL DEFAULT TRUE,
    last_synced_at      TIMESTAMPTZ,
    last_sync_status    TEXT,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE epg_channels (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    epg_source_id       UUID NOT NULL REFERENCES epg_sources(id) ON DELETE CASCADE,
    xmltv_id            TEXT NOT NULL,
    display_name        TEXT NOT NULL,
    normalized_name     TEXT NOT NULL,
    country_code        TEXT,
    icon_url            TEXT,
    UNIQUE (epg_source_id, xmltv_id)
);

CREATE INDEX idx_epg_channels_xmltv_id ON epg_channels(xmltv_id);
CREATE INDEX idx_epg_channels_norm_trgm ON epg_channels USING GIN (normalized_name gin_trgm_ops);

CREATE TABLE epg_programmes (
    id                  BIGSERIAL PRIMARY KEY,
    epg_channel_id      UUID NOT NULL REFERENCES epg_channels(id) ON DELETE CASCADE,
    start_time          TIMESTAMPTZ NOT NULL,
    stop_time           TIMESTAMPTZ NOT NULL,
    title               TEXT NOT NULL,
    sub_title           TEXT,
    description         TEXT,
    category            TEXT,
    episode_num         TEXT,
    icon_url            TEXT,
    rating              TEXT,
    is_live             BOOLEAN NOT NULL DEFAULT FALSE,
    is_new              BOOLEAN NOT NULL DEFAULT FALSE,
    is_aed_generated    BOOLEAN NOT NULL DEFAULT FALSE
);

CREATE INDEX idx_epg_programmes_channel_time ON epg_programmes(epg_channel_id, start_time, stop_time);

-- ============================================================================
-- 4. ADVANCED EPG DUMMIES (AED)
-- ============================================================================
CREATE TABLE aed_profiles (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name                TEXT NOT NULL,
    mode                TEXT NOT NULL CHECK (mode IN ('regex_only', 'sports_matcher', 'static_block')),
    -- Regex with named capture groups: (?P<title>...), (?P<team1>...), (?P<team2>...), (?P<date>...), (?P<time>...)
    channel_name_regex  TEXT,
    sports_league_id    TEXT,                    -- e.g. NFL, NBA, UFC, EPL
    default_duration_m  INT NOT NULL DEFAULT 180,
    timezone            TEXT NOT NULL DEFAULT 'America/New_York',
    title_template      TEXT NOT NULL DEFAULT '{{title}}',
    desc_template       TEXT NOT NULL DEFAULT '{{league}} - {{team1}} vs {{team2}}',
    fallback_title      TEXT NOT NULL DEFAULT 'No Event Scheduled',
    fallback_desc       TEXT NOT NULL DEFAULT 'Check back later for upcoming live events.',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- ============================================================================
-- 5. CUSTOM LAYOUTS, GROUPS, CHANNELS, & AUTO-SYNC
-- ============================================================================
CREATE TABLE layouts (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name                TEXT NOT NULL,
    description         TEXT,
    epg_days_past       INT NOT NULL DEFAULT 1,
    epg_days_future     INT NOT NULL DEFAULT 7,
    -- Global EPG formatting options (two-line titles, tags, etc.)
    epg_format_config   JSONB NOT NULL DEFAULT '{
        "two_line_title": false,
        "title_template": "{{title}}",
        "second_line_template": "{{sub_title}}",
        "prepend_live_tag": false,
        "prepend_new_tag": false
    }'::jsonb,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE layout_groups (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    layout_id           UUID NOT NULL REFERENCES layouts(id) ON DELETE CASCADE,
    name                TEXT NOT NULL,
    sort_order          INT NOT NULL DEFAULT 0,
    is_hidden           BOOLEAN NOT NULL DEFAULT FALSE,
    starting_number     INT,                     -- Optional channel numbering block start
    -- Auto-syncing configuration
    auto_sync_enabled   BOOLEAN NOT NULL DEFAULT FALSE,
    linked_category_ids UUID[] NOT NULL DEFAULT '{}',
    sync_include_regex  TEXT,
    sync_exclude_regex  TEXT,
    default_format_rules JSONB DEFAULT '[]'::jsonb,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_layout_groups_layout ON layout_groups(layout_id, sort_order);

CREATE TABLE layout_channels (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    layout_id           UUID NOT NULL REFERENCES layouts(id) ON DELETE CASCADE,
    layout_group_id     UUID NOT NULL REFERENCES layout_groups(id) ON DELETE CASCADE,
    provider_channel_id UUID NOT NULL REFERENCES provider_channels(id) ON DELETE CASCADE,
    -- XC numeric stream_id exposed to clients (unique per layout)
    xc_stream_id        SERIAL,
    custom_name         TEXT NOT NULL,
    channel_number      INT,
    sort_order          INT NOT NULL DEFAULT 0,
    is_hidden           BOOLEAN NOT NULL DEFAULT FALSE,
    custom_logo_url     TEXT,
    -- EPG mapping (either real EPG channel OR AED profile)
    epg_channel_id      UUID REFERENCES epg_channels(id) ON DELETE SET NULL,
    aed_profile_id      UUID REFERENCES aed_profiles(id) ON DELETE SET NULL,
    epg_mapping_locked  BOOLEAN NOT NULL DEFAULT FALSE,
    epg_time_offset_min INT NOT NULL DEFAULT 0,
    epg_format_override JSONB,
    backup_channel_ids  UUID[] NOT NULL DEFAULT '{}',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_layout_channels_group ON layout_channels(layout_group_id, sort_order);
CREATE INDEX idx_layout_channels_layout ON layout_channels(layout_id);

-- Prevents auto-sync from re-adding channels the user explicitly deleted from a group
CREATE TABLE layout_exclusions (
    layout_group_id     UUID NOT NULL REFERENCES layout_groups(id) ON DELETE CASCADE,
    provider_channel_id UUID NOT NULL REFERENCES provider_channels(id) ON DELETE CASCADE,
    PRIMARY KEY (layout_group_id, provider_channel_id)
);

-- ============================================================================
-- 6. MULTI-USER LAYOUT ASSIGNMENTS & VOD/SERIES PASSTHROUGH
-- ============================================================================
CREATE TABLE user_layouts (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id             UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    layout_id           UUID NOT NULL REFERENCES layouts(id) ON DELETE CASCADE,
    is_primary_xc       BOOLEAN NOT NULL DEFAULT TRUE,
    vod_source_id       UUID REFERENCES sources(id) ON DELETE SET NULL,
    allowed_vod_cats    TEXT[],                  -- NULL = all categories allowed
    allowed_series_cats TEXT[],                  -- NULL = all categories allowed
    proxy_streams       BOOLEAN NOT NULL DEFAULT FALSE,
    UNIQUE (user_id, layout_id)
);

-- ============================================================================
-- 7. SCHEDULED CLOUD SYNC (DROPBOX & GOOGLE DRIVE)
-- ============================================================================
CREATE TABLE cloud_sync_targets (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    layout_id           UUID NOT NULL REFERENCES layouts(id) ON DELETE CASCADE,
    user_id             UUID REFERENCES users(id) ON DELETE CASCADE, -- Optional user-specific export
    provider            TEXT NOT NULL CHECK (provider IN ('dropbox', 'google_drive')),
    access_token_enc    BYTEA NOT NULL,
    refresh_token_enc   BYTEA NOT NULL,
    token_expires_at    TIMESTAMPTZ,
    remote_folder_path  TEXT NOT NULL,
    m3u_filename        TEXT NOT NULL DEFAULT 'playlist.m3u8',
    epg_filename        TEXT NOT NULL DEFAULT 'guide.xml.gz',
    -- Persisted cloud file IDs / share links so URLs remain static across overwrites
    m3u_remote_file_id  TEXT,
    epg_remote_file_id  TEXT,
    m3u_public_url      TEXT,
    epg_public_url      TEXT,
    cron_schedule       TEXT NOT NULL DEFAULT '0 4 * * *', -- Daily at 04:00
    is_enabled          BOOLEAN NOT NULL DEFAULT TRUE,
    last_synced_at      TIMESTAMPTZ,
    last_sync_status    TEXT,
    last_sync_error     TEXT,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE sync_jobs (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    job_type            TEXT NOT NULL CHECK (job_type IN ('source_sync', 'epg_sync', 'aed_run', 'cloud_push')),
    target_id           UUID NOT NULL,
    status              TEXT NOT NULL CHECK (status IN ('queued', 'running', 'completed', 'failed')),
    stats               JSONB DEFAULT '{}'::jsonb,
    error_message       TEXT,
    started_at          TIMESTAMPTZ,
    finished_at         TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
