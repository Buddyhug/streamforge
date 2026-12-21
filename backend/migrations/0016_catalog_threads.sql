-- Migration 0016: Curated movie/show catalog threads (Trakt + ChillLink-compatible feeds)

CREATE TABLE IF NOT EXISTS catalog_settings (
    id                    INT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    trakt_client_id_enc   BYTEA,
    trakt_access_token_enc BYTEA,
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO catalog_settings (id) VALUES (1) ON CONFLICT (id) DO NOTHING;

CREATE TABLE IF NOT EXISTS catalog_threads (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name             TEXT NOT NULL,
    description      TEXT NOT NULL DEFAULT '',
    media_type       TEXT NOT NULL CHECK (media_type IN ('movie', 'series', 'mixed')),
    source_provider  TEXT NOT NULL CHECK (source_provider IN ('trakt', 'chilllink')),
    source_ref       TEXT NOT NULL, -- Trakt path or redacted ChillLink URL for display/deduplication
    source_url_enc   BYTEA,         -- Full ChillLink feed URL, including any token, encrypted at rest
    max_items        INT NOT NULL DEFAULT 50 CHECK (max_items BETWEEN 1 AND 250),
    is_system        BOOLEAN NOT NULL DEFAULT FALSE,
    is_enabled       BOOLEAN NOT NULL DEFAULT TRUE,
    sort_order       INT NOT NULL DEFAULT 0,
    last_synced_at   TIMESTAMPTZ,
    last_sync_status TEXT,
    last_sync_error  TEXT,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (source_provider, source_ref)
);

CREATE INDEX IF NOT EXISTS idx_catalog_threads_enabled ON catalog_threads(is_enabled, sort_order, name);

CREATE TABLE IF NOT EXISTS catalog_thread_items (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    thread_id      UUID NOT NULL REFERENCES catalog_threads(id) ON DELETE CASCADE,
    media_type     TEXT NOT NULL CHECK (media_type IN ('movie', 'series')),
    external_id    TEXT NOT NULL,
    title          TEXT NOT NULL,
    release_year   INT NOT NULL DEFAULT 0,
    overview       TEXT NOT NULL DEFAULT '',
    poster_url     TEXT NOT NULL DEFAULT '',
    backdrop_url   TEXT NOT NULL DEFAULT '',
    rating         DOUBLE PRECISION,
    rank           INT NOT NULL DEFAULT 0,
    external_url   TEXT NOT NULL DEFAULT '',
    metadata_id    UUID REFERENCES media_metadata(id) ON DELETE SET NULL,
    raw_payload    JSONB NOT NULL DEFAULT '{}'::jsonb,
    fetched_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (thread_id, media_type, external_id)
);

CREATE INDEX IF NOT EXISTS idx_catalog_thread_items_thread_rank ON catalog_thread_items(thread_id, rank, title);
CREATE INDEX IF NOT EXISTS idx_catalog_thread_items_title ON catalog_thread_items USING GIN (to_tsvector('simple', title));

-- These are intentionally source-backed defaults, not copies of raw provider categories.
-- They stay empty until an operator supplies a Trakt client ID and runs a sync.
INSERT INTO catalog_threads (name, description, media_type, source_provider, source_ref, max_items, is_system, sort_order)
VALUES
    ('Trending Movies', 'Movies currently getting the most attention on Trakt.', 'movie', 'trakt', 'movies/trending', 50, TRUE, 10),
    ('Popular Movies', 'Popular movies on Trakt.', 'movie', 'trakt', 'movies/popular', 50, TRUE, 20),
    ('Anticipated Movies', 'Upcoming movies with strong Trakt anticipation.', 'movie', 'trakt', 'movies/anticipated', 50, TRUE, 30),
    ('Trending Shows', 'Shows currently getting the most attention on Trakt.', 'series', 'trakt', 'shows/trending', 50, TRUE, 40),
    ('Popular Shows', 'Popular shows on Trakt.', 'series', 'trakt', 'shows/popular', 50, TRUE, 50),
    ('Anticipated Shows', 'Upcoming shows with strong Trakt anticipation.', 'series', 'trakt', 'shows/anticipated', 50, TRUE, 60)
ON CONFLICT (source_provider, source_ref) DO NOTHING;
