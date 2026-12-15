-- Migration 0012: Index epg_programmes(stop_time) for fast daily expired programme retention pruning

CREATE INDEX IF NOT EXISTS idx_epg_programmes_stop_time ON epg_programmes(stop_time);
