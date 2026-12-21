import { FormEvent, useEffect, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  CheckCircle2,
  Database,
  ExternalLink,
  Film,
  Loader2,
  RefreshCw,
  Search,
  Sparkles,
  Star,
  Trash2,
  Tv,
  Wand2,
} from 'lucide-react';
import { api } from '../api/client';
import { CatalogThreadsPanel } from '../components/metadata/CatalogThreadsPanel';
import type { MediaMetadataItem } from '../types/api';

export function MetadataPage() {
  const qc = useQueryClient();

  // Settings form state
  const [tmdbKey, setTmdbKey] = useState('');
  const [omdbKey, setOmdbKey] = useState('');
  const [enableIMDbDataset, setEnableIMDbDataset] = useState(true);
  const [enableXCEnrichment, setEnableXCEnrichment] = useState(true);
  const [enableEPGEnrichment, setEnableEPGEnrichment] = useState(true);
  const [enableSubtitleIDMatch, setEnableSubtitleIDMatch] = useState(true);
  const [enableSmartCollections, setEnableSmartCollections] = useState(true);
  const [minIMDbRating, setMinIMDbRating] = useState(0);
  const [minVotesSync, setMinVotesSync] = useState(500);
  const [settingsMsg, setSettingsMsg] = useState<string | null>(null);

  // Instant lookup state
  const [lookupTitle, setLookupTitle] = useState('EN | Inception (2010) 4K');
  const [lookupType, setLookupType] = useState<'auto' | 'movie' | 'series'>('auto');
  const [lookupResult, setLookupResult] = useState<{
    parsed: { clean_title: string; normalized_title: string; year?: number; media_type: string };
    metadata: MediaMetadataItem;
  } | null>(null);
  const [lookupErr, setLookupErr] = useState<string | null>(null);

  // Batch enrich state
  const [selectedSourceId, setSelectedSourceId] = useState('');
  const [vodEnrichType, setVodEnrichType] = useState<'movie' | 'series'>('movie');
  const [selectedLayoutId, setSelectedLayoutId] = useState('');
  const [batchMsg, setBatchMsg] = useState<string | null>(null);

  // Library filters
  const [libType, setLibType] = useState<'' | 'movie' | 'series'>('');
  const [libQuery, setLibQuery] = useState('');
  const [libMinRating, setLibMinRating] = useState(0);

  const settingsQuery = useQuery({
    queryKey: ['metadata-settings'],
    queryFn: api.getMetadataSettings,
  });

  const sourcesQuery = useQuery({
    queryKey: ['sources'],
    queryFn: api.listSources,
  });

  const layoutsQuery = useQuery({
    queryKey: ['layouts'],
    queryFn: api.listLayouts,
  });

  const libraryQuery = useQuery({
    queryKey: ['metadata-library', libType, libQuery, libMinRating],
    queryFn: () =>
      api.listMetadataLibrary({
        mediaType: libType || undefined,
        q: libQuery.trim() || undefined,
        minRating: libMinRating,
        limit: 80,
      }),
  });

  useEffect(() => {
    if (settingsQuery.data) {
      setEnableIMDbDataset(settingsQuery.data.enable_imdb_dataset);
      setEnableXCEnrichment(settingsQuery.data.enable_xc_enrichment);
      setEnableEPGEnrichment(settingsQuery.data.enable_epg_enrichment);
      setEnableSubtitleIDMatch(settingsQuery.data.enable_subtitle_id_match);
      setEnableSmartCollections(settingsQuery.data.enable_smart_collections);
      setMinIMDbRating(settingsQuery.data.min_imdb_rating);
    }
  }, [settingsQuery.data]);

  const xcSources = (sourcesQuery.data?.sources ?? []).filter((s) => s.source_type === 'xc_api');
  const layouts = layoutsQuery.data?.layouts ?? [];

  useEffect(() => {
    if (!selectedSourceId && xcSources.length > 0) {
      setSelectedSourceId(xcSources[0].id);
    }
  }, [selectedSourceId, xcSources]);

  useEffect(() => {
    if (!selectedLayoutId && layouts.length > 0) {
      setSelectedLayoutId(layouts[0].id);
    }
  }, [selectedLayoutId, layouts]);

  const saveSettingsMut = useMutation({
    mutationFn: () =>
      api.updateMetadataSettings({
        ...(tmdbKey.trim() !== '' ? { tmdb_api_key: tmdbKey.trim() } : {}),
        ...(omdbKey.trim() !== '' ? { omdb_api_key: omdbKey.trim() } : {}),
        enable_imdb_dataset: enableIMDbDataset,
        enable_xc_enrichment: enableXCEnrichment,
        enable_epg_enrichment: enableEPGEnrichment,
        enable_subtitle_id_match: enableSubtitleIDMatch,
        enable_smart_collections: enableSmartCollections,
        min_imdb_rating: minIMDbRating,
      }),
    onSuccess: () => {
      setTmdbKey('');
      setOmdbKey('');
      setSettingsMsg('Metadata & IMDb settings saved securely.');
      qc.invalidateQueries({ queryKey: ['metadata-settings'] });
    },
    onError: (err) => setSettingsMsg(`Error: ${(err as Error).message}`),
  });

  const clearKeyMut = useMutation({
    mutationFn: (which: 'tmdb' | 'omdb') =>
      api.updateMetadataSettings(which === 'tmdb' ? { tmdb_api_key: '' } : { omdb_api_key: '' }),
    onSuccess: () => {
      setSettingsMsg('API key cleared.');
      qc.invalidateQueries({ queryKey: ['metadata-settings'] });
    },
  });

  const syncIMDbMut = useMutation({
    mutationFn: () => api.syncIMDbDataset(minVotesSync),
    onSuccess: (res) => {
      setSettingsMsg(
        `Synced ${res.rows_imported.toLocaleString()} IMDb ratings (>= ${res.min_votes_filter} votes) in ${(res.duration_ms / 1000).toFixed(1)}s (${res.metadata_backfilled} cached titles updated).`,
      );
      qc.invalidateQueries({ queryKey: ['metadata-settings'] });
      qc.invalidateQueries({ queryKey: ['metadata-library'] });
    },
    onError: (err) => setSettingsMsg(`IMDb dataset sync failed: ${(err as Error).message}`),
  });

  const lookupMut = useMutation({
    mutationFn: (forceRefresh: boolean) =>
      api.lookupMetadata({
        title: lookupTitle.trim(),
        media_type: lookupType,
        force_refresh: forceRefresh,
      }),
    onSuccess: (res) => {
      setLookupErr(null);
      setLookupResult(res);
      qc.invalidateQueries({ queryKey: ['metadata-library'] });
      qc.invalidateQueries({ queryKey: ['metadata-settings'] });
    },
    onError: (err) => {
      setLookupResult(null);
      setLookupErr((err as Error).message);
    },
  });

  const enrichVODMut = useMutation({
    mutationFn: () => api.enrichSourceVODMetadata(selectedSourceId, vodEnrichType, 25),
    onSuccess: (res) => {
      setBatchMsg(
        `Enriched ${res.titles_matched}/${res.titles_scanned} ${res.media_type} titles from ${res.catalog_total.toLocaleString()} catalog items (${res.from_cache} cache hits).`,
      );
      qc.invalidateQueries({ queryKey: ['metadata-library'] });
      qc.invalidateQueries({ queryKey: ['metadata-settings'] });
    },
    onError: (err) => setBatchMsg(`VOD enrich failed: ${(err as Error).message}`),
  });

  const enrichEPGMut = useMutation({
    mutationFn: () => api.enrichLayoutPosters(selectedLayoutId, 20),
    onSuccess: (res) => {
      setBatchMsg(
        `Matched ${res.titles_matched}/${res.titles_scanned} upcoming Live TV movies & shows, updating ${res.programmes_updated} EPG programme slots with posters & IMDb ratings.`,
      );
      qc.invalidateQueries({ queryKey: ['metadata-library'] });
      qc.invalidateQueries({ queryKey: ['metadata-settings'] });
    },
    onError: (err) => setBatchMsg(`EPG enrich failed: ${(err as Error).message}`),
  });

  const deleteItemMut = useMutation({
    mutationFn: (id: string) => api.deleteMetadataItem(id),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['metadata-library'] });
      qc.invalidateQueries({ queryKey: ['metadata-settings'] });
    },
  });

  const handleLookupSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (!lookupTitle.trim()) return;
    lookupMut.mutate(false);
  };

  const settings = settingsQuery.data;
  const libraryItems = libraryQuery.data?.items ?? [];

  return (
    <div className="space-y-6 max-w-7xl mx-auto">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-bold text-white flex items-center gap-2.5">
            <Film className="w-6 h-6 text-amber-400" />
            Content &amp; IMDb Metadata Hub
          </h1>
          <p className="text-sm text-slate-400 mt-1">
            Connect TMDB, Official IMDb Ratings, OMDb, TVMaze, and iTunes to enrich Xtream Codes VOD/Series, Live TV EPG posters &amp; star ratings, and exact Subtitle matching.
          </p>
        </div>

        <div className="flex flex-wrap gap-2 text-xs">
          <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2">
            <div className="text-amber-300 font-semibold flex items-center gap-1">
              <Star className="w-3.5 h-3.5 fill-amber-400 text-amber-400" />
              {(settings?.imdb_dataset_rows ?? 0).toLocaleString()} IMDb Ratings
            </div>
            <div className="text-[11px] text-amber-200/70">Local zero-rate-limit DB</div>
          </div>
          <div className="rounded-lg border border-indigo-500/30 bg-indigo-500/10 px-3 py-2">
            <div className="text-indigo-300 font-semibold">
              {(settings?.cached_metadata_count ?? 0).toLocaleString()} Enriched Titles
            </div>
            <div className="text-[11px] text-indigo-200/70">Cached Movies &amp; Series</div>
          </div>
        </div>
      </div>

      <CatalogThreadsPanel />

      {/* Section 1: Provider Settings & Official IMDb Dataset Sync */}
      <div className="grid grid-cols-1 lg:grid-cols-3 gap-6">
        <div className="lg:col-span-2 rounded-xl border border-slate-800 bg-slate-900/70 p-5 space-y-4">
          <div className="flex items-center justify-between">
            <h2 className="text-sm font-semibold text-white flex items-center gap-2">
              <Database className="w-4 h-4 text-indigo-400" />
              Metadata Providers &amp; Enrichment Rules
            </h2>
            <div className="flex items-center gap-2 text-[11px]">
              <span className={`px-2 py-0.5 rounded-full border ${settings?.has_tmdb_key ? 'border-emerald-500/40 bg-emerald-500/10 text-emerald-300' : 'border-slate-700 bg-slate-800 text-slate-400'}`}>
                TMDB: {settings?.has_tmdb_key ? 'Connected' : 'Optional'}
              </span>
              <span className={`px-2 py-0.5 rounded-full border ${settings?.has_omdb_key ? 'border-emerald-500/40 bg-emerald-500/10 text-emerald-300' : 'border-slate-700 bg-slate-800 text-slate-400'}`}>
                OMDb: {settings?.has_omdb_key ? 'Connected' : 'Optional'}
              </span>
              <span className="px-2 py-0.5 rounded-full border border-sky-500/40 bg-sky-500/10 text-sky-300">
                TVMaze + iTunes: Built-in Free
              </span>
            </div>
          </div>

          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            <div>
              <label className="block text-xs font-medium text-slate-300 mb-1">
                TMDB API Key or Read Access Token (Free)
              </label>
              <div className="flex gap-2">
                <input
                  type="password"
                  value={tmdbKey}
                  onChange={(e) => setTmdbKey(e.target.value)}
                  placeholder={settings?.has_tmdb_key ? '•••••••• (saved — enter new to replace)' : 'Paste TMDB v3 key or v4 Bearer token'}
                  className="flex-1 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white focus:border-indigo-500 focus:outline-none"
                />
                {settings?.has_tmdb_key && (
                  <button
                    type="button"
                    onClick={() => clearKeyMut.mutate('tmdb')}
                    className="rounded-lg border border-rose-500/40 px-2.5 text-xs text-rose-300 hover:bg-rose-500/10"
                  >
                    Clear
                  </button>
                )}
              </div>
              <p className="text-[11px] text-slate-500 mt-1">
                Best for high-res movie/series posters, backdrops, cast, trailers, and official <code className="text-slate-400">imdb_id</code>.
              </p>
            </div>

            <div>
              <label className="block text-xs font-medium text-slate-300 mb-1">
                OMDb API Key (Optional — Rotten Tomatoes &amp; Metacritic)
              </label>
              <div className="flex gap-2">
                <input
                  type="password"
                  value={omdbKey}
                  onChange={(e) => setOmdbKey(e.target.value)}
                  placeholder={settings?.has_omdb_key ? '•••••••• (saved — enter new to replace)' : 'Paste OMDb API key (omdbapi.com)'}
                  className="flex-1 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white focus:border-indigo-500 focus:outline-none"
                />
                {settings?.has_omdb_key && (
                  <button
                    type="button"
                    onClick={() => clearKeyMut.mutate('omdb')}
                    className="rounded-lg border border-rose-500/40 px-2.5 text-xs text-rose-300 hover:bg-rose-500/10"
                  >
                    Clear
                  </button>
                )}
              </div>
              <p className="text-[11px] text-slate-500 mt-1">
                Adds Rotten Tomatoes %, Metacritic scores, and MPAA certifications (PG-13, R, TV-MA).
              </p>
            </div>
          </div>

          {/* Toggles */}
          <div className="grid grid-cols-1 md:grid-cols-2 gap-3 pt-2 border-t border-slate-800">
            <label className="flex items-start gap-2.5 text-xs text-slate-200 cursor-pointer">
              <input
                type="checkbox"
                checked={enableXCEnrichment}
                onChange={(e) => setEnableXCEnrichment(e.target.checked)}
                className="mt-0.5 rounded border-slate-600 bg-slate-950 text-indigo-500"
              />
              <span>
                <strong className="block text-white">Enrich XC VOD &amp; Series API</strong>
                <span className="text-slate-400">Inject posters, IMDb ratings, plots, cast &amp; trailers into TiviMate / UHF / Smarters.</span>
              </span>
            </label>

            <label className="flex items-start gap-2.5 text-xs text-slate-200 cursor-pointer">
              <input
                type="checkbox"
                checked={enableSmartCollections}
                onChange={(e) => setEnableSmartCollections(e.target.checked)}
                className="mt-0.5 rounded border-slate-600 bg-slate-950 text-indigo-500"
              />
              <span>
                <strong className="block text-white">Smart Virtual VOD Collections</strong>
                <span className="text-slate-400">Auto-add “★ IMDb 7.5+ Top Rated” &amp; “✨ New Releases” categories to XC clients.</span>
              </span>
            </label>

            <label className="flex items-start gap-2.5 text-xs text-slate-200 cursor-pointer">
              <input
                type="checkbox"
                checked={enableEPGEnrichment}
                onChange={(e) => setEnableEPGEnrichment(e.target.checked)}
                className="mt-0.5 rounded border-slate-600 bg-slate-950 text-indigo-500"
              />
              <span>
                <strong className="block text-white">Live TV Movie/Show EPG Posters &amp; Ratings</strong>
                <span className="text-slate-400">Emit XMLTV <code className="text-slate-300">&lt;star-rating system="IMDb"&gt;</code> and artwork for Live TV movies &amp; shows.</span>
              </span>
            </label>

            <label className="flex items-start gap-2.5 text-xs text-slate-200 cursor-pointer">
              <input
                type="checkbox"
                checked={enableSubtitleIDMatch}
                onChange={(e) => setEnableSubtitleIDMatch(e.target.checked)}
                className="mt-0.5 rounded border-slate-600 bg-slate-950 text-indigo-500"
              />
              <span>
                <strong className="block text-white">Auto IMDb/TMDB Matching for Subtitles</strong>
                <span className="text-slate-400">Resolve exact <code className="text-slate-300">imdb_id</code> before searching OpenSubtitles / SubDL.</span>
              </span>
            </label>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-4 pt-3 border-t border-slate-800">
            <div className="flex items-center gap-3 text-xs">
              <label className="text-slate-300 font-medium">Minimum XC VOD IMDb Rating:</label>
              <select
                value={minIMDbRating}
                onChange={(e) => setMinIMDbRating(Number(e.target.value))}
                className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white"
              >
                <option value={0}>Show All (No Filter)</option>
                <option value={5.0}>5.0+ Only</option>
                <option value={6.0}>6.0+ Only</option>
                <option value={7.0}>7.0+ Only</option>
                <option value={7.5}>7.5+ Top Rated Only</option>
              </select>
            </div>

            <button
              type="button"
              onClick={() => saveSettingsMut.mutate()}
              disabled={saveSettingsMut.isPending}
              className="inline-flex items-center gap-2 rounded-lg bg-indigo-600 px-4 py-2 text-xs font-semibold text-white hover:bg-indigo-500 disabled:opacity-50"
            >
              {saveSettingsMut.isPending ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <CheckCircle2 className="w-3.5 h-3.5" />}
              Save Settings
            </button>
          </div>

          {settingsMsg && (
            <div className="rounded-lg border border-indigo-500/30 bg-indigo-500/10 px-3 py-2 text-xs text-indigo-200">
              {settingsMsg}
            </div>
          )}
        </div>

        {/* Official IMDb Public Dataset Card */}
        <div className="rounded-xl border border-amber-500/30 bg-slate-900/70 p-5 flex flex-col justify-between space-y-4">
          <div className="space-y-2">
            <div className="flex items-center gap-2 text-sm font-semibold text-amber-300">
              <Star className="w-4 h-4 fill-amber-400 text-amber-400" />
              Official IMDb Ratings Dataset
            </div>
            <p className="text-xs text-slate-300 leading-relaxed">
              Streams IMDb&apos;s official public <code className="text-amber-200">title.ratings.tsv.gz</code> directly into PostgreSQL. Gives instant, zero-rate-limit IMDb scores &amp; vote counts for every title with an IMDb ID — <strong>no API key required</strong>.
            </p>
            <div className="rounded-lg bg-slate-950/80 border border-slate-800 p-3 text-xs space-y-1">
              <div className="flex justify-between">
                <span className="text-slate-400">Ratings Stored:</span>
                <span className="font-semibold text-white">
                  {(settings?.imdb_dataset_rows ?? 0).toLocaleString()}
                </span>
              </div>
              <div className="flex justify-between">
                <span className="text-slate-400">Last Synced:</span>
                <span className="text-slate-300">
                  {settings?.imdb_dataset_synced_at
                    ? new Date(settings.imdb_dataset_synced_at).toLocaleString()
                    : 'Not synced yet'}
                </span>
              </div>
            </div>
          </div>

          <div className="space-y-2.5">
            <div>
              <label className="block text-[11px] text-slate-400 mb-1">
                Minimum IMDb Votes Filter (keeps DB fast &amp; clean)
              </label>
              <select
                value={minVotesSync}
                onChange={(e) => setMinVotesSync(Number(e.target.value))}
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white"
              >
                <option value={1000}>1,000+ votes (~110k popular titles, fastest)</option>
                <option value={500}>500+ votes (~180k movies &amp; shows, recommended)</option>
                <option value={100}>100+ votes (~420k titles)</option>
              </select>
            </div>
            <button
              type="button"
              onClick={() => syncIMDbMut.mutate()}
              disabled={syncIMDbMut.isPending}
              className="w-full inline-flex items-center justify-center gap-2 rounded-lg bg-amber-500 px-4 py-2 text-xs font-bold text-slate-950 hover:bg-amber-400 disabled:opacity-50"
            >
              {syncIMDbMut.isPending ? (
                <>
                  <Loader2 className="w-4 h-4 animate-spin" />
                  Streaming IMDb Dataset...
                </>
              ) : (
                <>
                  <RefreshCw className="w-4 h-4" />
                  Sync Official IMDb Ratings Now
                </>
              )}
            </button>
          </div>
        </div>
      </div>

      {/* Section 2: Instant Content Lookup & Batch Enrichers */}
      <div className="grid grid-cols-1 lg:grid-cols-3 gap-6">
        <div className="lg:col-span-2 rounded-xl border border-slate-800 bg-slate-900/70 p-5 space-y-4">
          <h2 className="text-sm font-semibold text-white flex items-center gap-2">
            <Search className="w-4 h-4 text-emerald-400" />
            Instant Lookup &amp; Dirty IPTV Title Tester
          </h2>
          <form onSubmit={handleLookupSubmit} className="flex flex-wrap gap-2">
            <input
              type="text"
              value={lookupTitle}
              onChange={(e) => setLookupTitle(e.target.value)}
              placeholder="e.g. EN | Inception (2010) 4K FHD  or  Breaking Bad S01E01"
              className="flex-1 min-w-[220px] rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white focus:border-indigo-500 focus:outline-none"
            />
            <select
              value={lookupType}
              onChange={(e) => setLookupType(e.target.value as 'auto' | 'movie' | 'series')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
            >
              <option value="auto">Auto Detect</option>
              <option value="movie">Movie</option>
              <option value="series">TV Series</option>
            </select>
            <button
              type="submit"
              disabled={lookupMut.isPending}
              className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 px-4 py-2 text-xs font-semibold text-white hover:bg-emerald-500 disabled:opacity-50"
            >
              {lookupMut.isPending ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Sparkles className="w-3.5 h-3.5" />}
              Lookup
            </button>
            <button
              type="button"
              onClick={() => lookupMut.mutate(true)}
              disabled={lookupMut.isPending}
              className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3 py-2 text-xs text-slate-200 hover:bg-slate-700 disabled:opacity-50"
              title="Bypass local cache and re-fetch from upstream providers"
            >
              <RefreshCw className="w-3.5 h-3.5" />
              Refresh
            </button>
          </form>

          {lookupErr && (
            <div className="rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-200">
              {lookupErr}
            </div>
          )}

          {lookupResult && (
            <div className="rounded-xl border border-slate-700/80 bg-slate-950/80 p-4 flex flex-col sm:flex-row gap-4">
              {lookupResult.metadata.poster_url ? (
                <img
                  src={lookupResult.metadata.poster_url}
                  alt={lookupResult.metadata.title}
                  className="w-28 h-40 object-cover rounded-lg border border-slate-700 shrink-0"
                />
              ) : (
                <div className="w-28 h-40 rounded-lg border border-slate-800 bg-slate-900 flex items-center justify-center text-slate-600 shrink-0">
                  <Film className="w-8 h-8" />
                </div>
              )}
              <div className="flex-1 min-w-0 space-y-2">
                <div className="flex flex-wrap items-center gap-2">
                  <h3 className="text-base font-bold text-white">
                    {lookupResult.metadata.title}
                    {lookupResult.metadata.release_year > 0 && (
                      <span className="text-slate-400 font-normal ml-1.5">
                        ({lookupResult.metadata.release_year})
                      </span>
                    )}
                  </h3>
                  <span className="px-2 py-0.5 rounded bg-slate-800 text-[10px] uppercase tracking-wider text-slate-300">
                    {lookupResult.metadata.media_type}
                  </span>
                  <span className="px-2 py-0.5 rounded bg-indigo-500/20 text-[10px] text-indigo-300">
                    via {lookupResult.metadata.source_provider}
                    {lookupResult.metadata.from_cache ? ' (cached)' : ''}
                  </span>
                </div>

                <div className="flex flex-wrap items-center gap-2 text-xs">
                  {lookupResult.metadata.imdb_rating ? (
                    <span className="inline-flex items-center gap-1 rounded-md bg-amber-500/20 border border-amber-500/30 px-2 py-0.5 text-amber-300 font-semibold">
                      <Star className="w-3 h-3 fill-amber-400 text-amber-400" />
                      IMDb {lookupResult.metadata.imdb_rating.toFixed(1)}/10
                      {lookupResult.metadata.imdb_votes
                        ? ` (${lookupResult.metadata.imdb_votes.toLocaleString()})`
                        : ''}
                    </span>
                  ) : null}
                  {lookupResult.metadata.tmdb_rating ? (
                    <span className="rounded-md bg-sky-500/20 border border-sky-500/30 px-2 py-0.5 text-sky-300">
                      TMDB {lookupResult.metadata.tmdb_rating.toFixed(1)}
                    </span>
                  ) : null}
                  {lookupResult.metadata.rotten_tomatoes && (
                    <span className="rounded-md bg-rose-500/20 border border-rose-500/30 px-2 py-0.5 text-rose-300">
                      RT {lookupResult.metadata.rotten_tomatoes}
                    </span>
                  )}
                  {lookupResult.metadata.metacritic && (
                    <span className="rounded-md bg-emerald-500/20 border border-emerald-500/30 px-2 py-0.5 text-emerald-300">
                      Meta {lookupResult.metadata.metacritic}
                    </span>
                  )}
                  {lookupResult.metadata.content_rating && (
                    <span className="rounded-md bg-slate-800 px-2 py-0.5 text-slate-300">
                      {lookupResult.metadata.content_rating}
                    </span>
                  )}
                  {lookupResult.metadata.imdb_id && (
                    <a
                      href={`https://www.imdb.com/title/${lookupResult.metadata.imdb_id}/`}
                      target="_blank"
                      rel="noreferrer"
                      className="inline-flex items-center gap-1 text-amber-300 hover:underline"
                    >
                      {lookupResult.metadata.imdb_id}
                      <ExternalLink className="w-3 h-3" />
                    </a>
                  )}
                </div>

                {lookupResult.metadata.overview && (
                  <p className="text-xs text-slate-300 line-clamp-3 leading-relaxed">
                    {lookupResult.metadata.overview}
                  </p>
                )}

                <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-slate-400">
                  {lookupResult.metadata.genres?.length > 0 && (
                    <span>Genres: {lookupResult.metadata.genres.join(', ')}</span>
                  )}
                  {lookupResult.metadata.director && (
                    <span>Director: {lookupResult.metadata.director}</span>
                  )}
                  {lookupResult.metadata.cast_names?.length > 0 && (
                    <span>Cast: {lookupResult.metadata.cast_names.slice(0, 4).join(', ')}</span>
                  )}
                  {lookupResult.metadata.trailer_url && (
                    <a
                      href={lookupResult.metadata.trailer_url}
                      target="_blank"
                      rel="noreferrer"
                      className="text-indigo-400 hover:underline inline-flex items-center gap-1"
                    >
                      Watch Trailer <ExternalLink className="w-3 h-3" />
                    </a>
                  )}
                </div>
              </div>
            </div>
          )}
        </div>

        {/* Batch Enricher Card */}
        <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-5 space-y-4">
          <h2 className="text-sm font-semibold text-white flex items-center gap-2">
            <Wand2 className="w-4 h-4 text-purple-400" />
            One-Click Batch Enrichers
          </h2>

          {/* Batch Enrich XC VOD/Series */}
          <div className="space-y-2 pb-4 border-b border-slate-800">
            <div className="text-xs font-medium text-slate-200 flex items-center gap-1.5">
              <Film className="w-3.5 h-3.5 text-amber-400" />
              Enrich XC VOD / Series Catalog
            </div>
            {xcSources.length === 0 ? (
              <p className="text-[11px] text-slate-500">
                Add an Xtream Codes (XC) source in IPTV Sources to batch-enrich its Movies &amp; Series.
              </p>
            ) : (
              <>
                <select
                  value={selectedSourceId}
                  onChange={(e) => setSelectedSourceId(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white"
                >
                  {xcSources.map((s) => (
                    <option key={s.id} value={s.id}>
                      {s.name}
                    </option>
                  ))}
                </select>
                <div className="flex gap-2">
                  <select
                    value={vodEnrichType}
                    onChange={(e) => setVodEnrichType(e.target.value as 'movie' | 'series')}
                    className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white"
                  >
                    <option value="movie">Movies</option>
                    <option value="series">TV Series</option>
                  </select>
                  <button
                    type="button"
                    onClick={() => enrichVODMut.mutate()}
                    disabled={enrichVODMut.isPending}
                    className="flex-1 inline-flex items-center justify-center gap-1.5 rounded-lg bg-purple-600 px-3 py-1.5 text-xs font-semibold text-white hover:bg-purple-500 disabled:opacity-50"
                  >
                    {enrichVODMut.isPending ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Sparkles className="w-3.5 h-3.5" />}
                    Enrich Top 25
                  </button>
                </div>
              </>
            )}
          </div>

          {/* Batch Enrich Live TV Guide Posters + IMDb Ratings */}
          <div className="space-y-2">
            <div className="text-xs font-medium text-slate-200 flex items-center gap-1.5">
              <Tv className="w-3.5 h-3.5 text-sky-400" />
              Enrich Live TV EPG Posters &amp; Ratings
            </div>
            {layouts.length === 0 ? (
              <p className="text-[11px] text-slate-500">Create a layout first to enrich its Live TV guide.</p>
            ) : (
              <>
                <select
                  value={selectedLayoutId}
                  onChange={(e) => setSelectedLayoutId(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white"
                >
                  {layouts.map((l) => (
                    <option key={l.id} value={l.id}>
                      {l.name}
                    </option>
                  ))}
                </select>
                <button
                  type="button"
                  onClick={() => enrichEPGMut.mutate()}
                  disabled={enrichEPGMut.isPending}
                  className="w-full inline-flex items-center justify-center gap-1.5 rounded-lg bg-sky-600 px-3 py-2 text-xs font-semibold text-white hover:bg-sky-500 disabled:opacity-50"
                >
                  {enrichEPGMut.isPending ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Wand2 className="w-3.5 h-3.5" />}
                  Enrich Upcoming Live Movies &amp; Shows
                </button>
              </>
            )}
          </div>

          {batchMsg && (
            <div className="rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-200">
              {batchMsg}
            </div>
          )}
        </div>
      </div>

      {/* Section 3: Cached Content Metadata Library */}
      <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-5 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <h2 className="text-sm font-semibold text-white">
            Cached Content Library ({libraryItems.length})
          </h2>
          <div className="flex flex-wrap items-center gap-2">
            <input
              type="text"
              value={libQuery}
              onChange={(e) => setLibQuery(e.target.value)}
              placeholder="Search title or tt-ID..."
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-1.5 text-xs text-white focus:border-indigo-500 focus:outline-none"
            />
            <select
              value={libType}
              onChange={(e) => setLibType(e.target.value as '' | 'movie' | 'series')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white"
            >
              <option value="">All Types</option>
              <option value="movie">Movies</option>
              <option value="series">TV Series</option>
            </select>
            <select
              value={libMinRating}
              onChange={(e) => setLibMinRating(Number(e.target.value))}
              className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white"
            >
              <option value={0}>Any Rating</option>
              <option value={6}>6.0+ ★</option>
              <option value={7}>7.0+ ★</option>
              <option value={7.5}>7.5+ ★</option>
              <option value={8}>8.0+ ★</option>
            </select>
          </div>
        </div>

        {libraryItems.length === 0 ? (
          <div className="text-center py-10 text-xs text-slate-400">
            No cached metadata yet. Use the <strong>Instant Lookup</strong> tester or <strong>Batch Enrichers</strong> above to populate posters &amp; IMDb ratings!
          </div>
        ) : (
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3">
            {libraryItems.map((item) => (
              <div
                key={item.id}
                className="rounded-lg border border-slate-800 bg-slate-950/70 p-3 flex gap-3 hover:border-slate-700 transition"
              >
                {item.poster_url ? (
                  <img
                    src={item.poster_url}
                    alt={item.title}
                    className="w-16 h-24 object-cover rounded border border-slate-800 shrink-0"
                  />
                ) : (
                  <div className="w-16 h-24 rounded border border-slate-800 bg-slate-900 flex items-center justify-center text-slate-600 shrink-0">
                    <Film className="w-5 h-5" />
                  </div>
                )}
                <div className="flex-1 min-w-0 space-y-1">
                  <div className="flex items-start justify-between gap-2">
                    <div className="text-xs font-semibold text-white truncate">
                      {item.title}
                      {item.release_year > 0 ? ` (${item.release_year})` : ''}
                    </div>
                    <button
                      type="button"
                      onClick={() => deleteItemMut.mutate(item.id)}
                      className="text-slate-500 hover:text-rose-400 shrink-0"
                      title="Remove from cache"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  </div>

                  <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
                    <span className="px-1.5 py-0.5 rounded bg-slate-800 text-slate-300 uppercase text-[10px]">
                      {item.media_type}
                    </span>
                    {item.imdb_rating ? (
                      <span className="inline-flex items-center gap-0.5 text-amber-300 font-semibold">
                        <Star className="w-3 h-3 fill-amber-400 text-amber-400" />
                        {item.imdb_rating.toFixed(1)}
                      </span>
                    ) : item.tmdb_rating ? (
                      <span className="text-sky-300">TMDB {item.tmdb_rating.toFixed(1)}</span>
                    ) : null}
                    {item.rotten_tomatoes && (
                      <span className="text-rose-300">RT {item.rotten_tomatoes}</span>
                    )}
                    {item.imdb_id && (
                      <span className="text-slate-500 font-mono text-[10px]">{item.imdb_id}</span>
                    )}
                  </div>

                  {item.overview && (
                    <p className="text-[11px] text-slate-400 line-clamp-2">{item.overview}</p>
                  )}
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
