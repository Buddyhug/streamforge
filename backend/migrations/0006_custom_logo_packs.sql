-- StreamForge Migration 0006: Custom Logo Pack Importer
CREATE TABLE IF NOT EXISTS custom_logo_packs (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name             TEXT NOT NULL,
    source_url       TEXT,
    logo_count       INT NOT NULL DEFAULT 0,
    last_imported_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS custom_logos (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    pack_id         UUID NOT NULL REFERENCES custom_logo_packs(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    normalized_name TEXT NOT NULL,
    category        TEXT NOT NULL DEFAULT 'Custom',
    country         TEXT NOT NULL DEFAULT 'INTL',
    logo_url        TEXT NOT NULL,
    aliases         TEXT[] NOT NULL DEFAULT '{}',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_custom_logos_pack ON custom_logos(pack_id);
CREATE INDEX IF NOT EXISTS idx_custom_logos_norm ON custom_logos(normalized_name);
