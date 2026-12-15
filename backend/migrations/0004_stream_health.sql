-- StreamForge Migration 0004: Channel Stream Health Monitoring

ALTER TABLE provider_channels
    ADD COLUMN IF NOT EXISTS health_status     TEXT NOT NULL DEFAULT 'unknown'
        CHECK (health_status IN ('unknown', 'online', 'offline', 'degraded')),
    ADD COLUMN IF NOT EXISTS health_http_code  INT,
    ADD COLUMN IF NOT EXISTS health_latency_ms INT,
    ADD COLUMN IF NOT EXISTS health_resolution TEXT,
    ADD COLUMN IF NOT EXISTS health_checked_at TIMESTAMPTZ;
