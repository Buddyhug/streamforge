-- Migration 0017: bridge curated catalog items to playable XC source IDs.
-- This deliberately stores stable metadata and upstream IDs only; credentials and
-- stream URLs remain owned by the existing source/playback paths.

CREATE TABLE IF NOT EXISTS catalog_source_items (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    source_id        UUID NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    media_type       TEXT NOT NULL CHECK (media_type IN ('movie', 'series')),
    upstream_id      TEXT NOT NULL,
    category_id      TEXT NOT NULL DEFAULT '',
    title            TEXT NOT NULL,
    normalized_title TEXT NOT NULL,
    release_year     INT NOT NULL DEFAULT 0,
    imdb_id          TEXT NOT NULL DEFAULT '',
    tmdb_id          INT NOT NULL DEFAULT 0,
    poster_url       TEXT NOT NULL DEFAULT '',
    overview         TEXT NOT NULL DEFAULT '',
    fetched_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (source_id, media_type, upstream_id)
);

CREATE INDEX IF NOT EXISTS idx_catalog_source_items_lookup
    ON catalog_source_items(source_id, media_type, normalized_title, release_year);
CREATE INDEX IF NOT EXISTS idx_catalog_source_items_imdb
    ON catalog_source_items(source_id, media_type, imdb_id)
    WHERE imdb_id <> '';
CREATE INDEX IF NOT EXISTS idx_catalog_source_items_tmdb
    ON catalog_source_items(source_id, media_type, tmdb_id)
    WHERE tmdb_id <> 0;

CREATE TABLE IF NOT EXISTS catalog_item_matches (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    catalog_item_id  UUID NOT NULL REFERENCES catalog_thread_items(id) ON DELETE CASCADE,
    source_id        UUID NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    source_item_id   UUID NOT NULL REFERENCES catalog_source_items(id) ON DELETE CASCADE,
    match_method     TEXT NOT NULL CHECK (match_method IN ('imdb_id', 'tmdb_id', 'exact_title_year', 'fuzzy_title')),
    match_score      DOUBLE PRECISION NOT NULL DEFAULT 0,
    is_approved      BOOLEAN NOT NULL DEFAULT FALSE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (catalog_item_id, source_id)
);

CREATE INDEX IF NOT EXISTS idx_catalog_item_matches_thread_source
    ON catalog_item_matches(catalog_item_id, source_id, is_approved);
