-- StreamForge Migration 0007: Multi-EPG Fallback per Channel & Smart Gap-Filling
ALTER TABLE layout_channels
    ADD COLUMN IF NOT EXISTS fallback_epg_channel_id UUID REFERENCES epg_channels(id) ON DELETE SET NULL;

ALTER TABLE layouts
    ADD COLUMN IF NOT EXISTS fill_epg_gaps BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS gap_filler_title TEXT NOT NULL DEFAULT 'Programming Info Unavailable';
