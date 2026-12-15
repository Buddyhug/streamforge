-- StreamForge Migration 0008: Language metadata & indexing for EPG and IPTV channels
ALTER TABLE epg_channels
    ADD COLUMN IF NOT EXISTS language TEXT;

ALTER TABLE provider_channels
    ADD COLUMN IF NOT EXISTS language TEXT;

CREATE INDEX IF NOT EXISTS idx_epg_channels_language ON epg_channels(language);
CREATE INDEX IF NOT EXISTS idx_provider_channels_language ON provider_channels(language);

-- Backfill language from country_code / xmltv_id suffix on existing EPG channels
UPDATE epg_channels
SET language = CASE
    WHEN UPPER(COALESCE(country_code, '')) IN ('US', 'UK', 'GB', 'CA', 'AU', 'NZ', 'IE')
         OR LOWER(xmltv_id) ~ '\.(us|uk|gb|ca|au|nz|ie)([0-9]*)$' THEN 'en'
    WHEN UPPER(COALESCE(country_code, '')) IN ('ES', 'MX', 'AR', 'CO', 'CL', 'PE', 'VE', 'LATAM')
         OR LOWER(xmltv_id) ~ '\.(es|mx|ar|co|cl|pe)([0-9]*)$' THEN 'es'
    WHEN UPPER(COALESCE(country_code, '')) IN ('FR', 'QC')
         OR LOWER(xmltv_id) ~ '\.(fr|qc)([0-9]*)$' THEN 'fr'
    WHEN UPPER(COALESCE(country_code, '')) IN ('DE', 'AT')
         OR LOWER(xmltv_id) ~ '\.(de|at)([0-9]*)$' THEN 'de'
    WHEN UPPER(COALESCE(country_code, '')) = 'IT'
         OR LOWER(xmltv_id) ~ '\.it([0-9]*)$' THEN 'it'
    WHEN UPPER(COALESCE(country_code, '')) IN ('PT', 'BR')
         OR LOWER(xmltv_id) ~ '\.(pt|br)([0-9]*)$' THEN 'pt'
    WHEN UPPER(COALESCE(country_code, '')) IN ('AE', 'SA', 'EG', 'QA', 'LB', 'MA')
         OR LOWER(xmltv_id) ~ '\.(ae|sa|eg|qa)([0-9]*)$' THEN 'ar'
    WHEN UPPER(COALESCE(country_code, '')) = 'TR'
         OR LOWER(xmltv_id) ~ '\.tr([0-9]*)$' THEN 'tr'
    WHEN UPPER(COALESCE(country_code, '')) IN ('IN', 'PK')
         OR LOWER(xmltv_id) ~ '\.(in|pk)([0-9]*)$' THEN 'hi'
    WHEN UPPER(COALESCE(country_code, '')) = 'NL'
         OR LOWER(xmltv_id) ~ '\.nl([0-9]*)$' THEN 'nl'
    ELSE language
END
WHERE language IS NULL;
