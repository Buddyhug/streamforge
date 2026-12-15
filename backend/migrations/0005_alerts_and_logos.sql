-- StreamForge Migration 0005: Discord / Telegram / Webhook Alerts
CREATE TABLE IF NOT EXISTS notification_webhooks (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name                TEXT NOT NULL,
    provider            TEXT NOT NULL CHECK (provider IN ('discord', 'telegram', 'webhook')),
    webhook_url_enc     BYTEA NOT NULL,          -- Discord webhook URL, Telegram Bot Token, or generic webhook URL (AES-256-GCM)
    telegram_chat_id    TEXT,                    -- Required only when provider = 'telegram'
    events              TEXT[] NOT NULL DEFAULT ARRAY['sync_failed', 'health_offline', 'cloud_pushed'],
    is_enabled          BOOLEAN NOT NULL DEFAULT TRUE,
    last_sent_at        TIMESTAMPTZ,
    last_error          TEXT,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
