-- StreamForge Migration 0009: Subtitles & VOD Studio (OpenSubtitles / SubDL / Upload / AI Translate)
CREATE TABLE IF NOT EXISTS subtitle_settings (
    id                INT PRIMARY KEY CHECK (id = 1),
    provider          TEXT NOT NULL DEFAULT 'opensubtitles' CHECK (provider IN ('opensubtitles', 'subdl')),
    api_key_enc       BYTEA,
    default_languages TEXT[] NOT NULL DEFAULT ARRAY['en'],
    auto_inject_hls   BOOLEAN NOT NULL DEFAULT TRUE,
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO subtitle_settings (id, provider, default_languages, auto_inject_hls)
VALUES (1, 'opensubtitles', ARRAY['en'], TRUE)
ON CONFLICT (id) DO NOTHING;

CREATE TABLE IF NOT EXISTS subtitles (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    source_id         UUID REFERENCES sources(id) ON DELETE CASCADE,
    media_type        TEXT NOT NULL CHECK (media_type IN ('movie', 'episode', 'live')),
    external_media_id TEXT NOT NULL,
    media_title       TEXT NOT NULL,
    season_num        INT,
    episode_num       INT,
    language          TEXT NOT NULL,
    language_name     TEXT NOT NULL,
    provider          TEXT NOT NULL CHECK (provider IN ('opensubtitles', 'subdl', 'upload', 'ai_translated')),
    provider_file_id  TEXT,
    file_path         TEXT NOT NULL,
    srt_path          TEXT NOT NULL,
    cue_count         INT NOT NULL DEFAULT 0,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (media_type, external_media_id, language)
);

CREATE INDEX IF NOT EXISTS idx_subtitles_media ON subtitles(media_type, external_media_id);
CREATE INDEX IF NOT EXISTS idx_subtitles_title ON subtitles(media_title);
