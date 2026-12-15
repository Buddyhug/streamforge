import { FormEvent, useEffect, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Check,
  Copy,
  Download,
  Film,
  Languages,
  Play,
  Save,
  Search,
  Sparkles,
  Subtitles,
  Trash2,
  Upload,
} from 'lucide-react';
import { api } from '../api/client';
import type { SubtitleSearchHit, SubtitleTrack, VODMovieItem } from '../types/api';
import { ChannelPlayerModal } from '../components/player/ChannelPlayerModal';

export function SubtitlesPage() {
  const qc = useQueryClient();

  // Provider settings state
  const [provider, setProvider] = useState<'opensubtitles' | 'subdl'>('opensubtitles');
  const [apiKey, setApiKey] = useState('');
  const [defaultLang, setDefaultLang] = useState('en');
  const [autoInjectHLS, setAutoInjectHLS] = useState(true);
  const [settingsMsg, setSettingsMsg] = useState<string | null>(null);

  // VOD browser state
  const [selectedSourceId, setSelectedSourceId] = useState('');
  const [vodSearch, setVodSearch] = useState('');

  // Subtitle finder state
  const [mediaType, setMediaType] = useState<'movie' | 'episode'>('movie');
  const [externalMediaId, setExternalMediaId] = useState('');
  const [mediaTitle, setMediaTitle] = useState('');
  const [seasonNum, setSeasonNum] = useState('');
  const [episodeNum, setEpisodeNum] = useState('');
  const [searchLang, setSearchLang] = useState('en');
  const [searchResults, setSearchResults] = useState<SubtitleSearchHit[]>([]);
  const [finderMsg, setFinderMsg] = useState<{ ok: boolean; text: string } | null>(null);

  // Upload state
  const [uploadLang, setUploadLang] = useState('en');

  // Attached list filter & translate state
  const [libraryFilterQ, setLibraryFilterQ] = useState('');
  const [libraryFilterLang, setLibraryFilterLang] = useState('');
  const [translateTargetLang, setTranslateTargetLang] = useState('es');
  const [copiedId, setCopiedId] = useState<string | null>(null);

  // VOD Web Player modal state
  const [playingVOD, setPlayingVOD] = useState<{
    title: string;
    streamUrl: string;
    isHls: boolean;
    subtitles: SubtitleTrack[];
  } | null>(null);

  const settingsQuery = useQuery({
    queryKey: ['subtitle-settings'],
    queryFn: api.getSubtitleSettings,
  });

  useEffect(() => {
    if (settingsQuery.data) {
      setProvider(settingsQuery.data.provider);
      setDefaultLang(settingsQuery.data.default_languages[0] ?? 'en');
      setAutoInjectHLS(settingsQuery.data.auto_inject_hls);
    }
  }, [settingsQuery.data]);

  const languagesQuery = useQuery({
    queryKey: ['languages'],
    queryFn: api.listLanguages,
  });

  const sourcesQuery = useQuery({
    queryKey: ['sources'],
    queryFn: api.listSources,
  });

  const xcSources = (sourcesQuery.data?.sources ?? []).filter((s) => s.source_type === 'xc_api');
  const activeSourceId = selectedSourceId || xcSources[0]?.id || '';

  const vodQuery = useQuery({
    queryKey: ['source-vod', activeSourceId, vodSearch],
    queryFn: () => api.listSourceVOD(activeSourceId, { q: vodSearch || undefined }),
    enabled: Boolean(activeSourceId),
  });

  const subtitlesQuery = useQuery({
    queryKey: ['subtitles-list', libraryFilterQ, libraryFilterLang],
    queryFn: () =>
      api.listSubtitles({
        q: libraryFilterQ || undefined,
        lang: libraryFilterLang || undefined,
      }),
  });

  const saveSettingsMutation = useMutation({
    mutationFn: () =>
      api.updateSubtitleSettings({
        provider,
        api_key: apiKey.trim() !== '' ? apiKey.trim() : undefined,
        default_languages: [defaultLang],
        auto_inject_hls: autoInjectHLS,
      }),
    onSuccess: () => {
      setApiKey('');
      setSettingsMsg('Subtitle provider settings saved securely.');
      void qc.invalidateQueries({ queryKey: ['subtitle-settings'] });
    },
    onError: (err) => setSettingsMsg(err instanceof Error ? err.message : 'Save failed'),
  });

  const searchMutation = useMutation({
    mutationFn: () =>
      api.searchSubtitles({
        query: mediaTitle,
        season: seasonNum ? Number(seasonNum) : undefined,
        episode: episodeNum ? Number(episodeNum) : undefined,
        languages: searchLang ? [searchLang] : undefined,
      }),
    onSuccess: (res) => {
      setSearchResults(res.results);
      setFinderMsg({
        ok: true,
        text: `Found ${res.total} subtitle(s) via ${res.provider} for "${res.parsed.title}"${
          res.parsed.year ? ` (${res.parsed.year})` : ''
        }.`,
      });
    },
    onError: (err) => {
      setSearchResults([]);
      setFinderMsg({ ok: false, text: err instanceof Error ? err.message : 'Search failed' });
    },
  });

  const attachMutation = useMutation({
    mutationFn: (hit: SubtitleSearchHit) =>
      api.attachSubtitle({
        source_id: activeSourceId || undefined,
        media_type: mediaType,
        external_media_id:
          externalMediaId.trim() || mediaTitle.trim().toLowerCase().replace(/[^a-z0-9]+/g, '-'),
        media_title: mediaTitle.trim() || hit.release_name,
        season_num: seasonNum ? Number(seasonNum) : undefined,
        episode_num: episodeNum ? Number(episodeNum) : undefined,
        language: hit.language || searchLang || 'en',
        language_name: hit.language_name || hit.language,
        provider: hit.provider,
        file_id: hit.file_id,
        download_url: hit.download_url,
      }),
    onSuccess: (saved) => {
      setFinderMsg({
        ok: true,
        text: `Attached ${saved.language_name} subtitles (${saved.cue_count} cues) to "${saved.media_title}"! Ready for Web Player CC & HLS injection.`,
      });
      void qc.invalidateQueries({ queryKey: ['subtitles-list'] });
      void qc.invalidateQueries({ queryKey: ['source-vod'] });
    },
    onError: (err) => setFinderMsg({ ok: false, text: err instanceof Error ? err.message : 'Attach failed' }),
  });

  const uploadMutation = useMutation({
    mutationFn: (file: File) =>
      api.uploadSubtitle({
        file,
        source_id: activeSourceId || undefined,
        media_type: mediaType,
        external_media_id:
          externalMediaId.trim() || mediaTitle.trim().toLowerCase().replace(/[^a-z0-9]+/g, '-') || file.name,
        media_title: mediaTitle.trim() || file.name.replace(/\.(srt|vtt)$/i, ''),
        language: uploadLang,
      }),
    onSuccess: (saved) => {
      setFinderMsg({
        ok: true,
        text: `Uploaded & converted "${saved.media_title}" (${saved.language_name}, ${saved.cue_count} cues) to VTT + SRT + HLS playlist!`,
      });
      void qc.invalidateQueries({ queryKey: ['subtitles-list'] });
      void qc.invalidateQueries({ queryKey: ['source-vod'] });
    },
    onError: (err) => setFinderMsg({ ok: false, text: err instanceof Error ? err.message : 'Upload failed' }),
  });

  const translateMutation = useMutation({
    mutationFn: (sub: SubtitleTrack) => {
      const langObj = (languagesQuery.data?.languages ?? []).find((l) => l.code === translateTargetLang);
      return api.translateSubtitle(sub.id, translateTargetLang, langObj?.name ?? translateTargetLang.toUpperCase());
    },
    onSuccess: (saved) => {
      setFinderMsg({
        ok: true,
        text: `AI translated "${saved.media_title}" into ${saved.language_name} (${saved.cue_count} cues)!`,
      });
      void qc.invalidateQueries({ queryKey: ['subtitles-list'] });
      void qc.invalidateQueries({ queryKey: ['source-vod'] });
    },
    onError: (err) => setFinderMsg({ ok: false, text: err instanceof Error ? err.message : 'AI translation failed' }),
  });

  const deleteMutation = useMutation({
    mutationFn: (id: string) => api.deleteSubtitle(id),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['subtitles-list'] });
      void qc.invalidateQueries({ queryKey: ['source-vod'] });
    },
  });

  const handlePlayVOD = async (movie: VODMovieItem) => {
    try {
      const res = await api.previewSourceVOD(activeSourceId, movie.stream_id, movie.container_extension);
      setPlayingVOD({
        title: movie.name,
        streamUrl: res.stream_url,
        isHls: res.is_hls,
        subtitles: res.subtitles,
      });
    } catch (err) {
      setFinderMsg({ ok: false, text: err instanceof Error ? err.message : 'Failed to open VOD player' });
    }
  };

  const selectVODForFinder = (movie: VODMovieItem) => {
    setMediaType('movie');
    setExternalMediaId(movie.stream_id);
    setMediaTitle(movie.name);
    setSeasonNum(movie.parsed.season ? String(movie.parsed.season) : '');
    setEpisodeNum(movie.parsed.episode ? String(movie.parsed.episode) : '');
    setSearchResults([]);
  };

  const handleSearchSubmit = (e: FormEvent) => {
    e.preventDefault();
    setFinderMsg(null);
    searchMutation.mutate();
  };

  const copyAbsoluteUrl = (id: string, relPath: string) => {
    navigator.clipboard.writeText(window.location.origin + relPath).catch(() => {});
    setCopiedId(id);
    window.setTimeout(() => setCopiedId(null), 1500);
  };

  const languages = languagesQuery.data?.languages ?? [];
  const attachedSubtitles = subtitlesQuery.data?.subtitles ?? [];

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-2xl font-bold text-white flex items-center gap-2">
          <Subtitles className="w-6 h-6 text-indigo-400" />
          Subtitles &amp; VOD Studio
        </h2>
        <p className="text-sm text-slate-400">
          Search OpenSubtitles / SubDL, upload `.srt`/`.vtt` files, AI-translate subtitles into any language, watch VOD with live CC captions, and auto-inject subtitle tracks into proxied HLS streams.
        </p>
      </div>

      {/* 1. Provider Settings */}
      <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="text-sm font-semibold text-white">Subtitle Provider Settings</div>
          {settingsQuery.data?.has_api_key && (
            <span className="rounded-full bg-emerald-500/15 border border-emerald-500/30 px-2.5 py-0.5 text-[11px] text-emerald-300">
              API Key Configured (AES-256 Encrypted)
            </span>
          )}
        </div>

        <div className="grid grid-cols-1 md:grid-cols-4 gap-3 text-xs">
          <select
            value={provider}
            onChange={(e) => setProvider(e.target.value as 'opensubtitles' | 'subdl')}
            className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
          >
            <option value="opensubtitles">OpenSubtitles.com REST API</option>
            <option value="subdl">SubDL API</option>
          </select>

          <input
            type="password"
            value={apiKey}
            onChange={(e) => setApiKey(e.target.value)}
            placeholder={
              settingsQuery.data?.has_api_key
                ? 'API key saved (leave blank to keep)'
                : 'Paste free OpenSubtitles / SubDL API key'
            }
            className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
          />

          <select
            value={defaultLang}
            onChange={(e) => setDefaultLang(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
          >
            {languages.map((l) => (
              <option key={l.code} value={l.code}>
                Default: {l.name}
              </option>
            ))}
          </select>

          <button
            type="button"
            onClick={() => saveSettingsMutation.mutate()}
            disabled={saveSettingsMutation.isPending}
            className="inline-flex items-center justify-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3.5 py-2 font-semibold text-white"
          >
            <Save className="w-3.5 h-3.5" />
            Save Settings
          </button>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
          <label className="inline-flex items-center gap-2 text-slate-300 cursor-pointer">
            <input
              type="checkbox"
              checked={autoInjectHLS}
              onChange={(e) => setAutoInjectHLS(e.target.checked)}
            />
            Auto-inject <code className="text-indigo-300">#EXT-X-MEDIA:TYPE=SUBTITLES</code> into proxied HLS `.m3u8` VOD streams
          </label>
          {settingsMsg && <span className="text-emerald-300">{settingsMsg}</span>}
        </div>
      </div>

      {/* 2. Finder + Upload + XC VOD Browser */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        {/* Left: Subtitle Finder & Local .SRT/.VTT Uploader */}
        <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-4">
          <h3 className="text-sm font-semibold text-white flex items-center gap-2">
            <Search className="w-4 h-4 text-indigo-400" />
            Find or Upload Subtitles
          </h3>

          <form onSubmit={handleSearchSubmit} className="space-y-3 text-xs">
            <div className="grid grid-cols-3 gap-2">
              <select
                value={mediaType}
                onChange={(e) => setMediaType(e.target.value as 'movie' | 'episode')}
                className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
              >
                <option value="movie">Movie (VOD)</option>
                <option value="episode">Series Episode</option>
              </select>
              <input
                type="text"
                value={externalMediaId}
                onChange={(e) => setExternalMediaId(e.target.value)}
                placeholder="XC VOD / Episode ID (optional)"
                className="col-span-2 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
              />
            </div>

            <div className="flex gap-2">
              <input
                type="text"
                required
                value={mediaTitle}
                onChange={(e) => setMediaTitle(e.target.value)}
                placeholder="Movie or Show Title (e.g. Inception 2010 or Breaking Bad S01E05)"
                className="flex-1 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
              />
              <select
                value={searchLang}
                onChange={(e) => setSearchLang(e.target.value)}
                className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
              >
                {languages.map((l) => (
                  <option key={l.code} value={l.code}>
                    {l.name}
                  </option>
                ))}
              </select>
            </div>

            {mediaType === 'episode' && (
              <div className="grid grid-cols-2 gap-2">
                <input
                  type="number"
                  min={1}
                  value={seasonNum}
                  onChange={(e) => setSeasonNum(e.target.value)}
                  placeholder="Season # (e.g. 1)"
                  className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-1.5 text-white"
                />
                <input
                  type="number"
                  min={1}
                  value={episodeNum}
                  onChange={(e) => setEpisodeNum(e.target.value)}
                  placeholder="Episode # (e.g. 5)"
                  className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-1.5 text-white"
                />
              </div>
            )}

            <div className="flex flex-wrap items-center gap-2">
              <button
                type="submit"
                disabled={searchMutation.isPending}
                className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 px-3.5 py-2 font-semibold text-white"
              >
                <Search className="w-3.5 h-3.5" />
                {searchMutation.isPending ? 'Searching...' : 'Search Subtitles'}
              </button>

              <div className="flex items-center gap-1.5 ml-auto">
                <select
                  value={uploadLang}
                  onChange={(e) => setUploadLang(e.target.value)}
                  className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-white"
                  title="Language of uploaded subtitle file"
                >
                  {languages.map((l) => (
                    <option key={l.code} value={l.code}>
                      {l.code.toUpperCase()}
                    </option>
                  ))}
                </select>
                <label className="inline-flex items-center gap-1.5 rounded-lg border border-dashed border-slate-700 bg-slate-950 hover:border-indigo-500 px-3 py-1.5 text-slate-300 cursor-pointer">
                  <Upload className="w-3.5 h-3.5 text-emerald-400" />
                  {uploadMutation.isPending ? 'Uploading...' : 'Upload .SRT / .VTT'}
                  <input
                    type="file"
                    accept=".srt,.vtt,text/plain,text/vtt"
                    className="hidden"
                    onChange={(e) => {
                      const f = e.target.files?.[0];
                      if (f) uploadMutation.mutate(f);
                      e.target.value = '';
                    }}
                  />
                </label>
              </div>
            </div>
          </form>

          {finderMsg && (
            <div
              className={`text-xs rounded-lg px-3 py-2 border ${
                finderMsg.ok
                  ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-300'
                  : 'border-rose-500/30 bg-rose-500/10 text-rose-300'
              }`}
            >
              {finderMsg.text}
            </div>
          )}

          {searchResults.length > 0 && (
            <div className="max-h-60 overflow-y-auto rounded-lg border border-slate-800 bg-slate-950 divide-y divide-slate-800/80">
              {searchResults.map((hit) => (
                <div
                  key={`${hit.provider}-${hit.file_id}`}
                  className="flex items-center justify-between gap-2 px-3 py-2 text-xs"
                >
                  <div className="min-w-0">
                    <div className="font-medium text-white truncate">{hit.release_name}</div>
                    <div className="text-[11px] text-slate-400">
                      {hit.language_name} • {hit.download_count.toLocaleString()} downloads
                      {hit.hearing_impaired ? ' • HI/CC' : ''}
                    </div>
                  </div>
                  <button
                    type="button"
                    onClick={() => attachMutation.mutate(hit)}
                    disabled={attachMutation.isPending}
                    className="shrink-0 rounded-md bg-emerald-600 hover:bg-emerald-500 px-2.5 py-1 text-[11px] font-semibold text-white"
                  >
                    Attach
                  </button>
                </div>
              ))}
            </div>
          )}
        </div>

        {/* Right: Upstream Xtream Codes VOD Movie Browser */}
        <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="text-sm font-semibold text-white flex items-center gap-2">
              <Film className="w-4 h-4 text-emerald-400" />
              XC Provider VOD Movies
            </h3>
            <div className="flex items-center gap-2">
              <select
                value={activeSourceId}
                onChange={(e) => setSelectedSourceId(e.target.value)}
                className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white"
              >
                {xcSources.length === 0 && <option value="">No XC source connected</option>}
                {xcSources.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.name}
                  </option>
                ))}
              </select>
              <input
                type="text"
                value={vodSearch}
                onChange={(e) => setVodSearch(e.target.value)}
                placeholder="Filter VOD movies..."
                className="w-40 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white"
              />
            </div>
          </div>

          {!activeSourceId ? (
            <div className="rounded-lg border border-dashed border-slate-800 p-8 text-center text-xs text-slate-500">
              Connect an Xtream Codes (XC API) source in <strong>IPTV Sources</strong> to browse your provider&apos;s VOD library here—or use the Finder / Uploader on the left for any movie or show.
            </div>
          ) : vodQuery.isLoading ? (
            <div className="p-8 text-center text-xs text-slate-400">Loading upstream VOD movies...</div>
          ) : (vodQuery.data?.movies ?? []).length === 0 ? (
            <div className="rounded-lg border border-dashed border-slate-800 p-8 text-center text-xs text-slate-500">
              No VOD movies matched your filter.
            </div>
          ) : (
            <div className="max-h-72 overflow-y-auto rounded-lg border border-slate-800 bg-slate-950 divide-y divide-slate-800/80">
              {(vodQuery.data?.movies ?? []).map((m) => (
                <div key={m.stream_id} className="flex items-center justify-between gap-2 px-3 py-2 text-xs">
                  <div className="flex items-center gap-2.5 min-w-0">
                    {m.stream_icon && (
                      <img
                        src={m.stream_icon}
                        alt=""
                        className="h-10 w-7 rounded object-cover shrink-0 border border-slate-800"
                      />
                    )}
                    <div className="min-w-0">
                      <div className="font-medium text-white truncate">{m.name}</div>
                      <div className="flex flex-wrap items-center gap-1.5 text-[10px] text-slate-400">
                        <span className="font-mono">ID: {m.stream_id}</span>
                        <span>• .{m.container_extension}</span>
                        {m.subtitles.map((s) => (
                          <span
                            key={s.id}
                            className="rounded bg-emerald-500/15 border border-emerald-500/30 px-1 text-emerald-300 uppercase"
                          >
                            CC:{s.language}
                          </span>
                        ))}
                      </div>
                    </div>
                  </div>

                  <div className="flex items-center gap-1.5 shrink-0">
                    <button
                      type="button"
                      onClick={() => selectVODForFinder(m)}
                      className="rounded-md bg-slate-800 hover:bg-slate-700 px-2 py-1 text-[11px] text-indigo-300"
                    >
                      Find CC
                    </button>
                    <button
                      type="button"
                      onClick={() => handlePlayVOD(m)}
                      className="inline-flex items-center gap-1 rounded-md bg-indigo-600 hover:bg-indigo-500 px-2 py-1 text-[11px] font-medium text-white"
                    >
                      <Play className="w-3 h-3 fill-current" />
                      Play
                    </button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>

      {/* 3. Attached Subtitles Library + AI Subtitle Translator */}
      <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-white flex items-center gap-2">
            <Languages className="w-4 h-4 text-violet-400" />
            Attached Subtitles Library ({attachedSubtitles.length})
          </h3>
          <div className="flex flex-wrap items-center gap-2 text-xs">
            <div className="flex items-center gap-1.5 rounded-lg border border-violet-500/30 bg-violet-500/10 px-2.5 py-1 text-violet-200">
              <Sparkles className="w-3.5 h-3.5 text-violet-400" />
              <span>AI Translate to:</span>
              <select
                value={translateTargetLang}
                onChange={(e) => setTranslateTargetLang(e.target.value)}
                className="bg-transparent text-white font-semibold focus:outline-none"
              >
                {languages.map((l) => (
                  <option key={l.code} value={l.code} className="bg-slate-900">
                    {l.name}
                  </option>
                ))}
              </select>
            </div>

            <select
              value={libraryFilterLang}
              onChange={(e) => setLibraryFilterLang(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
            >
              <option value="">All Languages</option>
              {languages.map((l) => (
                <option key={l.code} value={l.code}>
                  {l.name}
                </option>
              ))}
            </select>

            <input
              type="text"
              value={libraryFilterQ}
              onChange={(e) => setLibraryFilterQ(e.target.value)}
              placeholder="Filter attached subtitles..."
              className="w-48 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
            />
          </div>
        </div>

        {attachedSubtitles.length === 0 ? (
          <div className="rounded-lg border border-dashed border-slate-800 p-8 text-center text-xs text-slate-500">
            No subtitles attached yet. Search OpenSubtitles / SubDL or upload any `.srt` / `.vtt` file above.
          </div>
        ) : (
          <div className="divide-y divide-slate-800 rounded-lg border border-slate-800 bg-slate-950/70">
            {attachedSubtitles.map((sub) => (
              <div
                key={sub.id}
                className="flex flex-wrap items-center justify-between gap-3 px-4 py-2.5 text-xs"
              >
                <div className="min-w-0">
                  <div className="flex items-center gap-2">
                    <span className="rounded bg-indigo-500/20 border border-indigo-500/30 px-1.5 py-0.5 text-[10px] font-mono uppercase text-indigo-300">
                      {sub.language}
                    </span>
                    <span className="font-semibold text-white truncate">{sub.media_title}</span>
                    <span className="rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-slate-400">
                      {sub.provider}
                    </span>
                  </div>
                  <div className="text-[11px] text-slate-500 mt-0.5">
                    {sub.media_type.toUpperCase()} ID: <code className="text-slate-300">{sub.external_media_id}</code> •{' '}
                    {sub.cue_count} cues • {sub.language_name}
                  </div>
                </div>

                <div className="flex flex-wrap items-center gap-1.5">
                  <button
                    type="button"
                    onClick={() => translateMutation.mutate(sub)}
                    disabled={translateMutation.isPending}
                    className="inline-flex items-center gap-1 rounded-md border border-violet-500/40 bg-violet-500/15 hover:bg-violet-500/25 px-2.5 py-1 text-[11px] font-medium text-violet-200"
                    title="Translate this subtitle file using your AI Studio provider"
                  >
                    <Sparkles className="w-3 h-3" />
                    AI Translate
                  </button>
                  <a
                    href={sub.srt_url}
                    className="inline-flex items-center gap-1 rounded-md bg-slate-800 hover:bg-slate-700 px-2.5 py-1 text-[11px] text-slate-200"
                  >
                    <Download className="w-3 h-3" />
                    .SRT
                  </a>
                  <button
                    type="button"
                    onClick={() => copyAbsoluteUrl(sub.id, sub.vtt_url)}
                    className="inline-flex items-center gap-1 rounded-md bg-slate-800 hover:bg-slate-700 px-2.5 py-1 text-[11px] text-emerald-300"
                    title="Copy direct WebVTT subtitle URL for VLC / Kodi / external players"
                  >
                    {copiedId === sub.id ? <Check className="w-3 h-3" /> : <Copy className="w-3 h-3" />}
                    {copiedId === sub.id ? 'Copied' : 'VTT URL'}
                  </button>
                  <button
                    type="button"
                    onClick={() => deleteMutation.mutate(sub.id)}
                    className="p-1 text-slate-500 hover:text-rose-400"
                    title="Delete subtitle"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      {playingVOD && (
        <ChannelPlayerModal
          channelName={playingVOD.title}
          directStream={{
            streamUrl: playingVOD.streamUrl,
            isHls: playingVOD.isHls,
            subtitles: playingVOD.subtitles,
          }}
          onClose={() => setPlayingVOD(null)}
        />
      )}
    </div>
  );
}
