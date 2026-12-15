-- StreamForge Migration 0010: Stream Bitrate & FPS Quality Telemetry
ALTER TABLE provider_channels
    ADD COLUMN IF NOT EXISTS health_bitrate_kbps INT,
    ADD COLUMN IF NOT EXISTS health_fps          REAL;
