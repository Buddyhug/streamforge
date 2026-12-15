-- StreamForge Migration 0002: Pluggable AI EPG Settings

CREATE TABLE IF NOT EXISTS ai_settings (
    id                      INT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    provider                TEXT NOT NULL CHECK (provider IN ('gemini', 'openai_compat', 'ollama')) DEFAULT 'gemini',
    model                   TEXT NOT NULL DEFAULT 'gemini-2.5-flash',
    base_url                TEXT NOT NULL DEFAULT '',
    api_key_enc             BYTEA,
    enable_search_grounding BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO ai_settings (id, provider, model)
VALUES (1, 'gemini', 'gemini-2.5-flash')
ON CONFLICT (id) DO NOTHING;
