-- StreamForge Migration 0003: Enable Zero-Regex AI PPV/Sports Parser mode in aed_profiles

ALTER TABLE aed_profiles DROP CONSTRAINT IF EXISTS aed_profiles_mode_check;
ALTER TABLE aed_profiles
    ADD CONSTRAINT aed_profiles_mode_check
    CHECK (mode IN ('regex_only', 'sports_matcher', 'static_block', 'ai_parser'));
