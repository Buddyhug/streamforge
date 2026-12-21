export interface UserInfo {
  id: string;
  username: string;
  role: 'admin' | 'user';
  xc_username?: string;
  xc_password?: string;
}

export interface SundayRoomDestination {
  id: string;
  name: string;
  endpoint: string;
  last_revision?: string;
  last_status?: 'accepted' | 'rejected' | 'superseded';
  last_message?: string;
  last_published_at?: string;
}

export interface SundayRoomManifest {
  version: string;
  revision: string;
  published_at: string;
  idempotency_key: string;
  channels: Array<{
    channel_id: string;
    name: string;
    logo?: string;
    position: number;
    programs: Array<{
      program_id: string;
      title: string;
      description?: string;
      starts_at: string;
      ends_at: string;
      playback_url?: string;
      artwork?: string;
      subtitles?: string[];
    }>;
  }>;
}

export interface SundayRoomAcknowledgement {
  revision: string;
  status: 'accepted' | 'rejected' | 'superseded';
  message?: string;
  idempotency_key: string;
  channel_count?: number;
}

export interface SundayRoomPublishHistory {
  id: string;
  revision: string;
  idempotency_key: string;
  status: 'accepted' | 'rejected' | 'superseded';
  message?: string;
  channel_count: number;
  published_at: string;
  created_at: string;
}

export interface SundayRoomGuideChannel {
  id: string;
  custom_name: string;
  logo_url: string;
  epg_xmltv_id?: string | null;
  programmes: Array<{
    id: number;
    start_time: string;
    stop_time: string;
    title: string;
    display_title: string;
    description?: string;
    icon_url?: string;
  }>;
}

export interface LoginResponse {
  token: string;
  expires_at: string;
  user: UserInfo;
}

export interface Source {
  id: string;
  name: string;
  source_type: 'm3u_url' | 'm3u_file' | 'xc_api';
  user_agent: string;
  sync_interval_mins: number;
  last_synced_at: string | null;
  last_sync_status: string | null;
  last_sync_error: string | null;
  category_count: number;
  channel_count: number;
  created_at: string;
}

export interface ProviderCategory {
  id: string;
  external_id: string;
  name: string;
  category_type: string;
  is_active: boolean;
  channel_count: number;
}

export interface ProviderChannel {
  id: string;
  category_id: string | null;
  category_name: string;
  external_id: string;
  raw_name: string;
  normalized_name: string;
  tvg_id: string | null;
  tvg_logo: string | null;
  is_active: boolean;
}

export interface EPGSource {
  id: string;
  name: string;
  epg_type: 'xmltv_url' | 'curated_api';
  priority: number;
  is_enabled: boolean;
  last_synced_at: string | null;
  last_sync_status: string | null;
  channel_count: number;
  programme_count: number;
  created_at: string;
}

export interface EPGChannel {
  id: string;
  epg_source_id: string;
  epg_source_name: string;
  epg_type?: 'xmltv_url' | 'curated_api';
  xmltv_id: string;
  display_name: string;
  country_code: string | null;
  icon_url: string | null;
}

export interface EPGCountry {
  code: string;
  count: number;
}

export interface EPGFormatConfig {
  two_line_title: boolean;
  title_template: string;
  second_line_template: string;
  prepend_live_tag: boolean;
  prepend_new_tag: boolean;
}

export interface FormatRule {
  type: 'replace' | 'regex_replace' | 'strip_prefix' | 'strip_suffix' | 'strip_tags' | 'trim' | 'case';
  find?: string;
  replacement?: string;
  case_mode?: 'title' | 'upper' | 'lower';
}

export interface Layout {
  id: string;
  name: string;
  description: string | null;
  epg_days_past: number;
  epg_days_future: number;
  epg_format_config: EPGFormatConfig;
  fill_epg_gaps?: boolean;
  gap_filler_title?: string;
  channel_count: number;
  group_count: number;
  created_at: string;
  updated_at: string;
}

export interface LayoutGroup {
  id: string;
  layout_id: string;
  name: string;
  sort_order: number;
  is_hidden: boolean;
  starting_number: number | null;
  auto_sync_enabled: boolean;
  linked_category_ids: string[];
  sync_include_regex: string | null;
  sync_exclude_regex: string | null;
  default_format_rules: FormatRule[];
  channel_count: number;
  exclusion_count: number;
  created_at: string;
}

export interface LayoutChannel {
  id: string;
  layout_id: string;
  layout_group_id: string;
  group_name: string;
  provider_channel_id: string;
  source_id: string;
  source_name: string;
  xc_stream_id: number;
  custom_name: string;
  provider_raw_name: string;
  provider_active: boolean;
  channel_number: number | null;
  sort_order: number;
  is_hidden: boolean;
  custom_logo_url: string | null;
  provider_logo_url: string | null;
  epg_channel_id: string | null;
  epg_xmltv_id: string | null;
  epg_display_name: string | null;
  fallback_epg_channel_id?: string | null;
  fallback_epg_xmltv_id?: string | null;
  aed_profile_id: string | null;
  aed_profile_name: string | null;
  epg_mapping_locked: boolean;
  epg_time_offset_min: number;
  backup_channel_ids: string[];
  health_status?: 'unknown' | 'online' | 'degraded' | 'offline';
  health_latency_ms?: number | null;
  health_resolution?: string | null;
}

export interface BulkEditRequest {
  dry_run: boolean;
  channel_ids?: string[];
  group_id?: string | null;
  format_rules?: FormatRule[];
  set_hidden?: boolean | null;
  auto_renumber?: boolean;
  start_number?: number;
  number_step?: number;
  set_epg_channel_id?: string | null;
  set_epg_offset_min?: number | null;
}

export interface BulkEditDiffItem {
  channel_id: string;
  old_name: string;
  new_name: string;
  old_number: number | null;
  new_number: number | null;
  old_hidden: boolean;
  new_hidden: boolean;
  changed: boolean;
}

export interface BulkEditResult {
  dry_run: boolean;
  total_scanned: number;
  total_changed: number;
  preview: BulkEditDiffItem[];
}

export interface AutoSyncStats {
  groups_processed: number;
  channels_added: number;
  channels_skipped: number;
}

export interface AutoMapStats {
  matched_exact_id: number;
  matched_normalized: number;
  matched_fuzzy: number;
  skipped_locked: number;
  unmatched: number;
}

export interface SourceSyncStats {
  categories_upserted: number;
  channels_upserted: number;
  channels_deactivated: number;
  duration_ms: number;
}

export interface EPGSyncStats {
  countries_synced?: number;
  channels_upserted: number;
  programmes_inserted: number;
  duration_ms: number;
}

export interface UserLayoutAssignment {
  id: string;
  user_id: string;
  layout_id: string;
  layout_name: string;
  is_primary_xc: boolean;
  vod_source_id: string | null;
  allowed_vod_cats: string[] | null;
  allowed_series_cats: string[] | null;
  proxy_streams: boolean;
}

export interface UserSourceCredential {
  id: string;
  user_id: string;
  source_id: string;
  source_name: string;
  username: string;
  has_password: boolean;
}

export interface ManagedUser {
  id: string;
  username: string;
  email: string | null;
  role: 'admin' | 'user';
  is_active: boolean;
  xc_username: string;
  xc_password: string;
  max_connections: number;
  expires_at: string | null;
  layouts: UserLayoutAssignment[];
  credentials: UserSourceCredential[];
  created_at: string;
}

export interface CloudSyncTarget {
  id: string;
  layout_id: string;
  layout_name: string;
  user_id: string | null;
  username: string | null;
  provider: 'dropbox' | 'google_drive';
  remote_folder_path: string;
  m3u_filename: string;
  epg_filename: string;
  m3u_public_url: string | null;
  epg_public_url: string | null;
  cron_schedule: string;
  is_enabled: boolean;
  last_synced_at: string | null;
  last_sync_status: string | null;
  last_sync_error: string | null;
  created_at: string;
}

export interface SyncJob {
  id: string;
  job_type: 'source_sync' | 'epg_sync' | 'aed_run' | 'cloud_push';
  target_id: string;
  status: 'queued' | 'running' | 'completed' | 'failed';
  stats: Record<string, unknown>;
  error_message: string | null;
  started_at: string | null;
  finished_at: string | null;
  created_at: string;
}

export interface AEDProfile {
  id: string;
  name: string;
  mode: 'regex_only' | 'sports_matcher' | 'static_block' | 'ai_parser';
  channel_name_regex: string | null;
  sports_league_id: string | null;
  default_duration_m: number;
  timezone: string;
  title_template: string;
  desc_template: string;
  fallback_title: string;
  fallback_desc: string;
  created_at: string;
}

export interface AEDSyntheticProgramme {
  start_time: string;
  stop_time: string;
  title: string;
  description: string;
  category: string;
  is_live: boolean;
  is_fallback: boolean;
}

export interface AEDTestResult {
  channel_name: string;
  matched_captures: Record<string, string>;
  matched_sport?: {
    league: string;
    home_team: string;
    away_team: string;
    title: string;
    start_time: string;
    venue: string;
    description: string;
  };
  match_score?: number;
  programmes: AEDSyntheticProgramme[];
  xmltv_preview: string;
}

export interface AEDSyncStats {
  channels_processed: number;
  programmes_created: number;
  sports_matched: number;
}

export interface AISettings {
  provider: 'gemini' | 'openai_compat' | 'ollama';
  model: string;
  base_url: string;
  has_api_key: boolean;
  enable_search_grounding: boolean;
  updated_at: string;
}

export interface AIMatchSuggestion {
  layout_channel_id: string;
  channel_name: string;
  provider_raw_name: string;
  group_name: string;
  epg_channel_id: string;
  epg_xmltv_id: string;
  epg_display_name: string;
  epg_country: string | null;
  confidence: number;
  reason: string;
  applied: boolean;
}

export interface AISmartMapResult {
  dry_run: boolean;
  provider: string;
  scanned: number;
  matched: number;
  applied: number;
  suggestions: AIMatchSuggestion[];
  duration_ms: number;
}

export interface AIEnrichSuggestion {
  programme_id: number;
  channel_name: string;
  old_title: string;
  new_title: string;
  old_sub_title: string;
  new_sub_title: string;
  old_description: string;
  new_description: string;
  old_category: string;
  new_category: string;
  applied: boolean;
}

export interface AIEnrichResult {
  dry_run: boolean;
  provider: string;
  scanned: number;
  enriched: number;
  applied: number;
  suggestions: AIEnrichSuggestion[];
  duration_ms: number;
}

export interface ChannelPreviewResponse {
  channel_name: string;
  stream_url: string;
  is_hls: boolean;
  is_catchup?: boolean;
  start_time?: string;
  duration_min?: number;
}

export interface HealthCheckItem {
  layout_channel_id: string;
  provider_channel_id: string;
  custom_name: string;
  status: 'online' | 'degraded' | 'offline';
  http_code: number;
  latency_ms: number;
  resolution: string;
  auto_hidden: boolean;
}

export interface HealthCheckResult {
  checked: number;
  online: number;
  degraded: number;
  offline: number;
  auto_hidden: number;
  results: HealthCheckItem[];
}

export interface GuideProgramme {
  id: number;
  start_time: string;
  stop_time: string;
  title: string;
  display_title: string;
  second_line?: string;
  sub_title?: string;
  description?: string;
  category?: string;
  episode_num?: string;
  icon_url?: string;
  rating?: string;
  is_live: boolean;
  is_new: boolean;
  is_aed_generated: boolean;
  is_fallback?: boolean;
  is_gap_filler?: boolean;
}

export interface GuideChannel {
  id: string;
  group_id: string;
  group_name: string;
  custom_name: string;
  channel_number: number | null;
  logo_url: string;
  epg_channel_id: string | null;
  epg_xmltv_id: string | null;
  fallback_epg_channel_id?: string | null;
  epg_time_offset_min: number;
  aed_profile_name: string | null;
  health_status: 'unknown' | 'online' | 'degraded' | 'offline';
  health_resolution: string | null;
  catchup_enabled: boolean;
  catchup_days: number;
  catchup_type?: string;
  programmes: GuideProgramme[];
}

export interface LayoutGuideResponse {
  layout_id: string;
  layout_name: string;
  now: string;
  window_start: string;
  window_end: string;
  hours: number;
  offset_hours?: number;
  epg_format_config: EPGFormatConfig;
  groups: Array<{ id: string; name: string }>;
  channels: GuideChannel[];
  page: number;
  has_more: boolean;
}

export interface ActiveXCConnection {
  user_id: string;
  username: string;
  xc_username: string;
  active_connections: number;
  max_connections: number;
}

export interface DashboardResponse {
  server_time: string;
  metrics: {
    sources: number;
    active_channels: number;
    online_channels: number;
    degraded_channels: number;
    offline_channels: number;
    epg_sources: number;
    epg_channels: number;
    upcoming_programmes: number;
    layouts: number;
    layout_channels: number;
    mapped_channels: number;
    active_users: number;
    cloud_sync_targets: number;
    aed_profiles: number;
    active_xc_connections: number;
  };
  active_connections: ActiveXCConnection[];
  recent_jobs: SyncJob[];
  ai_settings: AISettings | null;
}

export interface ReadinessResponse {
  status: 'ready' | 'not_ready';
  dependencies: {
    database: 'ok' | 'unavailable';
    redis: 'ok' | 'unavailable' | 'not_configured';
  };
  time: string;
}

export interface AlertWebhook {
  id: string;
  name: string;
  provider: 'discord' | 'telegram' | 'webhook';
  telegram_chat_id: string | null;
  events: string[];
  is_enabled: boolean;
  last_sent_at: string | null;
  last_error: string | null;
  created_at: string;
}

export interface LogoCatalogEntry {
  id: string;
  name: string;
  category: string;
  country: string;
  url: string;
}

export interface CustomLogoPack {
  id: string;
  name: string;
  source_url: string | null;
  logo_count: number;
  last_imported_at: string;
  created_at: string;
}

export interface FailoverBackupCandidate {
  provider_channel_id: string;
  raw_name: string;
  source_name: string;
  health_status: string;
  latency_ms?: number | null;
  match_reason: 'exact_tvg_id' | 'normalized_name';
}

export interface FailoverMatch {
  layout_channel_id: string;
  channel_name: string;
  primary_source: string;
  existing_count: number;
  backups: FailoverBackupCandidate[];
  applied: boolean;
}

export interface AutoFailoverResult {
  dry_run: boolean;
  scanned: number;
  linked: number;
  total_backups_attached: number;
  matches: FailoverMatch[];
}

export interface StudioBackupFile {
  filename: string;
  size_bytes: number;
  created_at: string;
}

export interface StudioBackupSummary {
  layouts_count: number;
  aed_count: number;
  logo_packs_count: number;
  channels_count: number;
}

export interface LanguageOption {
  code: string;
  name: string;
  countries: string[];
}

export interface EPGPreset {
  id: string;
  name: string;
  region: string;
  country_code: string;
  language: string;
  language_name: string;
  description: string;
  url: string;
  already_added: boolean;
}

export interface EPGSuggestion {
  epg_channel_id: string;
  xmltv_id: string;
  display_name: string;
  epg_source_name: string;
  country_code: string | null;
  score: number;
  upcoming_count: number;
}

export interface EPGHealthChannel {
  layout_channel_id: string;
  custom_name: string;
  group_name: string;
  channel_number: number | null;
  epg_channel_id: string | null;
  epg_xmltv_id: string | null;
  fallback_epg_channel_id: string | null;
  fallback_epg_xmltv_id: string | null;
  aed_profile_name: string | null;
  status: 'healthy' | 'expiring' | 'empty' | 'unmapped';
  upcoming_count: number;
  hours_remaining: number;
  suggestions: EPGSuggestion[];
}

export interface EPGHealthReport {
  summary: {
    total: number;
    healthy: number;
    expiring: number;
    empty: number;
    unmapped: number;
  };
  channels: EPGHealthChannel[];
}

export interface GuideSearchHit {
  programme_id: number;
  layout_channel_id: string;
  channel_name: string;
  channel_number: number | null;
  channel_logo: string;
  group_name: string;
  title: string;
  sub_title?: string;
  description?: string;
  category?: string;
  episode_num?: string;
  icon_url?: string;
  start_time: string;
  stop_time: string;
  is_live: boolean;
  is_new: boolean;
  on_now: boolean;
}

export interface SubtitleSettings {
  provider: 'opensubtitles' | 'subdl';
  has_api_key: boolean;
  default_languages: string[];
  auto_inject_hls: boolean;
  updated_at: string;
}

export interface SubtitleTrack {
  id: string;
  source_id?: string | null;
  media_type: 'movie' | 'episode' | 'live';
  external_media_id: string;
  media_title: string;
  season_num?: number | null;
  episode_num?: number | null;
  language: string;
  language_name: string;
  provider: 'opensubtitles' | 'subdl' | 'upload' | 'ai_translated';
  cue_count: number;
  vtt_url: string;
  srt_url: string;
  hls_url: string;
  created_at: string;
}

export interface SubtitleSearchHit {
  provider: 'opensubtitles' | 'subdl';
  file_id: string;
  download_url?: string;
  release_name: string;
  language: string;
  language_name: string;
  download_count: number;
  rating: number;
  hearing_impaired: boolean;
  fps?: number;
}

export interface VODMovieItem {
  stream_id: string;
  name: string;
  category_id: string;
  stream_icon: string;
  rating: string;
  container_extension: string;
  parsed: {
    title: string;
    year?: number;
    season?: number;
    episode?: number;
  };
  subtitles: SubtitleTrack[];
}

export interface QualityCandidate {
  layout_channel_id: string;
  provider_channel_id: string;
  custom_name: string;
  source_name: string;
  group_name: string;
  status: 'online' | 'degraded' | 'unknown' | 'offline';
  resolution: string;
  height_px: number;
  bitrate_kbps: number;
  fps: number;
  latency_ms: number;
  quality_score: number;
  outcome: 'keep' | 'backup_and_hide' | 'backup_and_delete' | 'hide' | 'delete';
}

export interface QualityCluster {
  cluster_key: string;
  winner: QualityCandidate;
  demoted: QualityCandidate[];
}

export interface QualityDeduplicateResult {
  dry_run: boolean;
  probed_streams: number;
  duplicate_clusters: number;
  duplicates_affected: number;
  backups_demoted: number;
  offline_singles_hidden: number;
  clusters: QualityCluster[];
}

export interface MetadataSettings {
  has_tmdb_key: boolean;
  has_omdb_key: boolean;
  enable_imdb_dataset: boolean;
  enable_xc_enrichment: boolean;
  enable_epg_enrichment: boolean;
  enable_subtitle_id_match: boolean;
  enable_smart_collections: boolean;
  min_imdb_rating: number;
  imdb_dataset_synced_at?: string;
  imdb_dataset_rows: number;
  cached_metadata_count: number;
  updated_at: string;
}

export interface MediaMetadataItem {
  id: string;
  media_type: 'movie' | 'series';
  normalized_title: string;
  release_year: number;
  imdb_id?: string;
  tmdb_id?: number;
  title: string;
  overview?: string;
  poster_url?: string;
  backdrop_url?: string;
  trailer_url?: string;
  genres: string[];
  cast_names: string[];
  director?: string;
  runtime_mins?: number;
  content_rating?: string;
  imdb_rating?: number;
  imdb_votes?: number;
  tmdb_rating?: number;
  rotten_tomatoes?: string;
  metacritic?: string;
  source_provider: string;
  fetched_at: string;
  from_cache?: boolean;
}

export interface IMDbSyncStats {
  rows_scanned: number;
  rows_imported: number;
  metadata_backfilled: number;
  min_votes_filter: number;
  duration_ms: number;
}

export interface CatalogSettings {
  has_trakt_client_id: boolean;
  has_trakt_access_token: boolean;
  updated_at: string;
}

export interface CatalogThread {
  id: string;
  name: string;
  description: string;
  media_type: 'movie' | 'series' | 'mixed';
  source_provider: 'trakt' | 'chilllink';
  source_ref: string;
  max_items: number;
  is_system: boolean;
  is_enabled: boolean;
  sort_order: number;
  item_count: number;
  last_synced_at?: string;
  last_sync_status?: string;
  last_sync_error?: string;
  updated_at: string;
}

export interface CatalogThreadItem {
  id: string;
  thread_id: string;
  media_type: 'movie' | 'series';
  external_id: string;
  title: string;
  release_year: number;
  overview?: string;
  poster_url?: string;
  backdrop_url?: string;
  rating?: number;
  rank: number;
  external_url?: string;
  metadata_id?: string;
  fetched_at: string;
}

export interface CatalogSyncResult {
  thread_id: string;
  items_fetched: number;
  synced_at: string;
}

export interface CatalogMatch {
  id: string;
  catalog_item_id: string;
  source_id: string;
  source_item_id: string;
  media_type: 'movie' | 'series';
  upstream_id: string;
  catalog_title: string;
  source_title: string;
  release_year: number;
  poster_url?: string;
  match_method: 'imdb_id' | 'tmdb_id' | 'exact_title_year' | 'fuzzy_title';
  match_score: number;
  is_approved: boolean;
  updated_at: string;
}

export interface CatalogMatchResult {
  thread_id: string;
  source_id: string;
  source_items: number;
  catalog_items: number;
  matched: number;
  approved: number;
  needs_review: number;
  unmatched: number;
  matched_at: string;
}

export interface CatalogPlaybackItem {
  catalog_item_id: string;
  media_type: 'movie' | 'series';
  upstream_id: string;
  title: string;
  release_year: number;
  overview?: string;
  poster_url?: string;
  match_method: CatalogMatch['match_method'];
  match_score: number;
}

export interface RegionOption {
  id: string;
  name: string;
  kind: 'region' | 'state';
  states: string[];
  description: string;
  sports_hint?: string;
  include_regex: string;
  sports_regex?: string;
}

export interface RegionalGroupResult {
  dry_run: boolean;
  group_name: string;
  states: string[];
  include_regex: string;
  linked_categories: string[];
  local_channels_found?: number;
  regional_sports_found?: number;
  total_channels_found?: number;
  local_channels_added?: number;
  regional_sports_added?: number;
  total_channels_added?: number;
  epg_newly_mapped?: number;
  sample: Array<{
    id: string;
    raw_name: string;
    category: string;
    kind: 'local' | 'regional_sports';
  }>;
}

export interface SharedTunerStreamInfo {
  stream_key: string;
  channel_name: string;
  viewers: number;
  bytes_relayed: number;
  started_at: string;
}

export interface SharedTunerSnapshot {
  active_tuners: number;
  total_viewers: number;
  connections_saved: number;
  streams: SharedTunerStreamInfo[];
}

export interface TVSetupInfo {
  public_base_url: string;
  detected_lan_ips: string[];
  xc_server_url: string;
  xc_username: string;
  xc_password: string;
  m3u_url: string;
  xmltv_url: string;
  assigned_layout_name: string;
  proxy_streams: boolean;
  shared_tuner: SharedTunerSnapshot;
  cloudflare_tunnel_configured: boolean;
}

export interface WatchCatalog {
  layouts: Array<{ id: string; name: string; channel_count: number }>;
  vod_sources: Array<{ id: string; name: string }>;
  catalog_threads: CatalogThread[];
}

export interface WatchSeriesItem {
  series_id: string;
  name: string;
  category_id: string;
  cover: string;
  plot?: string;
  genre?: string;
  rating?: string;
  year?: string;
  imdb_rating?: number;
}

export interface WatchEpisode {
  id: string;
  episode_num: number;
  season: number;
  title: string;
  container_extension: string;
  duration?: string;
  plot?: string;
}

export interface WatchSeason {
  season_num: number;
  episodes: WatchEpisode[];
}
