import type {
  AEDProfile,
  AEDSyncStats,
  AEDTestResult,
  AIEnrichResult,
  AISettings,
  AISmartMapResult,
  AlertWebhook,
  AutoFailoverResult,
  AutoMapStats,
  AutoSyncStats,
  BulkEditRequest,
  BulkEditResult,
  ChannelPreviewResponse,
  CloudSyncTarget,
  CatalogMatch,
  CatalogMatchResult,
  CatalogPlaybackItem,
  CatalogSettings,
  CatalogSyncResult,
  CatalogThread,
  CatalogThreadItem,
  CustomLogoPack,
  DashboardResponse,
  EPGChannel,
  EPGCountry,
  EPGFormatConfig,
  EPGHealthReport,
  EPGPreset,
  EPGSource,
  EPGSyncStats,
  FormatRule,
  GuideSearchHit,
  HealthCheckResult,
  IMDbSyncStats,
  LanguageOption,
  Layout,
  LayoutChannel,
  LayoutGroup,
  LayoutGuideResponse,
  LoginResponse,
  LogoCatalogEntry,
  ManagedUser,
  MediaMetadataItem,
  MetadataSettings,
  ProviderCategory,
  ProviderChannel,
  QualityDeduplicateResult,
  ReadinessResponse,
  RegionOption,
  RegionalGroupResult,
  Source,
  SourceSyncStats,
  StudioBackupFile,
  StudioBackupSummary,
  SubtitleSearchHit,
  SubtitleSettings,
  SubtitleTrack,
  SyncJob,
  TVSetupInfo,
  UserInfo,
  SundayRoomDestination,
  SundayRoomAcknowledgement,
  SundayRoomManifest,
  SundayRoomGuideChannel,
  SundayRoomPublishHistory,
  VODMovieItem,
  WatchCatalog,
  WatchSeason,
  WatchSeriesItem,
} from '../types/api';

const TOKEN_KEY = 'streamforge_jwt';

export function getStoredToken(): string | null {
  return localStorage.getItem(TOKEN_KEY);
}

export function setStoredToken(token: string | null): void {
  if (token) {
    localStorage.setItem(TOKEN_KEY, token);
  } else {
    localStorage.removeItem(TOKEN_KEY);
  }
}

interface ApiErrorPayload {
  error?: {
    code?: string;
    message?: string;
  };
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const token = getStoredToken();
  const headers = new Headers(init.headers);
  if (token) {
    headers.set('Authorization', `Bearer ${token}`);
  }
  if (!(init.body instanceof FormData) && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }

  const res = await fetch(path, { ...init, headers });
  if (res.status === 401) {
    setStoredToken(null);
  }
  if (!res.ok) {
    let msg = `Request failed (${res.status})`;
    try {
      const payload = (await res.json()) as ApiErrorPayload;
      if (payload.error?.message) {
        msg = payload.error.message;
      }
    } catch {
      // ignore non-json error body
    }
    throw new Error(msg);
  }
  return (await res.json()) as T;
}

export const api = {
  // Auth
  login: (username: string, password: string) =>
    request<LoginResponse>('/api/v1/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),
  me: () => request<UserInfo>('/api/v1/auth/me'),
  changePassword: (currentPassword: string, newPassword: string) =>
    request<{ status: string; message: string }>('/api/v1/auth/change-password', {
      method: 'POST',
      body: JSON.stringify({
        current_password: currentPassword,
        new_password: newPassword,
      }),
    }),
  rotateXCPassword: () =>
    request<{ xc_password: string; message: string }>('/api/v1/auth/rotate-xc-password', {
      method: 'POST',
    }),
  getDashboard: () => request<DashboardResponse>('/api/v1/dashboard'),
  getReadiness: async (): Promise<ReadinessResponse> => {
    const res = await fetch('/readyz', { cache: 'no-store' });
    let payload: ReadinessResponse;
    try {
      payload = (await res.json()) as ReadinessResponse;
    } catch {
      throw new Error(`Readiness probe failed (${res.status})`);
    }
    if (!res.ok && payload.status !== 'not_ready') {
      throw new Error(`Readiness probe failed (${res.status})`);
    }
    return payload;
  },
  listLanguages: () => request<{ languages: LanguageOption[] }>('/api/v1/languages'),

  // Logos
  uploadLogo: (file: File) => {
    const fd = new FormData();
    fd.append('file', file);
    return request<{ filename: string; url: string }>('/api/v1/logos/upload', {
      method: 'POST',
      body: fd,
    });
  },
  logoProxyUrl: (remoteUrl: string) =>
    `/api/v1/logos/proxy?url=${encodeURIComponent(remoteUrl)}`,

  // Sources
  listSources: () => request<{ sources: Source[] }>('/api/v1/sources'),
  createSource: (payload: {
    name: string;
    source_type: 'm3u_url' | 'xc_api';
    base_url: string;
    username?: string;
    password?: string;
    user_agent?: string;
    auto_import_epg?: boolean;
  }) =>
    request<{
      id: string;
      name: string;
      source_type: string;
      epg_source_id?: string;
      epg_created?: boolean;
    }>('/api/v1/sources', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  importSourceEPG: (id: string) =>
    request<{
      epg_source_id: string;
      epg_name: string;
      created: boolean;
      sync_queued: boolean;
    }>(`/api/v1/sources/${id}/import-epg`, { method: 'POST' }),
  uploadM3USource: (name: string, file: File) => {
    const fd = new FormData();
    fd.append('name', name);
    fd.append('file', file);
    return request<{ id: string; name: string; stats: SourceSyncStats }>('/api/v1/sources/upload', {
      method: 'POST',
      body: fd,
    });
  },
  deleteSource: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/sources/${id}`, { method: 'DELETE' }),
  syncSource: (id: string) =>
    request<{ status: string; stats: SourceSyncStats; auto_sync?: AutoSyncStats }>(
      `/api/v1/sources/${id}/sync`,
      { method: 'POST' },
    ),
  listSourceCategories: (sourceId: string) =>
    request<{ categories: ProviderCategory[] }>(`/api/v1/sources/${sourceId}/categories`),
  listXCVODSeriesCategories: (sourceId: string) =>
    request<{
      vod_categories: Array<{ category_id: string; category_name: string }>;
      series_categories: Array<{ category_id: string; category_name: string }>;
    }>(`/api/v1/sources/${sourceId}/xc-vod-categories`),
  listSourceChannels: (
    sourceId: string,
    params: { q?: string; category_id?: string; lang?: string; page?: number; limit?: number },
  ) => {
    const sp = new URLSearchParams();
    if (params.q) sp.set('q', params.q);
    if (params.category_id) sp.set('category_id', params.category_id);
    if (params.lang) sp.set('lang', params.lang);
    if (params.page) sp.set('page', String(params.page));
    if (params.limit) sp.set('limit', String(params.limit));
    return request<{ channels: ProviderChannel[]; total: number; page: number; limit: number }>(
      `/api/v1/sources/${sourceId}/channels?${sp.toString()}`,
    );
  },

  // EPG Sources
  listEPGSources: () => request<{ epg_sources: EPGSource[] }>('/api/v1/epg/sources'),
  createEPGSource: (payload: {
    name: string;
    epg_type: 'xmltv_url' | 'curated_api';
    url: string;
    api_key?: string;
    priority?: number;
  }) =>
    request<{ id: string; name: string }>('/api/v1/epg/sources', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  uploadEPGSource: (name: string, file: File) => {
    const fd = new FormData();
    fd.append('name', name);
    fd.append('file', file);
    return request<{ id: string; name: string; stats: EPGSyncStats }>('/api/v1/epg/sources/upload', {
      method: 'POST',
      body: fd,
    });
  },
  deleteEPGSource: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/epg/sources/${id}`, { method: 'DELETE' }),
  syncEPGSource: (id: string) =>
    request<{ status: string; stats: EPGSyncStats }>(`/api/v1/epg/sources/${id}/sync`, {
      method: 'POST',
    }),
  listEPGCountries: () => request<{ countries: EPGCountry[] }>('/api/v1/epg/countries'),
  searchEPGChannels: (params: {
    q?: string;
    country?: string;
    lang?: string;
    sourceId?: string;
    epgType?: string;
  }) => {
    const sp = new URLSearchParams();
    if (params.q) sp.set('q', params.q);
    if (params.country) sp.set('country', params.country);
    if (params.lang) sp.set('lang', params.lang);
    if (params.sourceId) sp.set('source_id', params.sourceId);
    if (params.epgType) sp.set('epg_type', params.epgType);
    sp.set('limit', '150');
    return request<{ channels: EPGChannel[] }>(`/api/v1/epg/channels?${sp.toString()}`);
  },

  // Layouts
  listLayouts: () => request<{ layouts: Layout[] }>('/api/v1/layouts'),
  createLayout: (payload: {
    name: string;
    description?: string;
    epg_days_past?: number;
    epg_days_future?: number;
  }) =>
    request<Layout>('/api/v1/layouts', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateLayout: (
    layoutId: string,
    payload: {
      name?: string;
      epg_days_past?: number;
      epg_days_future?: number;
      epg_format_config?: EPGFormatConfig;
      fill_epg_gaps?: boolean;
      gap_filler_title?: string;
    },
  ) =>
    request<Layout>(`/api/v1/layouts/${layoutId}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),
  deleteLayout: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/layouts/${id}`, { method: 'DELETE' }),
  runLayoutAutoSync: (layoutId: string) =>
    request<AutoSyncStats>(`/api/v1/layouts/${layoutId}/auto-sync`, { method: 'POST' }),
  autoMapLayoutEPG: (layoutId: string, overwriteUnlocked = false) =>
    request<AutoMapStats>(`/api/v1/layouts/${layoutId}/epg/auto-map`, {
      method: 'POST',
      body: JSON.stringify({ overwrite_unlocked: overwriteUnlocked }),
    }),

  // Groups
  listLayoutGroups: (layoutId: string) =>
    request<{ groups: LayoutGroup[] }>(`/api/v1/layouts/${layoutId}/groups`),
  createLayoutGroup: (layoutId: string, name: string) =>
    request<LayoutGroup>(`/api/v1/layouts/${layoutId}/groups`, {
      method: 'POST',
      body: JSON.stringify({ name }),
    }),
  updateLayoutGroup: (
    layoutId: string,
    groupId: string,
    payload: {
      name?: string;
      is_hidden?: boolean;
      starting_number?: number | null;
      auto_sync_enabled?: boolean;
      linked_category_ids?: string[];
      sync_include_regex?: string;
      sync_exclude_regex?: string;
      default_format_rules?: FormatRule[];
    },
  ) =>
    request<LayoutGroup>(`/api/v1/layouts/${layoutId}/groups/${groupId}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),
  reorderLayoutGroups: (layoutId: string, groupIds: string[]) =>
    request<{ reordered: boolean }>(`/api/v1/layouts/${layoutId}/groups/reorder`, {
      method: 'PATCH',
      body: JSON.stringify({ group_ids: groupIds }),
    }),
  mergeLayoutGroups: (layoutId: string, sourceGroupIds: string[], targetGroupId: string) =>
    request<{ moved: number }>(`/api/v1/layouts/${layoutId}/groups/merge`, {
      method: 'POST',
      body: JSON.stringify({ source_group_ids: sourceGroupIds, target_group_id: targetGroupId }),
    }),
  clearGroupExclusions: (layoutId: string, groupId: string) =>
    request<{ cleared: number }>(`/api/v1/layouts/${layoutId}/groups/${groupId}/exclusions`, {
      method: 'DELETE',
    }),
  deleteLayoutGroup: (layoutId: string, groupId: string) =>
    request<{ deleted: boolean }>(`/api/v1/layouts/${layoutId}/groups/${groupId}`, {
      method: 'DELETE',
    }),

  // Channels
  listLayoutChannels: (layoutId: string, params?: { group_id?: string; q?: string }) => {
    const sp = new URLSearchParams();
    if (params?.group_id) sp.set('group_id', params.group_id);
    if (params?.q) sp.set('q', params.q);
    return request<{ channels: LayoutChannel[] }>(
      `/api/v1/layouts/${layoutId}/channels?${sp.toString()}`,
    );
  },
  bulkAddLayoutChannels: (layoutId: string, groupId: string, providerChannelIds: string[]) =>
    request<{ added: number }>(`/api/v1/layouts/${layoutId}/channels/bulk-add`, {
      method: 'POST',
      body: JSON.stringify({ group_id: groupId, provider_channel_ids: providerChannelIds }),
    }),
  duplicateLayoutChannels: (layoutId: string, channelIds: string[], targetGroupId: string) =>
    request<{ duplicated: number }>(`/api/v1/layouts/${layoutId}/channels/duplicate`, {
      method: 'POST',
      body: JSON.stringify({ channel_ids: channelIds, target_group_id: targetGroupId }),
    }),
  bulkEditLayoutChannels: (layoutId: string, payload: BulkEditRequest) =>
    request<BulkEditResult>(`/api/v1/layouts/${layoutId}/channels/bulk-edit`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),
  updateLayoutChannel: (
    layoutId: string,
    channelId: string,
    payload: {
      custom_name?: string;
      channel_number?: number | null;
      is_hidden?: boolean;
      custom_logo_url?: string;
      epg_channel_id?: string | null;
      clear_epg?: boolean;
      fallback_epg_channel_id?: string | null;
      clear_fallback_epg?: boolean;
      aed_profile_id?: string | null;
      clear_aed?: boolean;
      epg_time_offset_min?: number;
      backup_channel_ids?: string[];
    },
  ) =>
    request<{ updated: boolean }>(`/api/v1/layouts/${layoutId}/channels/${channelId}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),
  reorderLayoutChannels: (layoutId: string, groupId: string, channelIds: string[]) =>
    request<{ reordered: boolean }>(`/api/v1/layouts/${layoutId}/channels/reorder`, {
      method: 'PATCH',
      body: JSON.stringify({ group_id: groupId, channel_ids: channelIds }),
    }),
  deleteLayoutChannel: (layoutId: string, channelId: string) =>
    request<{ deleted: boolean }>(`/api/v1/layouts/${layoutId}/channels/${channelId}`, {
      method: 'DELETE',
    }),

  exportUrl: (layoutId: string, kind: 'm3u' | 'xmltv.gz', userId?: string) => {
    const token = getStoredToken() ?? '';
    const sp = new URLSearchParams({ token });
    if (userId) sp.set('user_id', userId);
    return `/api/v1/layouts/${layoutId}/export/${kind}?${sp.toString()}`;
  },

  // Multi-User Management
  listUsers: () => request<{ users: ManagedUser[] }>('/api/v1/users'),
  createUser: (payload: {
    username: string;
    password: string;
    role: 'admin' | 'user';
    xc_username?: string;
    xc_password?: string;
    max_connections?: number;
  }) =>
    request<ManagedUser>('/api/v1/users', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  deleteUser: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/users/${id}`, { method: 'DELETE' }),
  assignUserLayout: (
    userId: string,
    payload: {
      layout_id: string;
      is_primary_xc: boolean;
      vod_source_id?: string | null;
      allowed_vod_cats?: string[] | null;
      allowed_series_cats?: string[] | null;
      proxy_streams?: boolean;
    },
  ) =>
    request<{ assigned: boolean }>(`/api/v1/users/${userId}/layouts`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  unassignUserLayout: (userId: string, layoutId: string) =>
    request<{ removed: boolean }>(`/api/v1/users/${userId}/layouts/${layoutId}`, {
      method: 'DELETE',
    }),
  upsertUserCredential: (
    userId: string,
    payload: { source_id: string; username: string; password: string },
  ) =>
    request<{ saved: boolean }>(`/api/v1/users/${userId}/credentials`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteUserCredential: (userId: string, sourceId: string) =>
    request<{ deleted: boolean }>(`/api/v1/users/${userId}/credentials/${sourceId}`, {
      method: 'DELETE',
    }),

  // Cloud Sync & Jobs
  startCloudOAuth: (
    provider: 'dropbox' | 'google_drive',
    params: {
      layout_id: string;
      user_id?: string;
      remote_folder_path?: string;
      m3u_filename?: string;
      epg_filename?: string;
      cron_schedule?: string;
    },
  ) => {
    const sp = new URLSearchParams({ layout_id: params.layout_id });
    if (params.user_id) sp.set('user_id', params.user_id);
    if (params.remote_folder_path) sp.set('remote_folder_path', params.remote_folder_path);
    if (params.m3u_filename) sp.set('m3u_filename', params.m3u_filename);
    if (params.epg_filename) sp.set('epg_filename', params.epg_filename);
    if (params.cron_schedule) sp.set('cron_schedule', params.cron_schedule);
    return request<{ auth_url: string }>(`/api/v1/cloud/oauth/${provider}/start?${sp.toString()}`);
  },
  listCloudTargets: () => request<{ targets: CloudSyncTarget[] }>('/api/v1/cloud/targets'),
  deleteCloudTarget: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/cloud/targets/${id}`, { method: 'DELETE' }),
  runCloudTarget: (id: string, asyncMode = true) =>
    request<{ status: string; job_id?: string }>(
      `/api/v1/cloud/targets/${id}/run?async=${asyncMode ? 'true' : 'false'}`,
      { method: 'POST' },
    ),
  listJobs: (limit = 50) => request<{ jobs: SyncJob[] }>(`/api/v1/jobs?limit=${limit}`),

  // AED Profiles & Studio
  listAEDProfiles: () => request<{ profiles: AEDProfile[] }>('/api/v1/aed/profiles'),
  createAEDProfile: (payload: Omit<AEDProfile, 'id' | 'created_at'>) =>
    request<AEDProfile>('/api/v1/aed/profiles', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  deleteAEDProfile: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/aed/profiles/${id}`, { method: 'DELETE' }),
  testAED: (profile: Omit<AEDProfile, 'id' | 'created_at'>, channelNames: string[]) =>
    request<{ results: AEDTestResult[] }>('/api/v1/aed/test', {
      method: 'POST',
      body: JSON.stringify({ profile, channel_names: channelNames }),
    }),
  runLayoutAEDs: (layoutId: string) =>
    request<AEDSyncStats>(`/api/v1/layouts/${layoutId}/aed/run`, { method: 'POST' }),

  // Layout Clone & JSON Backup / Restore
  cloneLayout: (layoutId: string, name?: string) =>
    request<Layout>(`/api/v1/layouts/${layoutId}/clone`, {
      method: 'POST',
      body: JSON.stringify({ name: name ?? '' }),
    }),
  backupLayoutUrl: (layoutId: string) => {
    const token = getStoredToken() ?? '';
    return `/api/v1/layouts/${layoutId}/backup?token=${encodeURIComponent(token)}`;
  },
  restoreLayoutBackup: (bundle: unknown) =>
    request<{ layout: Layout; channels_restored: number }>('/api/v1/layouts/restore', {
      method: 'POST',
      body: JSON.stringify(bundle),
    }),

  // AI EPG
  getAISettings: () => request<AISettings>('/api/v1/ai/settings'),
  updateAISettings: (payload: {
    provider: 'gemini' | 'openai_compat' | 'ollama';
    model: string;
    base_url: string;
    api_key?: string;
    enable_search_grounding: boolean;
  }) =>
    request<AISettings>('/api/v1/ai/settings', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  testAIConnection: () =>
    request<{ ok: boolean; provider: string; reply: string; latency_ms: number }>('/api/v1/ai/test', {
      method: 'POST',
    }),
  aiSmartMapEPG: (
    layoutId: string,
    payload: { dry_run: boolean; min_confidence: number; limit: number; lock_mappings?: boolean },
  ) =>
    request<AISmartMapResult>(`/api/v1/layouts/${layoutId}/epg/ai-map`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  applyAIMapEPG: (
    layoutId: string,
    matches: Array<{ layout_channel_id: string; epg_channel_id: string }>,
    lockMappings: boolean,
  ) =>
    request<{ applied: number }>(`/api/v1/layouts/${layoutId}/epg/ai-map/apply`, {
      method: 'POST',
      body: JSON.stringify({ matches, lock_mappings: lockMappings }),
    }),
  aiEnrichEPG: (
    layoutId: string,
    payload: {
      dry_run: boolean;
      fill_missing_descriptions: boolean;
      target_language: string;
      limit: number;
    },
  ) =>
    request<AIEnrichResult>(`/api/v1/layouts/${layoutId}/epg/ai-enrich`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  applyAIEnrichEPG: (
    layoutId: string,
    updates: Array<{
      programme_id: number;
      new_title: string;
      new_sub_title: string;
      new_description: string;
      new_category: string;
    }>,
  ) =>
    request<{ applied: number }>(`/api/v1/layouts/${layoutId}/epg/ai-enrich/apply`, {
      method: 'POST',
      body: JSON.stringify({ updates }),
    }),

  // Live Stream Preview, Catch-Up Archive, Health Checker & TV Guide Grid
  previewChannel: (layoutId: string, channelId: string) =>
    request<ChannelPreviewResponse>(`/api/v1/layouts/${layoutId}/channels/${channelId}/preview`),
  catchupChannel: (layoutId: string, channelId: string, startIso: string, durationMin: number) =>
    request<ChannelPreviewResponse>(
      `/api/v1/layouts/${layoutId}/channels/${channelId}/catchup?start=${encodeURIComponent(startIso)}&duration_min=${encodeURIComponent(String(durationMin))}`,
    ),
  runHealthCheck: (
    layoutId: string,
    payload: { channel_ids?: string[]; auto_hide_offline?: boolean; limit?: number } = {},
  ) =>
    request<HealthCheckResult>(`/api/v1/layouts/${layoutId}/health-check`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getLayoutGuide: (
    layoutId: string,
    opts: { hours?: number; offsetHours?: number; groupId?: string | null; lang?: string; page?: number; limit?: number; q?: string } = {},
  ) => {
    const params = new URLSearchParams();
    if (opts.hours) params.set('hours', String(opts.hours));
    if (opts.offsetHours) params.set('offset_hours', String(opts.offsetHours));
    if (opts.groupId) params.set('group_id', opts.groupId);
    if (opts.lang) params.set('lang', opts.lang);
    if (opts.page) params.set('page', String(opts.page));
    if (opts.limit) params.set('limit', String(opts.limit));
    if (opts.q) params.set('q', opts.q);
    const qs = params.toString();
    return request<LayoutGuideResponse>(`/api/v1/layouts/${layoutId}/guide${qs ? `?${qs}` : ''}`);
  },

  // Built-in Logo Pack Library & Auto-Matcher
  searchLogoLibrary: (opts: { q?: string; category?: string } = {}) => {
    const params = new URLSearchParams();
    if (opts.q) params.set('q', opts.q);
    if (opts.category) params.set('category', opts.category);
    const qs = params.toString();
    return request<{ logos: LogoCatalogEntry[]; categories: string[]; total: number }>(
      `/api/v1/logos/library${qs ? `?${qs}` : ''}`,
    );
  },
  autoMatchLayoutLogos: (
    layoutId: string,
    payload: { overwrite_existing?: boolean; cache_locally?: boolean } = {},
  ) =>
    request<{ scanned: number; matched: number; skipped: number }>(
      `/api/v1/layouts/${layoutId}/logos/auto-match`,
      {
        method: 'POST',
        body: JSON.stringify(payload),
      },
    ),

  // Discord / Telegram / Webhook Alerts
  listAlertWebhooks: () => request<{ webhooks: AlertWebhook[] }>('/api/v1/alerts/webhooks'),
  createAlertWebhook: (payload: {
    name: string;
    provider: 'discord' | 'telegram' | 'webhook';
    webhook_url: string;
    telegram_chat_id?: string;
    events: string[];
  }) =>
    request<AlertWebhook>('/api/v1/alerts/webhooks', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateAlertWebhook: (
    id: string,
    payload: { is_enabled?: boolean; events?: string[]; name?: string },
  ) =>
    request<AlertWebhook>(`/api/v1/alerts/webhooks/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),
  deleteAlertWebhook: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/alerts/webhooks/${id}`, { method: 'DELETE' }),
  testAlertWebhook: (id: string) =>
    request<{ ok: boolean; message: string }>(`/api/v1/alerts/webhooks/${id}/test`, {
      method: 'POST',
    }),

  // Custom Logo Pack URL Importer
  listLogoPacks: () => request<{ packs: CustomLogoPack[] }>('/api/v1/logos/packs'),
  importLogoPack: (payload: {
    name: string;
    source_url?: string;
    raw_content?: string;
    category?: string;
    country?: string;
  }) =>
    request<CustomLogoPack>('/api/v1/logos/packs/import', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  deleteLogoPack: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/logos/packs/${id}`, { method: 'DELETE' }),

  // Multi-Provider Auto-Failover Rules
  autoLinkFailover: (
    layoutId: string,
    payload: {
      dry_run: boolean;
      max_backups_per_channel: number;
      prefer_online: boolean;
      overwrite_existing: boolean;
    },
  ) =>
    request<AutoFailoverResult>(`/api/v1/layouts/${layoutId}/failover/auto-link`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  // Full Studio Backups & Restore
  listBackups: () => request<{ backups: StudioBackupFile[]; total: number }>('/api/v1/backups'),
  createBackup: () =>
    request<{ filename: string; size_bytes: number; created_at: string; summary: StudioBackupSummary }>(
      '/api/v1/backups',
      { method: 'POST' },
    ),
  downloadBackupUrl: (filename: string) => {
    const token = getStoredToken() ?? '';
    return `/api/v1/backups/${encodeURIComponent(filename)}/download?token=${encodeURIComponent(token)}`;
  },
  restoreBackupFromServer: (filename: string) =>
    request<{
      aeds_restored: number;
      logo_packs_restored: number;
      layouts_restored: number;
      channels_restored: number;
    }>('/api/v1/backups/restore', {
      method: 'POST',
      body: JSON.stringify({ filename }),
    }),
  restoreBackupFromFile: (file: File) => {
    const fd = new FormData();
    fd.append('file', file);
    return request<{
      aeds_restored: number;
      logo_packs_restored: number;
      layouts_restored: number;
      channels_restored: number;
    }>('/api/v1/backups/restore', {
      method: 'POST',
      body: fd,
    });
  },
  deleteBackup: (filename: string) =>
    request<{ deleted: boolean }>(`/api/v1/backups/${encodeURIComponent(filename)}`, {
      method: 'DELETE',
    }),

  // EPG Experience Pro: Regional Presets, Health Queue, Global Guide Search & TVMaze Posters
  listEPGPresets: (lang?: string) =>
    request<{ presets: EPGPreset[] }>(
      `/api/v1/epg/presets${lang ? `?lang=${encodeURIComponent(lang)}` : ''}`,
    ),
  installEPGPreset: (presetId: string) =>
    request<{ epg_source_id: string; name: string; created: boolean; sync_queued: boolean }>(
      `/api/v1/epg/presets/${encodeURIComponent(presetId)}/install`,
      { method: 'POST' },
    ),
  getLayoutEPGHealth: (layoutId: string) =>
    request<EPGHealthReport>(`/api/v1/layouts/${layoutId}/epg/health`),
  searchLayoutGuide: (
    layoutId: string,
    opts: { q?: string; genre?: string; lang?: string; liveOnly?: boolean } = {},
  ) => {
    const params = new URLSearchParams();
    if (opts.q) params.set('q', opts.q);
    if (opts.genre) params.set('genre', opts.genre);
    if (opts.lang) params.set('lang', opts.lang);
    if (opts.liveOnly) params.set('live_only', 'true');
    const qs = params.toString();
    return request<{ query: string; results: GuideSearchHit[]; total: number }>(
      `/api/v1/layouts/${layoutId}/guide/search${qs ? `?${qs}` : ''}`,
    );
  },
  enrichLayoutPosters: (layoutId: string, limit = 15) =>
    request<{ titles_scanned: number; titles_matched: number; programmes_updated: number }>(
      `/api/v1/layouts/${layoutId}/epg/enrich-posters`,
      {
        method: 'POST',
        body: JSON.stringify({ limit }),
      },
    ),

  // Subtitles & VOD Studio
  getSubtitleSettings: () => request<SubtitleSettings>('/api/v1/subtitles/settings'),
  updateSubtitleSettings: (payload: {
    provider: 'opensubtitles' | 'subdl';
    api_key?: string;
    default_languages: string[];
    auto_inject_hls: boolean;
  }) =>
    request<SubtitleSettings>('/api/v1/subtitles/settings', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  listSubtitles: (opts: { mediaType?: string; externalMediaId?: string; q?: string; lang?: string } = {}) => {
    const sp = new URLSearchParams();
    if (opts.mediaType) sp.set('media_type', opts.mediaType);
    if (opts.externalMediaId) sp.set('external_media_id', opts.externalMediaId);
    if (opts.q) sp.set('q', opts.q);
    if (opts.lang) sp.set('lang', opts.lang);
    const qs = sp.toString();
    return request<{ subtitles: SubtitleTrack[] }>(`/api/v1/subtitles${qs ? `?${qs}` : ''}`);
  },
  searchSubtitles: (payload: {
    query: string;
    year?: number;
    season?: number;
    episode?: number;
    languages?: string[];
  }) =>
    request<{
      provider: string;
      parsed: { title: string; year?: number; season?: number; episode?: number };
      results: SubtitleSearchHit[];
      total: number;
    }>('/api/v1/subtitles/search', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  attachSubtitle: (payload: {
    source_id?: string;
    media_type: 'movie' | 'episode' | 'live';
    external_media_id: string;
    media_title: string;
    season_num?: number;
    episode_num?: number;
    language: string;
    language_name: string;
    provider: 'opensubtitles' | 'subdl';
    file_id: string;
    download_url?: string;
  }) =>
    request<SubtitleTrack>('/api/v1/subtitles/attach', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  uploadSubtitle: (payload: {
    file: File;
    media_type: 'movie' | 'episode' | 'live';
    external_media_id: string;
    media_title: string;
    language: string;
    source_id?: string;
  }) => {
    const fd = new FormData();
    fd.append('file', payload.file);
    fd.append('media_type', payload.media_type);
    fd.append('external_media_id', payload.external_media_id);
    fd.append('media_title', payload.media_title);
    fd.append('language', payload.language);
    if (payload.source_id) fd.append('source_id', payload.source_id);
    return request<SubtitleTrack>('/api/v1/subtitles/upload', {
      method: 'POST',
      body: fd,
    });
  },
  translateSubtitle: (id: string, targetLanguage: string, targetLanguageName: string) =>
    request<SubtitleTrack>(`/api/v1/subtitles/${id}/translate`, {
      method: 'POST',
      body: JSON.stringify({
        target_language: targetLanguage,
        target_language_name: targetLanguageName,
      }),
    }),
  deleteSubtitle: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/subtitles/${id}`, { method: 'DELETE' }),
  listSourceVOD: (sourceId: string, opts: { q?: string; categoryId?: string } = {}) => {
    const sp = new URLSearchParams();
    if (opts.q) sp.set('q', opts.q);
    if (opts.categoryId) sp.set('category_id', opts.categoryId);
    const qs = sp.toString();
    return request<{ movies: VODMovieItem[]; total: number }>(
      `/api/v1/sources/${sourceId}/vod${qs ? `?${qs}` : ''}`,
    );
  },
  previewSourceVOD: (sourceId: string, vodId: string, ext = 'mp4') =>
    request<{ stream_url: string; is_hls: boolean; subtitles: SubtitleTrack[] }>(
      `/api/v1/sources/${sourceId}/vod/${encodeURIComponent(vodId)}/preview?ext=${encodeURIComponent(ext)}`,
    ),

  // Best-Quality Stream Tester & Deduplicator
  deduplicateBestQuality: (
    layoutId: string,
    payload: {
      dry_run: boolean;
      probe_streams: boolean;
      group_id?: string | null;
      action: 'hide' | 'delete';
      demote_to_backups: boolean;
      hide_offline_singles: boolean;
      sd_only_when_hd_exists?: boolean;
      max_probes?: number;
    },
  ) =>
    request<QualityDeduplicateResult>(`/api/v1/layouts/${layoutId}/quality/deduplicate`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  // Content & IMDb Metadata Hub (TMDB / IMDb Official Dataset / OMDb / TVMaze / iTunes)
  getMetadataSettings: () => request<MetadataSettings>('/api/v1/metadata/settings'),
  updateMetadataSettings: (payload: {
    tmdb_api_key?: string;
    omdb_api_key?: string;
    enable_imdb_dataset?: boolean;
    enable_xc_enrichment?: boolean;
    enable_epg_enrichment?: boolean;
    enable_subtitle_id_match?: boolean;
    enable_smart_collections?: boolean;
    min_imdb_rating?: number;
  }) =>
    request<MetadataSettings>('/api/v1/metadata/settings', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  syncIMDbDataset: (minVotes = 500) =>
    request<IMDbSyncStats>('/api/v1/metadata/imdb/sync', {
      method: 'POST',
      body: JSON.stringify({ min_votes: minVotes }),
    }),
  lookupMetadata: (payload: {
    title: string;
    media_type?: 'auto' | 'movie' | 'series';
    year?: number;
    force_refresh?: boolean;
  }) =>
    request<{
      parsed: { clean_title: string; normalized_title: string; year?: number; media_type: string };
      metadata: MediaMetadataItem;
    }>('/api/v1/metadata/lookup', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  listMetadataLibrary: (opts: { mediaType?: string; q?: string; minRating?: number; limit?: number } = {}) => {
    const sp = new URLSearchParams();
    if (opts.mediaType) sp.set('media_type', opts.mediaType);
    if (opts.q) sp.set('q', opts.q);
    if (opts.minRating && opts.minRating > 0) sp.set('min_rating', String(opts.minRating));
    if (opts.limit) sp.set('limit', String(opts.limit));
    const qs = sp.toString();
    return request<{ items: MediaMetadataItem[]; total: number }>(
      `/api/v1/metadata/library${qs ? `?${qs}` : ''}`,
    );
  },
  deleteMetadataItem: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/metadata/library/${id}`, { method: 'DELETE' }),
  enrichSourceVODMetadata: (sourceId: string, mediaType: 'movie' | 'series', limit = 20) =>
    request<{
      media_type: string;
      catalog_total: number;
      titles_scanned: number;
      titles_matched: number;
      from_cache: number;
      sample: MediaMetadataItem[];
    }>(`/api/v1/metadata/enrich-vod/${sourceId}`, {
      method: 'POST',
      body: JSON.stringify({ media_type: mediaType, limit }),
    }),
  getCatalogSettings: () => request<CatalogSettings>('/api/v1/metadata/catalog/settings'),
  updateCatalogSettings: (payload: { trakt_client_id?: string; trakt_access_token?: string }) =>
    request<CatalogSettings>('/api/v1/metadata/catalog/settings', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  listCatalogThreads: () => request<{ threads: CatalogThread[] }>('/api/v1/metadata/catalog/threads'),
  createCatalogThread: (payload: {
    name: string;
    description?: string;
    media_type: 'movie' | 'series' | 'mixed';
    source_provider: 'trakt' | 'chilllink';
    source_ref: string;
    max_items?: number;
  }) =>
    request<CatalogThread>('/api/v1/metadata/catalog/threads', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  deleteCatalogThread: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/metadata/catalog/threads/${id}`, { method: 'DELETE' }),
  syncCatalogThread: (id: string) =>
    request<CatalogSyncResult>(`/api/v1/metadata/catalog/threads/${id}/sync`, { method: 'POST' }),
  listCatalogThreadItems: (id: string, limit = 12) =>
    request<{ items: CatalogThreadItem[] }>(
      `/api/v1/metadata/catalog/threads/${id}/items?limit=${encodeURIComponent(String(limit))}`,
    ),
  matchCatalogThread: (threadId: string, sourceId: string, autoApproveExact = true) =>
    request<CatalogMatchResult>(`/api/v1/metadata/catalog/threads/${threadId}/match`, {
      method: 'POST',
      body: JSON.stringify({ source_id: sourceId, auto_approve_exact: autoApproveExact }),
    }),
  listCatalogMatches: (threadId: string, sourceId: string) =>
    request<{ matches: CatalogMatch[] }>(
      `/api/v1/metadata/catalog/threads/${threadId}/matches?source_id=${encodeURIComponent(sourceId)}`,
    ),
  setCatalogMatchApproval: (matchId: string, isApproved: boolean) =>
    request<{ is_approved: boolean }>(`/api/v1/metadata/catalog/matches/${matchId}`, {
      method: 'PATCH',
      body: JSON.stringify({ is_approved: isApproved }),
    }),

  // US Regions & State-Based Local TV Programming
  listRegions: () => request<{ regions: RegionOption[] }>('/api/v1/regions'),
  createRegionalGroup: (
    layoutId: string,
    payload: {
      region_id?: string;
      states?: string[];
      source_id?: string;
      group_name?: string;
      starting_number?: number;
      include_locals?: boolean;
      include_regional_sports?: boolean;
      auto_map_epg?: boolean;
      dry_run: boolean;
    },
  ) =>
    request<RegionalGroupResult>(`/api/v1/layouts/${layoutId}/groups/regional`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  // TV Setup, QR Codes, Live Base URL & Shared-Tuner Telemetry
  getTVSetup: () => request<TVSetupInfo>('/api/v1/tv-setup'),
  updatePublicBaseURL: (publicBaseURL: string) =>
    request<{ public_base_url: string; message: string }>('/api/v1/tv-setup/base-url', {
      method: 'PUT',
      body: JSON.stringify({ public_base_url: publicBaseURL }),
  }),

  listSundayRoomDestinations: () => request<SundayRoomDestination[]>('/api/v1/sundayroom/destinations'),
  listSundayRoomHistory: (id: string, limit = 20) =>
    request<SundayRoomPublishHistory[]>(`/api/v1/sundayroom/destinations/${id}/history?limit=${limit}`),
  createSundayRoomDestination: (payload: { name: string; endpoint: string; credential: string }) =>
    request<SundayRoomDestination>('/api/v1/sundayroom/destinations', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  deleteSundayRoomDestination: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/sundayroom/destinations/${id}`, { method: 'DELETE' }),
  publishSundayRoomDestination: (id: string, manifest: SundayRoomManifest) =>
    request<SundayRoomAcknowledgement>(`/api/v1/sundayroom/destinations/${id}/publish`, {
      method: 'POST',
      body: JSON.stringify(manifest),
    }),
  publishSundayRoomGuide: (id: string, payload: { published_at?: string; channels: SundayRoomGuideChannel[] }) =>
    request<SundayRoomAcknowledgement>(`/api/v1/sundayroom/destinations/${id}/publish-guide`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  publishSundayRoomLayout: (id: string, payload: { layout_id: string; hours?: number; published_at?: string }) =>
    request<SundayRoomAcknowledgement>(`/api/v1/sundayroom/destinations/${id}/publish-layout`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  // Dedicated Full-Screen Watch Portal (Live TV, VOD Movies, TV Series)
  getWatchCatalog: () => request<WatchCatalog>('/api/v1/watch/catalog'),
  getWatchCategories: (sourceId: string) =>
    request<{
      vod_categories: Array<{ category_id: string; category_name: string }>;
      series_categories: Array<{ category_id: string; category_name: string }>;
    }>(`/api/v1/watch/sources/${sourceId}/categories`),
  listWatchMovies: (sourceId: string, opts: { q?: string; categoryId?: string } = {}) => {
    const sp = new URLSearchParams();
    if (opts.q) sp.set('q', opts.q);
    if (opts.categoryId) sp.set('category_id', opts.categoryId);
    const qs = sp.toString();
    return request<{ movies: Array<VODMovieItem & { imdb_rating?: number; overview?: string }>; total: number }>(
      `/api/v1/watch/sources/${sourceId}/movies${qs ? `?${qs}` : ''}`,
    );
  },
  listWatchSeries: (sourceId: string, opts: { q?: string; categoryId?: string } = {}) => {
    const sp = new URLSearchParams();
    if (opts.q) sp.set('q', opts.q);
    if (opts.categoryId) sp.set('category_id', opts.categoryId);
    const qs = sp.toString();
    return request<{ series: WatchSeriesItem[]; total: number }>(
      `/api/v1/watch/sources/${sourceId}/series${qs ? `?${qs}` : ''}`,
    );
  },
  getWatchSeriesInfo: (sourceId: string, seriesId: string) =>
    request<{ info: Record<string, unknown>; seasons: WatchSeason[] }>(
      `/api/v1/watch/sources/${sourceId}/series/${encodeURIComponent(seriesId)}`,
    ),
  playWatchVOD: (sourceId: string, mediaType: 'movie' | 'series', itemId: string, ext = 'mp4') =>
    request<{ stream_url: string; is_hls: boolean; subtitles: SubtitleTrack[] }>(
      `/api/v1/watch/sources/${sourceId}/play/${mediaType}/${encodeURIComponent(itemId)}?ext=${encodeURIComponent(ext)}`,
    ),
  listWatchCatalogThreadItems: (threadId: string, sourceId: string, mediaType?: 'movie' | 'series', limit = 250) => {
    const sp = new URLSearchParams({ source_id: sourceId, limit: String(limit) });
    if (mediaType) sp.set('media_type', mediaType);
    return request<{ items: CatalogPlaybackItem[] }>(
      `/api/v1/watch/catalog-threads/${threadId}/items?${sp.toString()}`,
    );
  },
};
