-- Migration 0011: Content Metadata Hub (TMDB, IMDb Official Ratings Dataset, OMDb, TVMaze, iTunes)

CREATE TABLE IF NOT EXISTS metadata_settings (
    id                       INT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    tmdb_api_key_enc         BYTEA,
    omdb_api_key_enc         BYTEA,
    enable_imdb_dataset      BOOLEAN NOT NULL DEFAULT TRUE,
    enable_xc_enrichment     BOOLEAN NOT NULL DEFAULT TRUE,
    enable_epg_enrichment    BOOLEAN NOT NULL DEFAULT TRUE,
    enable_subtitle_id_match BOOLEAN NOT NULL DEFAULT TRUE,
    enable_smart_collections BOOLEAN NOT NULL DEFAULT TRUE,
    min_imdb_rating          DOUBLE PRECISION NOT NULL DEFAULT 0.0,
    imdb_dataset_synced_at   TIMESTAMPTZ,
    imdb_dataset_rows        BIGINT NOT NULL DEFAULT 0,
    updated_at               TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO metadata_settings (id) VALUES (1) ON CONFLICT (id) DO NOTHING;

-- Official IMDb public ratings dataset (title.ratings.tsv.gz) — zero API key, zero rate limits
CREATE TABLE IF NOT EXISTS imdb_ratings (
    tconst         TEXT PRIMARY KEY,
    average_rating DOUBLE PRECISION NOT NULL,
    num_votes      INT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_imdb_ratings_score ON imdb_ratings(average_rating DESC, num_votes DESC);

-- Unified cached metadata for Movies & Series (used by XC VOD/Series, Live EPG, and Subtitles Studio)
CREATE TABLE IF NOT EXISTS media_metadata (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    media_type       TEXT NOT NULL CHECK (media_type IN ('movie', 'series')),
    normalized_title TEXT NOT NULL,
    release_year     INT NOT NULL DEFAULT 0,
    imdb_id          TEXT,
    tmdb_id          INT,
    title            TEXT NOT NULL,
    overview         TEXT,
    poster_url       TEXT,
    backdrop_url     TEXT,
    trailer_url      TEXT,
    genres           TEXT[] NOT NULL DEFAULT '{}',
    cast_names       TEXT[] NOT NULL DEFAULT '{}',
    director         TEXT,
    runtime_mins     INT,
    content_rating   TEXT,
    imdb_rating      DOUBLE PRECISION,
    imdb_votes       INT,
    tmdb_rating      DOUBLE PRECISION,
    rotten_tomatoes  TEXT,
    metacritic       TEXT,
    source_provider  TEXT NOT NULL DEFAULT 'unknown',
    fetched_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (media_type, normalized_title, release_year)
);

CREATE INDEX IF NOT EXISTS idx_media_metadata_imdb_id ON media_metadata(imdb_id) WHERE imdb_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_media_metadata_norm_trgm ON media_metadata USING GIN (normalized_title gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_media_metadata_rating ON media_metadata(media_type, imdb_rating DESC NULLS LAST);
