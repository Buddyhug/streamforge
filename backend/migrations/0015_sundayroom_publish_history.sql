-- Keep an immutable acknowledgement trail for operator review and rollback decisions.
CREATE TABLE IF NOT EXISTS sundayroom_publish_history (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    destination_id    UUID NOT NULL REFERENCES sundayroom_destinations(id) ON DELETE CASCADE,
    revision          TEXT NOT NULL,
    idempotency_key   TEXT NOT NULL,
    status            TEXT NOT NULL,
    message           TEXT NOT NULL DEFAULT '',
    channel_count     INTEGER NOT NULL DEFAULT 0,
    published_at      TIMESTAMPTZ NOT NULL,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT sundayroom_publish_history_status_valid CHECK (
        status IN ('accepted', 'rejected', 'superseded')
    ),
    CONSTRAINT sundayroom_publish_history_channel_count_valid CHECK (channel_count >= 0)
);

CREATE INDEX IF NOT EXISTS idx_sundayroom_publish_history_destination_created
    ON sundayroom_publish_history (destination_id, created_at DESC);
