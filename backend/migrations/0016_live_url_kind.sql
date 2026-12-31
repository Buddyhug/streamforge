-- Distinguish server-built paths from fixed provider URLs without inspecting
-- encrypted data in SQL. Older rows remain fixed until the next source sync.
ALTER TABLE provider_channels
    ADD COLUMN live_url_kind TEXT NOT NULL DEFAULT 'unknown'
    CHECK (live_url_kind IN ('unknown', 'xc', 'ts', 'm3u8'));
