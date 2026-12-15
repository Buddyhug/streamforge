-- SundayRoom destinations store only encrypted credentials; publishing state is
-- retained to make retries and operator acknowledgement visible.
CREATE TABLE IF NOT EXISTS sundayroom_destinations (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name                TEXT NOT NULL UNIQUE,
    endpoint            TEXT NOT NULL,
    credential_enc      TEXT NOT NULL DEFAULT '',
    last_revision       TEXT,
    last_status         TEXT,
    last_message        TEXT,
    last_published_at   TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT sundayroom_destinations_endpoint_https CHECK (endpoint LIKE 'https://%'),
    CONSTRAINT sundayroom_destinations_status_valid CHECK (
        last_status IS NULL OR last_status IN ('accepted', 'rejected', 'superseded')
    )
);

CREATE INDEX IF NOT EXISTS idx_sundayroom_destinations_updated
    ON sundayroom_destinations (updated_at DESC);
