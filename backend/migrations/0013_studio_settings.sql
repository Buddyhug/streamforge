-- Migration 0013: Studio runtime settings (live PUBLIC_BASE_URL override for TV Setup & QR codes)

CREATE TABLE IF NOT EXISTS studio_settings (
    id              INT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    public_base_url TEXT NOT NULL DEFAULT '',
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO studio_settings (id, public_base_url) VALUES (1, '') ON CONFLICT (id) DO NOTHING;
