import { useEffect, useRef, useState } from 'react';
import { useMutation, useQuery } from '@tanstack/react-query';
import {
  ChevronLeft,
  ChevronRight,
  Clapperboard,
  Film,
  Loader2,
  Maximize2,
  Minimize2,
  Play,
  Radio,
  Search,
  Star,
  Subtitles,
  Tv,
  X,
} from 'lucide-react';
import { api } from '../api/client';
import { loadHls, type HlsInstance } from '../lib/hls';
import type { CatalogPlaybackItem, GuideChannel, SubtitleTrack, WatchSeriesItem } from '../types/api';

interface WatchPortalPageProps {
  cinemaMode: boolean;
  onToggleCinemaMode: () => void;
}

type PortalSection = 'live' | 'movies' | 'series';

interface ActiveStream {
  title: string;
  subtitle?: string;
  streamUrl: string;
  isHls: boolean;
  subtitles: SubtitleTrack[];
  channelIndex?: number;
  channelId?: string;
}

function CuratedMovieCard({ item, onPlay }: { item: CatalogPlaybackItem; onPlay: () => void }) {
  return (
    <button type="button" onClick={onPlay} className="group text-left rounded-xl border border-slate-800 bg-slate-900/70 hover:border-indigo-500/60 overflow-hidden transition flex flex-col">
      <div className="relative aspect-[2/3] w-full bg-slate-950 overflow-hidden">
        {item.poster_url ? <img src={item.poster_url} alt={item.title} loading="lazy" className="w-full h-full object-cover group-hover:scale-105 transition duration-300" /> : <div className="w-full h-full flex items-center justify-center text-slate-700"><Film className="w-10 h-10" /></div>}
        <div className="absolute inset-0 bg-black/50 opacity-0 group-hover:opacity-100 transition flex items-center justify-center"><div className="h-11 w-11 rounded-full bg-indigo-600 text-white flex items-center justify-center shadow-lg"><Play className="w-5 h-5 fill-current ml-0.5" /></div></div>
      </div>
      <div className="p-2.5"><div className="text-xs font-semibold text-white line-clamp-2 leading-snug">{item.title}</div>{item.release_year > 0 && <div className="mt-1 text-[10px] text-slate-500">{item.release_year}</div>}</div>
    </button>
  );
}

export function WatchPortalPage({ cinemaMode, onToggleCinemaMode }: WatchPortalPageProps) {
  const [section, setSection] = useState<PortalSection>('live');
  const [selectedLayoutId, setSelectedLayoutId] = useState('');
  const [selectedSourceId, setSelectedSourceId] = useState('');
  const [selectedGroup, setSelectedGroup] = useState('');
  const [liveSearch, setLiveSearch] = useState('');
  const [debouncedSearch, setDebouncedSearch] = useState('');
  const [livePage, setLivePage] = useState(1);

  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedSearch(liveSearch.trim()), 300);
    return () => window.clearTimeout(timer);
  }, [liveSearch]);

  // VOD Movies & Series state
  const [movieCategory, setMovieCategory] = useState('');
  const [movieSearch, setMovieSearch] = useState('');
  const [seriesCategory, setSeriesCategory] = useState('');
  const [seriesSearch, setSeriesSearch] = useState('');
  const [movieThreadID, setMovieThreadID] = useState('');
  const [seriesThreadID, setSeriesThreadID] = useState('');
  const [activeSeries, setActiveSeries] = useState<WatchSeriesItem | null>(null);
  const [selectedSeasonIdx, setSelectedSeasonIdx] = useState(0);

  // Active video player state
  const [activeStream, setActiveStream] = useState<ActiveStream | null>(null);
  const [playerErr, setPlayerErr] = useState<string | null>(null);
  const videoRef = useRef<HTMLVideoElement | null>(null);

  const catalogQuery = useQuery({
    queryKey: ['watch-catalog'],
    queryFn: api.getWatchCatalog,
  });

  const layouts = catalogQuery.data?.layouts ?? [];
  const vodSources = catalogQuery.data?.vod_sources ?? [];
  const catalogThreads = catalogQuery.data?.catalog_threads ?? [];
  const movieThreads = catalogThreads.filter((thread) => thread.media_type === 'movie' || thread.media_type === 'mixed');
  const seriesThreads = catalogThreads.filter((thread) => thread.media_type === 'series' || thread.media_type === 'mixed');

  useEffect(() => {
    if (!selectedLayoutId && layouts.length > 0) {
      setSelectedLayoutId(layouts[0].id);
    }
  }, [selectedLayoutId, layouts]);

  useEffect(() => {
    if (!selectedSourceId && vodSources.length > 0) {
      setSelectedSourceId(vodSources[0].id);
    }
  }, [selectedSourceId, vodSources]);

  const guideQuery = useQuery({
    queryKey: ['watch-live-guide', selectedLayoutId, selectedGroup, debouncedSearch, livePage],
    queryFn: () => api.getLayoutGuide(selectedLayoutId, { hours: 4, groupId: selectedGroup || undefined, q: debouncedSearch, page: livePage, limit: 120 }),
    enabled: section === 'live' && Boolean(selectedLayoutId),
    refetchInterval: 60000,
  });

  const vodCatsQuery = useQuery({
    queryKey: ['watch-cats', selectedSourceId],
    queryFn: () => api.getWatchCategories(selectedSourceId),
    enabled: (section === 'movies' || section === 'series') && Boolean(selectedSourceId),
  });

  const moviesQuery = useQuery({
    queryKey: ['watch-movies', selectedSourceId, movieCategory, movieSearch],
    queryFn: () =>
      api.listWatchMovies(selectedSourceId, {
        categoryId: movieCategory || undefined,
        q: movieSearch.trim() || undefined,
      }),
    enabled: section === 'movies' && Boolean(selectedSourceId),
  });

  const seriesQuery = useQuery({
    queryKey: ['watch-series', selectedSourceId, seriesCategory, seriesSearch],
    queryFn: () =>
      api.listWatchSeries(selectedSourceId, {
        categoryId: seriesCategory || undefined,
        q: seriesSearch.trim() || undefined,
      }),
    enabled: section === 'series' && Boolean(selectedSourceId),
  });

  const seriesInfoQuery = useQuery({
    queryKey: ['watch-series-info', selectedSourceId, activeSeries?.series_id],
    queryFn: () => api.getWatchSeriesInfo(selectedSourceId, activeSeries!.series_id),
    enabled: Boolean(selectedSourceId && activeSeries),
  });

  const curatedMoviesQuery = useQuery({
    queryKey: ['watch-curated-movies', movieThreadID, selectedSourceId],
    queryFn: () => api.listWatchCatalogThreadItems(movieThreadID, selectedSourceId, 'movie'),
    enabled: section === 'movies' && Boolean(movieThreadID && selectedSourceId),
  });

  const curatedSeriesQuery = useQuery({
    queryKey: ['watch-curated-series', seriesThreadID, selectedSourceId],
    queryFn: () => api.listWatchCatalogThreadItems(seriesThreadID, selectedSourceId, 'series'),
    enabled: section === 'series' && Boolean(seriesThreadID && selectedSourceId),
  });

  const liveChannels = guideQuery.data?.channels ?? [];
  const liveGroups = guideQuery.data?.groups ?? [];

  const playChannelMut = useMutation({
    mutationFn: async (opts: { ch: GuideChannel; idx: number }) => {
      const res = await api.previewChannel(selectedLayoutId, opts.ch.id);
      return { res, ch: opts.ch, idx: opts.idx };
    },
    onSuccess: ({ res, ch, idx }) => {
      setPlayerErr(null);
      const nowMs = Date.now();
      const onNow = ch.programmes.find(
        (p) => new Date(p.start_time).getTime() <= nowMs && new Date(p.stop_time).getTime() > nowMs,
      );
      setActiveStream({
        title: `${ch.channel_number != null ? `#${ch.channel_number} ` : ''}${ch.custom_name}`,
        subtitle: onNow ? `On Now: ${onNow.display_title || onNow.title}` : ch.group_name,
        streamUrl: res.stream_url,
        isHls: res.is_hls,
        subtitles: [],
        channelIndex: idx,
        channelId: ch.id,
      });
    },
    onError: (err) => setPlayerErr((err as Error).message),
  });

  const playVODMut = useMutation({
    mutationFn: async (opts: {
      mediaType: 'movie' | 'series';
      itemId: string;
      ext: string;
      title: string;
      subtitle?: string;
    }) => {
      const res = await api.playWatchVOD(selectedSourceId, opts.mediaType, opts.itemId, opts.ext);
      return { res, title: opts.title, subtitle: opts.subtitle };
    },
    onSuccess: ({ res, title, subtitle }) => {
      setPlayerErr(null);
      setActiveStream({
        title,
        subtitle,
        streamUrl: res.stream_url,
        isHls: res.is_hls,
        subtitles: res.subtitles ?? [],
      });
    },
    onError: (err) => setPlayerErr((err as Error).message),
  });

  // Attach hls.js or native <video> whenever activeStream changes
  useEffect(() => {
    const video = videoRef.current;
    if (!video || !activeStream) return;
    const activeVideo: HTMLVideoElement = video;
    const stream: ActiveStream = activeStream;

    let cancelled = false;
    let hls: HlsInstance | null = null;

    async function attachStream() {
      if (stream.isHls) {
        const Hls = (await loadHls()).default;
        if (cancelled) return;
        if (Hls.isSupported()) {
          hls = new Hls({ enableWorker: true, lowLatencyMode: true });
          hls.loadSource(stream.streamUrl);
          hls.attachMedia(activeVideo);
          hls.on(Hls.Events.MANIFEST_PARSED, () => {
            if (!cancelled) void activeVideo.play().catch(() => {});
          });
          hls.on(Hls.Events.ERROR, (_ev, data) => {
            if (!cancelled && data.fatal) {
              setPlayerErr(`Stream playback error (${data.details}). Try another channel or HD stream.`);
            }
          });
          return;
        }
      }
      if (!cancelled) {
        activeVideo.src = stream.streamUrl;
        void activeVideo.play().catch(() => {});
      }
    }

    void attachStream().catch(() => {
      if (!cancelled) setPlayerErr('Could not load the browser playback engine. Try again or use an IPTV player.');
    });

    return () => {
      cancelled = true;
      if (hls) hls.destroy();
    };
  }, [activeStream]);

  const zapChannel = (delta: number) => {
    const currentIdx = liveChannels.findIndex((channel) => channel.id === activeStream?.channelId);
    if (currentIdx < 0 || liveChannels.length === 0) return;
    const nextIdx = (currentIdx + delta + liveChannels.length) % liveChannels.length;
    playChannelMut.mutate({ ch: liveChannels[nextIdx], idx: nextIdx });
  };

  return (
    <div className="space-y-5 max-w-[1600px] mx-auto">
      {/* Top Cinema Header */}
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-800 bg-slate-900/90 px-4 py-3">
        <div className="flex flex-wrap items-center gap-3">
          <div className="flex items-center gap-2">
            <div className="h-8 w-8 rounded-lg bg-gradient-to-br from-indigo-500 to-purple-600 flex items-center justify-center text-white shadow">
              <Tv className="w-4 h-4" />
            </div>
            <div>
              <h1 className="text-sm font-bold text-white leading-tight">Viewer Preview</h1>
              <p className="text-[10px] text-slate-500">The viewer-facing side of your published lineup</p>
              <div className="text-[11px] text-slate-400">Live TV · VOD Movies · TV Series</div>
            </div>
          </div>

          <div className="flex items-center gap-1 rounded-lg bg-slate-950 p-1 border border-slate-800 text-xs">
            {(
              [
                ['live', 'Live TV', Radio],
                ['movies', 'Movies', Film],
                ['series', 'TV Series', Clapperboard],
              ] as const
            ).map(([id, label, Icon]) => (
              <button
                key={id}
                type="button"
                onClick={() => setSection(id)}
                className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 font-semibold transition ${
                  section === id
                    ? 'bg-indigo-600 text-white'
                    : 'text-slate-400 hover:text-white hover:bg-slate-800'
                }`}
              >
                <Icon className="w-3.5 h-3.5" />
                {label}
              </button>
            ))}
          </div>
        </div>

        <div className="flex items-center gap-2">
          {section === 'live' && layouts.length > 0 && (
            <select
              value={selectedLayoutId}
              onChange={(e) => {
                setSelectedLayoutId(e.target.value);
                setSelectedGroup('');
                setLivePage(1);
              }}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-1.5 text-xs text-white"
            >
              {layouts.map((l) => (
                <option key={l.id} value={l.id}>
                  {l.name} ({l.channel_count} ch)
                </option>
              ))}
            </select>
          )}
          {(section === 'movies' || section === 'series') && vodSources.length > 0 && (
            <select
              value={selectedSourceId}
              onChange={(e) => setSelectedSourceId(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-1.5 text-xs text-white"
            >
              {vodSources.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.name}
                </option>
              ))}
            </select>
          )}

          <button
            type="button"
            onClick={onToggleCinemaMode}
            className={`inline-flex items-center gap-1.5 rounded-lg border px-3 py-1.5 text-xs font-semibold transition ${
              cinemaMode
                ? 'border-indigo-500 bg-indigo-600/20 text-indigo-300'
                : 'border-slate-700 bg-slate-800 text-slate-200 hover:bg-slate-700'
            }`}
            title="Toggle full-screen cinema mode (hide studio sidebar)"
          >
            {cinemaMode ? <Minimize2 className="w-3.5 h-3.5" /> : <Maximize2 className="w-3.5 h-3.5" />}
            {cinemaMode ? 'Exit Cinema' : 'Cinema Mode'}
          </button>
        </div>
      </div>

      {/* Embedded Theater Video Player */}
      {activeStream && (
        <div className="rounded-xl border border-indigo-500/40 bg-black overflow-hidden shadow-2xl">
          <div className="flex items-center justify-between px-4 py-2.5 bg-slate-950/90 border-b border-slate-800">
            <div className="min-w-0">
              <div className="text-sm font-bold text-white truncate">{activeStream.title}</div>
              {activeStream.subtitle && (
                <div className="text-xs text-indigo-300 truncate">{activeStream.subtitle}</div>
              )}
            </div>
            <div className="flex items-center gap-2 shrink-0">
              {activeStream.channelId && liveChannels.some((channel) => channel.id === activeStream.channelId) && (
                <>
                  <button
                    type="button"
                    onClick={() => zapChannel(-1)}
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 hover:bg-slate-800 px-2.5 py-1 text-xs text-slate-200"
                  >
                    <ChevronLeft className="w-3.5 h-3.5" />
                    Prev Ch
                  </button>
                  <button
                    type="button"
                    onClick={() => zapChannel(1)}
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 hover:bg-slate-800 px-2.5 py-1 text-xs text-slate-200"
                  >
                    Next Ch
                    <ChevronRight className="w-3.5 h-3.5" />
                  </button>
                </>
              )}
              {activeStream.subtitles.length > 0 && (
                <span className="inline-flex items-center gap-1 rounded-md bg-emerald-500/20 border border-emerald-500/40 px-2 py-1 text-[11px] text-emerald-300">
                  <Subtitles className="w-3.5 h-3.5" />
                  {activeStream.subtitles.length} CC Track{activeStream.subtitles.length > 1 ? 's' : ''}
                </span>
              )}
              <button
                type="button"
                onClick={() => setActiveStream(null)}
                className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-800 hover:text-white"
              >
                <X className="w-4 h-4" />
              </button>
            </div>
          </div>

          <div className="relative aspect-video max-h-[62vh] w-full bg-black flex items-center justify-center">
            <video
              ref={videoRef}
              controls
              autoPlay
              playsInline
              crossOrigin="anonymous"
              className="w-full h-full object-contain"
            >
              {activeStream.subtitles.map((sub, i) => (
                <track
                  key={sub.id}
                  kind="subtitles"
                  src={sub.vtt_url}
                  srcLang={sub.language}
                  label={sub.language_name}
                  default={i === 0}
                />
              ))}
            </video>
          </div>
          {playerErr && (
            <div className="px-4 py-2 bg-rose-950/70 text-xs text-rose-200 border-t border-rose-500/30">
              {playerErr}
            </div>
          )}
        </div>
      )}

      {/* SECTION 1: LIVE TV */}
      {section === 'live' && (
        <div className="space-y-4">
          <div className="flex flex-wrap items-center gap-2">
            <div className="relative flex-1 min-w-[220px] max-w-md">
              <Search className="w-3.5 h-3.5 text-slate-400 absolute left-3 top-2.5" />
              <input
                type="text"
                value={liveSearch}
                onChange={(e) => { setLiveSearch(e.target.value); setLivePage(1); }}
                placeholder="Search live channels or what's on now..."
                className="w-full rounded-lg border border-slate-700 bg-slate-900 pl-8 pr-3 py-1.5 text-xs text-white focus:border-indigo-500 focus:outline-none"
              />
            </div>

            <div className="flex flex-wrap gap-1.5">
              <button
                type="button"
                onClick={() => { setSelectedGroup(''); setLivePage(1); }}
                className={`rounded-full px-3 py-1 text-xs font-medium transition ${
                  selectedGroup === ''
                    ? 'bg-indigo-600 text-white'
                    : 'bg-slate-900 border border-slate-800 text-slate-300 hover:border-slate-700'
                }`}
              >
                All
              </button>
              {liveGroups.map((g) => (
                <button
                  key={g.id}
                  type="button"
                  onClick={() => { setSelectedGroup(g.id); setLivePage(1); }}
                  className={`rounded-full px-3 py-1 text-xs font-medium transition ${
                    selectedGroup === g.id
                      ? 'bg-indigo-600 text-white'
                      : 'bg-slate-900 border border-slate-800 text-slate-300 hover:border-slate-700'
                  }`}
                >
                  {g.name}
                </button>
              ))}
            </div>
          </div>

          {guideQuery.isLoading ? (
            <div className="py-12 flex items-center justify-center gap-2 text-xs text-slate-400">
              <Loader2 className="w-4 h-4 animate-spin" />
              Loading live channels...
            </div>
          ) : (
            <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4 gap-3">
              {liveChannels.map((ch, idx) => {
                const nowMs = Date.now();
                const onNow = ch.programmes.find(
                  (p) => new Date(p.start_time).getTime() <= nowMs && new Date(p.stop_time).getTime() > nowMs,
                );
                let pct = 0;
                if (onNow) {
                  const s = new Date(onNow.start_time).getTime();
                  const e = new Date(onNow.stop_time).getTime();
                  if (e > s) pct = Math.min(100, Math.max(0, ((nowMs - s) / (e - s)) * 100));
                }
                return (
                  <button
                    key={ch.id}
                    type="button"
                    onClick={() => playChannelMut.mutate({ ch, idx })}
                    className="group text-left rounded-xl border border-slate-800 bg-slate-900/70 hover:border-indigo-500/60 hover:bg-slate-900 p-3 transition flex flex-col justify-between gap-2.5"
                  >
                    <div className="flex items-center gap-3">
                      {ch.logo_url ? (
                        <img
                          src={ch.logo_url}
                          alt=""
                          className="h-10 w-10 rounded-lg object-contain bg-slate-950 p-1 border border-slate-800 shrink-0"
                        />
                      ) : (
                        <div className="h-10 w-10 rounded-lg bg-slate-950 border border-slate-800 flex items-center justify-center text-xs font-bold text-slate-500 shrink-0">
                          {ch.channel_number ?? 'TV'}
                        </div>
                      )}
                      <div className="min-w-0 flex-1">
                        <div className="text-xs font-bold text-white truncate group-hover:text-indigo-300">
                          {ch.channel_number != null ? `${ch.channel_number} · ` : ''}
                          {ch.custom_name}
                        </div>
                        <div className="text-[11px] text-slate-400 truncate">{ch.group_name}</div>
                      </div>
                      <div className="h-8 w-8 rounded-full bg-indigo-600/20 border border-indigo-500/40 flex items-center justify-center text-indigo-300 group-hover:bg-indigo-600 group-hover:text-white shrink-0 transition">
                        <Play className="w-3.5 h-3.5 fill-current" />
                      </div>
                    </div>

                    <div className="space-y-1">
                      <div className="text-[11px] text-slate-300 truncate">
                        {onNow ? onNow.display_title || onNow.title : 'Live Broadcast'}
                      </div>
                      <div className="h-1 w-full rounded-full bg-slate-800 overflow-hidden">
                        <div
                          className="h-full bg-indigo-500 rounded-full"
                          style={{ width: `${onNow ? pct : 100}%` }}
                        />
                      </div>
                    </div>
                  </button>
                );
              })}
            </div>
          )}
          {guideQuery.isError && <p role="alert" className="text-sm text-rose-300">Could not load live channels. Please try again.</p>}
          {!guideQuery.isLoading && !guideQuery.isError && liveChannels.length === 0 && <p className="text-sm text-slate-400">No channels found.</p>}
          <div className="flex items-center gap-3 text-sm text-slate-300" aria-label="Live channel pages">
            <button type="button" disabled={livePage === 1 || guideQuery.isFetching} onClick={() => setLivePage((page) => page - 1)} className="rounded border border-slate-700 px-3 py-1 disabled:opacity-40">Previous</button>
            <span>Page {livePage} · {liveChannels.length} channels shown</span>
            <button type="button" disabled={!guideQuery.data?.has_more || guideQuery.isFetching} onClick={() => setLivePage((page) => page + 1)} className="rounded border border-slate-700 px-3 py-1 disabled:opacity-40">Next</button>
          </div>
        </div>
      )}

      {/* SECTION 2: VOD MOVIES */}
      {section === 'movies' && (
        <div className="space-y-4">
          <div className="flex flex-wrap items-center gap-2">
            <div className="relative flex-1 min-w-[220px] max-w-md">
              <Search className="w-3.5 h-3.5 text-slate-400 absolute left-3 top-2.5" />
              <input
                type="text"
                value={movieSearch}
                onChange={(e) => setMovieSearch(e.target.value)}
                placeholder="Search VOD movies..."
                className="w-full rounded-lg border border-slate-700 bg-slate-900 pl-8 pr-3 py-1.5 text-xs text-white focus:border-indigo-500 focus:outline-none"
              />
            </div>
            <select
              value={movieCategory}
              onChange={(e) => setMovieCategory(e.target.value)}
              disabled={Boolean(movieThreadID)}
              className="rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-white"
            >
              <option value="">All Movie Categories</option>
              {(vodCatsQuery.data?.vod_categories ?? []).map((c) => (
                <option key={c.category_id} value={c.category_id}>
                  {c.category_name}
                </option>
              ))}
            </select>
            {movieThreads.length > 0 && (
              <select
                value={movieThreadID}
                onChange={(e) => { setMovieThreadID(e.target.value); setMovieCategory(''); }}
                className="rounded-lg border border-indigo-500/40 bg-indigo-950/40 px-3 py-1.5 text-xs text-indigo-100"
              >
                <option value="">Curated lists…</option>
                {movieThreads.map((thread) => <option key={thread.id} value={thread.id}>{thread.name}</option>)}
              </select>
            )}
            <span className="text-xs text-slate-400">
              {movieThreadID ? `${(curatedMoviesQuery.data?.items ?? []).length} curated matches` : `${(moviesQuery.data?.total ?? 0).toLocaleString()} movies available`}
            </span>
          </div>

          {movieThreadID ? (
            curatedMoviesQuery.isLoading ? (
              <div className="py-12 flex items-center justify-center gap-2 text-xs text-slate-400"><Loader2 className="w-4 h-4 animate-spin" /> Loading curated movies...</div>
            ) : (
              <div className="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6 gap-3.5">
                {(curatedMoviesQuery.data?.items ?? []).map((item) => (
                  <CuratedMovieCard key={item.catalog_item_id} item={item} onPlay={() => playVODMut.mutate({ mediaType: 'movie', itemId: item.upstream_id, ext: 'mp4', title: item.title, subtitle: item.release_year ? String(item.release_year) : undefined })} />
                ))}
              </div>
            )
          ) : moviesQuery.isLoading ? (
            <div className="py-12 flex items-center justify-center gap-2 text-xs text-slate-400">
              <Loader2 className="w-4 h-4 animate-spin" />
              Loading movie catalog...
            </div>
          ) : (
            <div className="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6 gap-3.5">
              {(moviesQuery.data?.movies ?? []).map((m) => (
                <button
                  key={m.stream_id}
                  type="button"
                  onClick={() =>
                    playVODMut.mutate({
                      mediaType: 'movie',
                      itemId: m.stream_id,
                      ext: m.container_extension || 'mp4',
                      title: m.name,
                      subtitle: m.rating ? `Rating: ★ ${m.rating}` : undefined,
                    })
                  }
                  className="group text-left rounded-xl border border-slate-800 bg-slate-900/70 hover:border-indigo-500/60 overflow-hidden transition flex flex-col"
                >
                  <div className="relative aspect-[2/3] w-full bg-slate-950 overflow-hidden">
                    {m.stream_icon ? (
                      <img
                        src={m.stream_icon}
                        alt={m.name}
                        loading="lazy"
                        className="w-full h-full object-cover group-hover:scale-105 transition duration-300"
                      />
                    ) : (
                      <div className="w-full h-full flex items-center justify-center text-slate-700">
                        <Film className="w-10 h-10" />
                      </div>
                    )}
                    {m.rating && (
                      <span className="absolute top-2 right-2 inline-flex items-center gap-0.5 rounded-md bg-black/80 px-1.5 py-0.5 text-[10px] font-bold text-amber-300">
                        <Star className="w-2.5 h-2.5 fill-amber-400 text-amber-400" />
                        {m.rating}
                      </span>
                    )}
                    <div className="absolute inset-0 bg-black/50 opacity-0 group-hover:opacity-100 transition flex items-center justify-center">
                      <div className="h-11 w-11 rounded-full bg-indigo-600 text-white flex items-center justify-center shadow-lg">
                        <Play className="w-5 h-5 fill-current ml-0.5" />
                      </div>
                    </div>
                  </div>
                  <div className="p-2.5">
                    <div className="text-xs font-semibold text-white line-clamp-2 leading-snug">
                      {m.name}
                    </div>
                  </div>
                </button>
              ))}
            </div>
          )}
        </div>
      )}

      {/* SECTION 3: TV SERIES */}
      {section === 'series' && (
        <div className="space-y-4">
          <div className="flex flex-wrap items-center gap-2">
            <div className="relative flex-1 min-w-[220px] max-w-md">
              <Search className="w-3.5 h-3.5 text-slate-400 absolute left-3 top-2.5" />
              <input
                type="text"
                value={seriesSearch}
                onChange={(e) => setSeriesSearch(e.target.value)}
                placeholder="Search TV series..."
                className="w-full rounded-lg border border-slate-700 bg-slate-900 pl-8 pr-3 py-1.5 text-xs text-white focus:border-indigo-500 focus:outline-none"
              />
            </div>
            <select
              value={seriesCategory}
              onChange={(e) => setSeriesCategory(e.target.value)}
              disabled={Boolean(seriesThreadID)}
              className="rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-white"
            >
              <option value="">All Series Categories</option>
              {(vodCatsQuery.data?.series_categories ?? []).map((c) => (
                <option key={c.category_id} value={c.category_id}>
                  {c.category_name}
                </option>
              ))}
            </select>
            {seriesThreads.length > 0 && (
              <select
                value={seriesThreadID}
                onChange={(e) => { setSeriesThreadID(e.target.value); setSeriesCategory(''); }}
                className="rounded-lg border border-indigo-500/40 bg-indigo-950/40 px-3 py-1.5 text-xs text-indigo-100"
              >
                <option value="">Curated lists…</option>
                {seriesThreads.map((thread) => <option key={thread.id} value={thread.id}>{thread.name}</option>)}
              </select>
            )}
            <span className="text-xs text-slate-400">
              {seriesThreadID ? `${(curatedSeriesQuery.data?.items ?? []).length} curated matches` : `${(seriesQuery.data?.total ?? 0).toLocaleString()} series available`}
            </span>
          </div>

          {/* Series Episodes Drawer */}
          {activeSeries && (
            <div className="rounded-xl border border-indigo-500/40 bg-slate-900 p-4 space-y-3">
              <div className="flex items-center justify-between gap-2">
                <div>
                  <h3 className="text-sm font-bold text-white">{activeSeries.name}</h3>
                  {activeSeries.plot && (
                    <p className="text-xs text-slate-400 line-clamp-2 mt-0.5">{activeSeries.plot}</p>
                  )}
                </div>
                <button
                  type="button"
                  onClick={() => setActiveSeries(null)}
                  className="p-1.5 text-slate-400 hover:text-white"
                >
                  <X className="w-4 h-4" />
                </button>
              </div>

              {seriesInfoQuery.isLoading ? (
                <div className="py-6 flex items-center gap-2 text-xs text-slate-400">
                  <Loader2 className="w-4 h-4 animate-spin" />
                  Loading seasons &amp; episodes...
                </div>
              ) : (seriesInfoQuery.data?.seasons ?? []).length === 0 ? (
                <div className="text-xs text-slate-400 py-4">No episodes returned by provider.</div>
              ) : (
                <>
                  <div className="flex flex-wrap gap-1.5">
                    {(seriesInfoQuery.data?.seasons ?? []).map((s, idx) => (
                      <button
                        key={s.season_num}
                        type="button"
                        onClick={() => setSelectedSeasonIdx(idx)}
                        className={`rounded-md px-3 py-1 text-xs font-semibold ${
                          selectedSeasonIdx === idx
                            ? 'bg-indigo-600 text-white'
                            : 'bg-slate-950 border border-slate-800 text-slate-300'
                        }`}
                      >
                        Season {s.season_num} ({s.episodes.length})
                      </button>
                    ))}
                  </div>
                  <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-2 max-h-64 overflow-y-auto pr-1">
                    {(seriesInfoQuery.data?.seasons[selectedSeasonIdx]?.episodes ?? []).map((ep) => (
                      <button
                        key={ep.id}
                        type="button"
                        onClick={() =>
                          playVODMut.mutate({
                            mediaType: 'series',
                            itemId: ep.id,
                            ext: ep.container_extension || 'mp4',
                            title: `${activeSeries.name} — S${String(ep.season).padStart(2, '0')}E${String(ep.episode_num).padStart(2, '0')}`,
                            subtitle: ep.title,
                          })
                        }
                        className="rounded-lg border border-slate-800 bg-slate-950/80 hover:border-indigo-500 p-2.5 text-left flex items-center justify-between gap-2 transition"
                      >
                        <div className="min-w-0">
                          <div className="text-xs font-semibold text-white truncate">
                            E{ep.episode_num} · {ep.title}
                          </div>
                          {ep.duration && (
                            <div className="text-[10px] text-slate-500">{ep.duration}</div>
                          )}
                        </div>
                        <Play className="w-3.5 h-3.5 text-indigo-400 shrink-0 fill-current" />
                      </button>
                    ))}
                  </div>
                </>
              )}
            </div>
          )}

          {seriesThreadID ? (
            curatedSeriesQuery.isLoading ? (
              <div className="py-12 flex items-center justify-center gap-2 text-xs text-slate-400"><Loader2 className="w-4 h-4 animate-spin" /> Loading curated shows...</div>
            ) : (
              <div className="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6 gap-3.5">
                {(curatedSeriesQuery.data?.items ?? []).map((item) => (
                  <button key={item.catalog_item_id} type="button" onClick={() => { setActiveSeries({ series_id: item.upstream_id, name: item.title, category_id: '', cover: item.poster_url || '', plot: item.overview, year: item.release_year ? String(item.release_year) : undefined }); setSelectedSeasonIdx(0); }} className="group text-left rounded-xl border border-slate-800 bg-slate-900/70 hover:border-indigo-500/60 overflow-hidden transition flex flex-col">
                    <div className="relative aspect-[2/3] w-full bg-slate-950 overflow-hidden">{item.poster_url ? <img src={item.poster_url} alt={item.title} loading="lazy" className="w-full h-full object-cover group-hover:scale-105 transition duration-300" /> : <div className="w-full h-full flex items-center justify-center text-slate-700"><Clapperboard className="w-10 h-10" /></div>}</div>
                    <div className="p-2.5"><div className="text-xs font-semibold text-white line-clamp-2 leading-snug">{item.title}</div></div>
                  </button>
                ))}
              </div>
            )
          ) : seriesQuery.isLoading ? (
            <div className="py-12 flex items-center justify-center gap-2 text-xs text-slate-400">
              <Loader2 className="w-4 h-4 animate-spin" />
              Loading TV series catalog...
            </div>
          ) : (
            <div className="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6 gap-3.5">
              {(seriesQuery.data?.series ?? []).map((sr) => (
                <button
                  key={sr.series_id}
                  type="button"
                  onClick={() => {
                    setActiveSeries(sr);
                    setSelectedSeasonIdx(0);
                  }}
                  className="group text-left rounded-xl border border-slate-800 bg-slate-900/70 hover:border-indigo-500/60 overflow-hidden transition flex flex-col"
                >
                  <div className="relative aspect-[2/3] w-full bg-slate-950 overflow-hidden">
                    {sr.cover ? (
                      <img
                        src={sr.cover}
                        alt={sr.name}
                        loading="lazy"
                        className="w-full h-full object-cover group-hover:scale-105 transition duration-300"
                      />
                    ) : (
                      <div className="w-full h-full flex items-center justify-center text-slate-700">
                        <Clapperboard className="w-10 h-10" />
                      </div>
                    )}
                    {sr.rating && (
                      <span className="absolute top-2 right-2 inline-flex items-center gap-0.5 rounded-md bg-black/80 px-1.5 py-0.5 text-[10px] font-bold text-amber-300">
                        <Star className="w-2.5 h-2.5 fill-amber-400 text-amber-400" />
                        {sr.rating}
                      </span>
                    )}
                  </div>
                  <div className="p-2.5">
                    <div className="text-xs font-semibold text-white line-clamp-2 leading-snug">
                      {sr.name}
                    </div>
                  </div>
                </button>
              ))}
            </div>
          )}
        </div>
      )}
    </div>
  );
}
