import { useEffect, useMemo, useRef, useState } from 'react';
import { useMutation, useQuery } from '@tanstack/react-query';
import { useVirtualizer } from '@tanstack/react-virtual';
import {
  ChevronLeft,
  ChevronRight,
  Clock,
  History,
  Image as ImageIcon,
  Info,
  Play,
  RefreshCw,
  Search,
  Sparkles,
  Tv,
  X,
} from 'lucide-react';
import { api } from '../api/client';
import type { GuideChannel, GuideProgramme } from '../types/api';
import { ChannelPlayerModal } from '../components/player/ChannelPlayerModal';
import { TimeShiftAlignModal } from '../components/epg/TimeShiftAlignModal';

const PIXELS_PER_MINUTE = 4.2; // 1 hour = 252px, comfortable TiviMate-like density
const CHANNEL_COL_WIDTH = 236;

function formatClock(iso: string): string {
  const d = new Date(iso);
  return d.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
}

function genreBlockClasses(prog: GuideProgramme, isAiringNow: boolean, isSelected: boolean): string {
  if (isSelected) {
    return 'border-indigo-400 bg-indigo-600/35 ring-1 ring-indigo-400';
  }
  if (prog.is_gap_filler) {
    return 'border-dashed border-slate-800 bg-slate-900/40 text-slate-400';
  }
  if (prog.is_aed_generated) {
    return 'border-amber-500/40 bg-amber-950/35 hover:bg-amber-950/55';
  }
  const cat = (prog.category ?? '').toLowerCase();
  if (cat.includes('sport') || cat.includes('football') || cat.includes('basketball') || cat.includes('mma')) {
    return isAiringNow
      ? 'border-emerald-400/60 bg-emerald-950/75 hover:bg-emerald-900/65'
      : 'border-emerald-500/30 bg-emerald-950/35 hover:bg-emerald-950/55';
  }
  if (cat.includes('movie') || cat.includes('film') || cat.includes('cinema')) {
    return isAiringNow
      ? 'border-purple-400/60 bg-purple-950/75 hover:bg-purple-900/65'
      : 'border-purple-500/30 bg-purple-950/35 hover:bg-purple-950/55';
  }
  if (cat.includes('news') || cat.includes('business')) {
    return isAiringNow
      ? 'border-sky-400/60 bg-sky-950/75 hover:bg-sky-900/65'
      : 'border-sky-500/30 bg-sky-950/35 hover:bg-sky-950/55';
  }
  if (cat.includes('kid') || cat.includes('anim') || cat.includes('family')) {
    return isAiringNow
      ? 'border-amber-400/60 bg-amber-950/65 hover:bg-amber-900/55'
      : 'border-amber-500/30 bg-amber-950/30 hover:bg-amber-950/45';
  }
  if (cat.includes('doc') || cat.includes('science') || cat.includes('nature')) {
    return isAiringNow
      ? 'border-teal-400/60 bg-teal-950/75 hover:bg-teal-900/65'
      : 'border-teal-500/30 bg-teal-950/35 hover:bg-teal-950/55';
  }
  if (isAiringNow) {
    return 'border-indigo-500/50 bg-indigo-950/70 hover:bg-indigo-900/60';
  }
  return 'border-slate-800 bg-slate-900/90 hover:border-slate-700 hover:bg-slate-800/80';
}

function healthDotClass(status?: string): string {
  switch (status) {
    case 'online':
      return 'bg-emerald-400';
    case 'degraded':
      return 'bg-amber-400';
    case 'offline':
      return 'bg-rose-500';
    default:
      return 'bg-slate-600';
  }
}

export function GuidePage() {
  const [selectedLayoutId, setSelectedLayoutId] = useState<string>('');
  const [selectedGroupId, setSelectedGroupId] = useState<string>('');
  const [langFilter, setLangFilter] = useState<string>('');
  const [hours, setHours] = useState<number>(6);
  const [offsetHours, setOffsetHours] = useState<number>(0);
  const [searchQ, setSearchQ] = useState<string>('');
  const [inspected, setInspected] = useState<{
    channel: GuideChannel;
    programme: GuideProgramme;
  } | null>(null);
  const [playingChannel, setPlayingChannel] = useState<{
    channel: GuideChannel;
    catchup?: { startTime: string; durationMin: number; programmeTitle: string };
  } | null>(null);
  const [alignChannel, setAlignChannel] = useState<GuideChannel | null>(null);
  const [showGlobalSearch, setShowGlobalSearch] = useState(false);
  const [globalQuery, setGlobalQuery] = useState('');
  const [globalLiveOnly, setGlobalLiveOnly] = useState(false);
  const [posterNotice, setPosterNotice] = useState<string | null>(null);
  const [nowTick, setNowTick] = useState<number>(() => Date.now());
  const scrollRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    const id = window.setInterval(() => setNowTick(Date.now()), 30_000);
    return () => window.clearInterval(id);
  }, []);

  const languagesQuery = useQuery({
    queryKey: ['languages'],
    queryFn: api.listLanguages,
  });

  const layoutsQuery = useQuery({
    queryKey: ['layouts'],
    queryFn: api.listLayouts,
  });

  const layouts = layoutsQuery.data?.layouts ?? [];
  const activeLayoutId = selectedLayoutId || layouts[0]?.id || '';

  const guideQuery = useQuery({
    queryKey: ['layout-guide', activeLayoutId, hours, offsetHours, selectedGroupId, langFilter],
    queryFn: () =>
      api.getLayoutGuide(activeLayoutId, {
        hours,
        offsetHours,
        groupId: selectedGroupId || null,
        lang: langFilter || undefined,
      }),
    enabled: Boolean(activeLayoutId),
  });

  const guide = guideQuery.data;

  const globalSearchQuery = useQuery({
    queryKey: ['guide-global-search', activeLayoutId, globalQuery, langFilter, globalLiveOnly],
    queryFn: () =>
      api.searchLayoutGuide(activeLayoutId, {
        q: globalQuery || undefined,
        lang: langFilter || undefined,
        liveOnly: globalLiveOnly,
      }),
    enabled: Boolean(activeLayoutId) && showGlobalSearch,
  });

  const enrichPostersMutation = useMutation({
    mutationFn: () => api.enrichLayoutPosters(activeLayoutId, 15),
    onSuccess: (res) => {
      setPosterNotice(
        `TVMaze Poster Enricher: matched ${res.titles_matched} show(s) and updated ${res.programmes_updated} programme(s) with artwork & summaries.`,
      );
      void guideQuery.refetch();
    },
    onError: (err) => setPosterNotice(err instanceof Error ? err.message : 'Poster enrichment failed'),
  });

  const filteredChannels = useMemo(() => {
    const list = guide?.channels ?? [];
    const q = searchQ.trim().toLowerCase();
    if (!q) return list;
    return list.filter(
      (ch) =>
        ch.custom_name.toLowerCase().includes(q) ||
        ch.group_name.toLowerCase().includes(q) ||
        ch.programmes.some((p) => p.title.toLowerCase().includes(q)),
    );
  }, [guide?.channels, searchQ]);

  const windowStartMs = guide ? new Date(guide.window_start).getTime() : Date.now();
  const windowEndMs = guide ? new Date(guide.window_end).getTime() : Date.now() + hours * 3600_000;
  const totalMinutes = Math.max(60, Math.round((windowEndMs - windowStartMs) / 60_000));
  const timelineWidth = totalMinutes * PIXELS_PER_MINUTE;

  const timeSlots = useMemo(() => {
    const slots: Array<{ ms: number; label: string; left: number }> = [];
    for (let m = 0; m < totalMinutes; m += 30) {
      const ms = windowStartMs + m * 60_000;
      slots.push({
        ms,
        label: new Date(ms).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' }),
        left: m * PIXELS_PER_MINUTE,
      });
    }
    return slots;
  }, [windowStartMs, totalMinutes]);

  const nowOffsetPx = ((nowTick - windowStartMs) / 60_000) * PIXELS_PER_MINUTE;
  const showNowLine = nowOffsetPx >= 0 && nowOffsetPx <= timelineWidth;

  const rowVirtualizer = useVirtualizer({
    count: filteredChannels.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => 62,
    overscan: 8,
  });

  const scrollToNow = () => {
    if (!scrollRef.current) return;
    const target = Math.max(0, nowOffsetPx - 120);
    scrollRef.current.scrollTo({ left: target, behavior: 'smooth' });
  };

  return (
    <div className="space-y-4">
      <div className="app-panel p-4 flex flex-wrap items-center justify-between gap-4">
        <div>
          <div className="mb-1 text-[10px] font-semibold uppercase tracking-[.16em] text-indigo-300">Build / Schedule</div>
          <h1 className="text-xl font-bold tracking-tight text-white flex items-center gap-2">
            <Tv className="w-5 h-5 text-indigo-400" />
            TV Guide Preview
          </h1>
          <p className="text-xs text-slate-400 mt-0.5">
            Live TiviMate-style EPG preview showing two-line titles, [LIVE]/[NEW] tags, time-shift offsets, and AI/AED events.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <select
            value={activeLayoutId}
            onChange={(e) => {
              setSelectedLayoutId(e.target.value);
              setSelectedGroupId('');
            }}
            className="rounded-lg border border-white/[.12] bg-slate-950/80 px-3 py-1.5 text-xs text-white focus:border-indigo-500 focus:outline-none"
          >
            {layouts.length === 0 && <option value="">No layouts yet</option>}
            {layouts.map((l) => (
              <option key={l.id} value={l.id}>
                {l.name} ({l.channel_count} ch)
              </option>
            ))}
          </select>

          <select
            value={selectedGroupId}
            onChange={(e) => setSelectedGroupId(e.target.value)}
            className="rounded-lg border border-white/[.12] bg-slate-950/80 px-3 py-1.5 text-xs text-white focus:border-indigo-500 focus:outline-none"
          >
            <option value="">All Categories</option>
            {(guide?.groups ?? []).map((g) => (
              <option key={g.id} value={g.id}>
                {g.name}
              </option>
            ))}
          </select>

          <select
            value={langFilter}
            onChange={(e) => setLangFilter(e.target.value)}
            className="rounded-lg border border-white/[.12] bg-slate-950/80 px-2.5 py-1.5 text-xs text-white focus:border-indigo-500 focus:outline-none"
          >
            <option value="">All Languages</option>
            {(languagesQuery.data?.languages ?? []).map((l) => (
              <option key={l.code} value={l.code}>
                {l.name}
              </option>
            ))}
          </select>

          <div className="inline-flex rounded-lg border border-white/[.12] bg-slate-950/80 p-0.5 text-xs">
            {[4, 6, 12, 24].map((h) => (
              <button
                key={h}
                type="button"
                onClick={() => setHours(h)}
                className={`px-2.5 py-1 rounded-md font-medium transition ${
                  hours === h ? 'bg-indigo-500/25 text-indigo-100' : 'text-slate-400 hover:text-white'
                }`}
              >
                {h}h
              </button>
            ))}
          </div>

          <input
            type="text"
            value={searchQ}
            onChange={(e) => setSearchQ(e.target.value)}
            placeholder="Search channel or show..."
            className="w-44 rounded-lg border border-white/[.12] bg-slate-950/80 px-3 py-1.5 text-xs text-white placeholder:text-slate-600 focus:border-indigo-500 focus:outline-none"
          />

          <div className="inline-flex items-center rounded-lg border border-slate-700 bg-slate-900 p-0.5 text-xs">
            <button
              type="button"
              onClick={() => setOffsetHours((o) => Math.max(-168, o - 6))}
              className="inline-flex items-center gap-0.5 px-2 py-1 rounded-md text-slate-300 hover:bg-slate-800 hover:text-white"
              title="Browse 6 hours earlier (Catch-Up Archive)"
            >
              <ChevronLeft className="w-3.5 h-3.5" />
              -6h
            </button>
            <button
              type="button"
              onClick={() => {
                setOffsetHours(0);
                scrollToNow();
              }}
              className={`inline-flex items-center gap-1 px-2.5 py-1 rounded-md font-medium ${
                offsetHours === 0
                  ? 'bg-rose-600/20 text-rose-300'
                  : 'text-slate-300 hover:bg-slate-800 hover:text-white'
              }`}
              title="Jump back to live Now"
            >
              <Clock className="w-3 h-3" />
              {offsetHours === 0 ? 'Now' : offsetHours < 0 ? `${offsetHours}h` : `+${offsetHours}h`}
            </button>
            <button
              type="button"
              onClick={() => setOffsetHours((o) => Math.min(48, o + 6))}
              className="inline-flex items-center gap-0.5 px-2 py-1 rounded-md text-slate-300 hover:bg-slate-800 hover:text-white"
              title="Browse 6 hours ahead"
            >
              +6h
              <ChevronRight className="w-3.5 h-3.5" />
            </button>
          </div>

          <button
            type="button"
            onClick={() => setShowGlobalSearch((v) => !v)}
            className={`inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-xs font-medium transition ${
              showGlobalSearch
                ? 'border-indigo-400 bg-indigo-600 text-white'
                : 'border-indigo-500/40 bg-indigo-600/15 hover:bg-indigo-600/25 text-indigo-200'
            }`}
            title="Search across every channel's schedule (What's On)"
          >
            <Search className="w-3.5 h-3.5" />
            What&apos;s On
          </button>

          <button
            type="button"
            onClick={() => enrichPostersMutation.mutate()}
            disabled={!activeLayoutId || enrichPostersMutation.isPending}
            className="inline-flex items-center gap-1.5 rounded-lg border border-purple-500/40 bg-purple-600/15 hover:bg-purple-600/25 disabled:opacity-40 px-2.5 py-1.5 text-xs font-medium text-purple-200"
            title="Fetch free show posters & descriptions from TVMaze"
          >
            <ImageIcon className="w-3.5 h-3.5" />
            {enrichPostersMutation.isPending ? 'Enriching...' : 'Posters'}
          </button>

          <button
            type="button"
            onClick={() => guideQuery.refetch()}
            className="inline-flex items-center gap-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 px-2.5 py-1.5 text-xs text-slate-200"
            title="Refresh guide"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${guideQuery.isFetching ? 'animate-spin' : ''}`} />
          </button>
        </div>
      </div>

      {posterNotice && (
        <div className="flex items-center justify-between rounded-lg border border-purple-500/30 bg-purple-500/10 px-3.5 py-2 text-xs text-purple-200">
          <span>{posterNotice}</span>
          <button type="button" onClick={() => setPosterNotice(null)} className="text-purple-300 hover:text-white">
            <X className="w-3.5 h-3.5" />
          </button>
        </div>
      )}

      {/* Global "What's On" Cross-Channel EPG Search Panel */}
      {showGlobalSearch && activeLayoutId && (
        <div className="rounded-xl border border-indigo-500/30 bg-slate-900/90 p-4 space-y-3 shadow-lg">
          <div className="flex flex-wrap items-center gap-2">
            <div className="relative flex-1 min-w-[220px]">
              <Search className="w-3.5 h-3.5 text-slate-500 absolute left-3 top-2.5" />
              <input
                type="text"
                autoFocus
                value={globalQuery}
                onChange={(e) => setGlobalQuery(e.target.value)}
                placeholder="Search shows, teams, movies, or news across all channels (e.g. NFL, UFC, News)..."
                className="w-full rounded-lg border border-slate-700 bg-slate-950 pl-8 pr-3 py-1.5 text-xs text-white focus:border-indigo-500 focus:outline-none"
              />
            </div>
            <label className="inline-flex items-center gap-1.5 rounded-lg border border-slate-800 bg-slate-950 px-2.5 py-1.5 text-xs text-slate-300 cursor-pointer">
              <input
                type="checkbox"
                checked={globalLiveOnly}
                onChange={(e) => setGlobalLiveOnly(e.target.checked)}
              />
              Live Only
            </label>
            <button
              type="button"
              onClick={() => setShowGlobalSearch(false)}
              className="p-1.5 text-slate-400 hover:text-white"
            >
              <X className="w-4 h-4" />
            </button>
          </div>

          <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-2 max-h-64 overflow-y-auto pr-1">
            {(globalSearchQuery.data?.results ?? []).length === 0 ? (
              <div className="col-span-full py-6 text-center text-xs text-slate-500">
                {globalSearchQuery.isLoading ? 'Searching entire 72-hour guide...' : 'No matching shows found.'}
              </div>
            ) : (
              (globalSearchQuery.data?.results ?? []).map((hit) => {
                const matchedChan = guide?.channels.find((c) => c.id === hit.layout_channel_id);
                return (
                  <div
                    key={`${hit.programme_id}-${hit.layout_channel_id}`}
                    className="rounded-lg border border-slate-800 bg-slate-950/80 p-2.5 flex items-center gap-2.5 text-xs"
                  >
                    {hit.icon_url ? (
                      <img
                        src={hit.icon_url}
                        alt=""
                        className="h-12 w-9 rounded object-cover shrink-0 border border-slate-800"
                      />
                    ) : hit.channel_logo ? (
                      <img
                        src={hit.channel_logo}
                        alt=""
                        className="h-9 w-9 rounded object-contain shrink-0 bg-slate-900 p-1 border border-slate-800"
                      />
                    ) : null}
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-1.5">
                        {hit.on_now && (
                          <span className="rounded bg-rose-500/25 px-1 py-0.2 text-[9px] font-bold text-rose-300">
                            ON NOW
                          </span>
                        )}
                        <span className="font-semibold text-white truncate">{hit.title}</span>
                      </div>
                      <div className="text-[11px] text-indigo-300 truncate">
                        {hit.channel_number != null ? `#${hit.channel_number} ` : ''}
                        {hit.channel_name}
                      </div>
                      <div className="text-[10px] font-mono text-slate-400">
                        {formatClock(hit.start_time)} – {formatClock(hit.stop_time)}
                        {hit.category ? ` • ${hit.category}` : ''}
                      </div>
                    </div>
                    {matchedChan && (
                      <button
                        type="button"
                        onClick={() => setPlayingChannel({ channel: matchedChan })}
                        className="p-1.5 rounded-lg bg-indigo-600/20 hover:bg-indigo-600 text-indigo-300 hover:text-white shrink-0"
                        title={`Watch ${hit.channel_name}`}
                      >
                        <Play className="w-3.5 h-3.5 fill-current" />
                      </button>
                    )}
                  </div>
                );
              })
            )}
          </div>
        </div>
      )}

      {/* Format Status & Genre Color Legend Strip */}
      {guide && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-800 bg-slate-900/60 px-3.5 py-2 text-[11px] text-slate-400">
          <div className="flex flex-wrap items-center gap-2.5">
            <span>
              <strong className="text-white">{filteredChannels.length}</strong> channels
            </span>
            <span className="text-slate-700">|</span>
            <span>
              Two-Line:{' '}
              <strong className={guide.epg_format_config.two_line_title ? 'text-emerald-400' : 'text-slate-300'}>
                {guide.epg_format_config.two_line_title ? 'On' : 'Off'}
              </strong>
            </span>
          </div>
          <div className="flex flex-wrap items-center gap-2 text-[10px]">
            <span className="inline-flex items-center gap-1"><span className="h-2 w-2 rounded-full bg-emerald-400" />Sports</span>
            <span className="inline-flex items-center gap-1"><span className="h-2 w-2 rounded-full bg-purple-400" />Movies</span>
            <span className="inline-flex items-center gap-1"><span className="h-2 w-2 rounded-full bg-sky-400" />News</span>
            <span className="inline-flex items-center gap-1"><span className="h-2 w-2 rounded-full bg-amber-400" />Kids / AED</span>
            <span className="inline-flex items-center gap-1"><span className="h-2 w-2 rounded-full bg-teal-400" />Docs</span>
          </div>
        </div>
      )}

      {/* Horizontal EPG Grid */}
      {!activeLayoutId ? (
        <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-10 text-center text-sm text-slate-400">
          Create a layout in <strong className="text-white">Layouts &amp; Editor</strong> to preview your TV Guide.
        </div>
      ) : guideQuery.isLoading ? (
        <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-10 text-center text-sm text-slate-400">
          Loading TV Guide timeline...
        </div>
      ) : filteredChannels.length === 0 ? (
        <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-10 text-center text-sm text-slate-400">
          No visible channels match the current filter.
        </div>
      ) : (
        <div className="rounded-xl border border-slate-800 bg-slate-950 overflow-hidden shadow-xl">
          <div ref={scrollRef} className="overflow-x-auto overflow-y-auto max-h-[62vh]">
            <div style={{ width: `${CHANNEL_COL_WIDTH + timelineWidth}px`, position: 'relative' }}>
              {/* Sticky Time Ruler Header */}
              <div className="sticky top-0 z-30 flex border-b border-slate-800 bg-slate-900">
                <div
                  style={{ width: `${CHANNEL_COL_WIDTH}px` }}
                  className="sticky left-0 z-40 shrink-0 border-r border-slate-800 bg-slate-900 px-3 py-2.5 text-[11px] font-semibold uppercase tracking-wider text-slate-400 flex items-center justify-between"
                >
                  <span>Channel</span>
                  <span className="text-[10px] text-slate-500">
                    {new Date(windowStartMs).toLocaleDateString([], { weekday: 'short', month: 'short', day: 'numeric' })}
                  </span>
                </div>
                <div className="relative h-9" style={{ width: `${timelineWidth}px` }}>
                  {timeSlots.map((slot) => (
                    <div
                      key={slot.ms}
                      style={{ left: `${slot.left}px`, width: `${30 * PIXELS_PER_MINUTE}px` }}
                      className="absolute top-0 bottom-0 border-l border-slate-800/80 px-2 flex items-center text-[11px] font-mono text-slate-400"
                    >
                      {slot.label}
                    </div>
                  ))}
                  {showNowLine && (
                    <div
                      style={{ left: `${nowOffsetPx}px` }}
                      className="absolute top-0 bottom-0 w-0.5 bg-rose-500 z-20"
                    >
                      <span
                        className={`absolute ${nowOffsetPx < 24 ? 'left-0.5' : '-left-4'} top-0.5 rounded bg-rose-600 px-1 py-0.5 text-[9px] font-bold leading-none text-white`}
                      >
                        NOW
                      </span>
                    </div>
                  )}
                </div>
              </div>

              {/* Virtualized Channel Rows */}
              <div
                className="relative"
                style={{ height: `${rowVirtualizer.getTotalSize()}px` }}
              >
                {/* Full-height Now vertical cursor */}
                {showNowLine && (
                  <div
                    style={{ left: `${CHANNEL_COL_WIDTH + nowOffsetPx}px` }}
                    className="pointer-events-none absolute top-0 bottom-0 w-0.5 bg-rose-500/70 z-20"
                  />
                )}

                {rowVirtualizer.getVirtualItems().map((vRow) => {
                  const ch = filteredChannels[vRow.index];
                  if (!ch) return null;
                  return (
                  <div
                    key={ch.id}
                    className="flex border-b border-slate-900 hover:bg-slate-900/30 absolute left-0 right-0"
                    style={{
                      height: '62px',
                      transform: `translateY(${vRow.start}px)`,
                    }}
                  >
                    {/* Sticky Channel Column */}
                    <div
                      style={{ width: `${CHANNEL_COL_WIDTH}px` }}
                      className="sticky left-0 z-20 shrink-0 border-r border-slate-800 bg-slate-950/95 px-2.5 flex items-center gap-2"
                    >
                      <button
                        type="button"
                        onClick={() => setPlayingChannel({ channel: ch })}
                        className="h-7 w-7 shrink-0 rounded-lg border border-slate-800 bg-slate-900 hover:border-indigo-500 hover:bg-indigo-600/20 flex items-center justify-center text-slate-300 hover:text-indigo-300 transition"
                        title={`Watch ${ch.custom_name}`}
                      >
                        <Play className="w-3.5 h-3.5 fill-current" />
                      </button>

                      <button
                        type="button"
                        onClick={() => setAlignChannel(ch)}
                        className="h-7 w-6 shrink-0 rounded-lg border border-slate-800 bg-slate-900 hover:border-amber-500 hover:bg-amber-600/15 flex items-center justify-center text-slate-400 hover:text-amber-300 transition"
                        title="Live Time-Shift Alignment (sync video & EPG clock)"
                      >
                        <Clock className="w-3 h-3" />
                      </button>

                      {ch.logo_url ? (
                        <img
                          src={ch.logo_url}
                          alt=""
                          className="h-7 w-7 shrink-0 rounded object-contain bg-slate-900/80 p-0.5 border border-slate-800/80"
                        />
                      ) : (
                        <div className="h-7 w-7 shrink-0 rounded bg-slate-900 border border-slate-800 flex items-center justify-center text-[10px] font-bold text-slate-500">
                          {ch.channel_number ?? 'TV'}
                        </div>
                      )}

                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-1.5">
                          <span
                            className={`h-1.5 w-1.5 rounded-full shrink-0 ${healthDotClass(ch.health_status)}`}
                            title={`Health: ${ch.health_status}`}
                          />
                          <span className="truncate text-xs font-medium text-white">
                            {ch.channel_number != null ? `${ch.channel_number} ` : ''}
                            {ch.custom_name}
                          </span>
                        </div>
                        <div className="flex items-center gap-1.5 text-[10px] text-slate-500 truncate">
                          <span className="truncate">{ch.group_name}</span>
                          {ch.catchup_enabled && (
                            <span
                              className="inline-flex items-center gap-0.5 rounded bg-amber-500/15 px-1 text-[9px] font-semibold text-amber-300 shrink-0"
                              title={`Catch-Up archive available (${ch.catchup_days} days)`}
                            >
                              <History className="w-2.5 h-2.5" />
                              {ch.catchup_days}d
                            </span>
                          )}
                          {ch.epg_time_offset_min !== 0 && (
                            <span className="text-amber-400 font-mono">
                              {ch.epg_time_offset_min > 0 ? `+${ch.epg_time_offset_min}m` : `${ch.epg_time_offset_min}m`}
                            </span>
                          )}
                        </div>
                      </div>
                    </div>

                    {/* Timeline Programmes Track */}
                    <div className="relative h-full" style={{ width: `${timelineWidth}px` }}>
                      {/* Subtle 30m grid lines */}
                      {timeSlots.map((slot) => (
                        <div
                          key={slot.ms}
                          style={{ left: `${slot.left}px` }}
                          className="pointer-events-none absolute top-0 bottom-0 border-l border-slate-900/80"
                        />
                      ))}

                      {ch.programmes.length === 0 ? (
                        <div className="absolute inset-y-1.5 left-1.5 right-1.5 rounded-md border border-dashed border-slate-800/80 bg-slate-900/20 px-3 flex items-center text-[11px] text-slate-500">
                          {ch.epg_channel_id
                            ? 'No programmes scheduled in this time window'
                            : 'Unmapped — map in EPG Catalog or AI EPG Studio'}
                        </div>
                      ) : (
                        ch.programmes.map((prog) => {
                          const startMs = Math.max(windowStartMs, new Date(prog.start_time).getTime());
                          const stopMs = Math.min(windowEndMs, new Date(prog.stop_time).getTime());
                          const leftPx = ((startMs - windowStartMs) / 60_000) * PIXELS_PER_MINUTE;
                          const widthPx = Math.max(36, ((stopMs - startMs) / 60_000) * PIXELS_PER_MINUTE - 3);
                          const isAiringNow =
                            nowTick >= new Date(prog.start_time).getTime() &&
                            nowTick < new Date(prog.stop_time).getTime();
                          const isSelected = inspected?.programme.id === prog.id && inspected.channel.id === ch.id;

                          return (
                            <button
                              key={`${ch.id}-${prog.id}-${prog.start_time}`}
                              type="button"
                              onClick={() => setInspected({ channel: ch, programme: prog })}
                              style={{ left: `${leftPx + 1}px`, width: `${widthPx}px` }}
                              className={`absolute top-1 bottom-1 rounded-md border px-2 py-1 text-left overflow-hidden transition flex flex-col justify-center ${genreBlockClasses(prog, isAiringNow, isSelected)}`}
                            >
                              <div className="flex items-center gap-1 min-w-0">
                                {prog.is_live && (
                                  <span className="shrink-0 rounded bg-rose-500/25 px-1 text-[9px] font-bold text-rose-300">
                                    LIVE
                                  </span>
                                )}
                                {prog.is_new && (
                                  <span className="shrink-0 rounded bg-emerald-500/25 px-1 text-[9px] font-bold text-emerald-300">
                                    NEW
                                  </span>
                                )}
                                {prog.is_aed_generated && (
                                  <Sparkles className="w-2.5 h-2.5 shrink-0 text-amber-400" />
                                )}
                                <span className="truncate text-xs font-medium text-white leading-tight">
                                  {prog.display_title}
                                </span>
                              </div>
                              {prog.second_line ? (
                                <div className="truncate text-[10px] text-indigo-200/80 leading-tight mt-0.5">
                                  {prog.second_line}
                                </div>
                              ) : (
                                <div className="truncate text-[10px] text-slate-400 leading-tight mt-0.5">
                                  {formatClock(prog.start_time)} – {formatClock(prog.stop_time)}
                                  {prog.sub_title ? ` • ${prog.sub_title}` : ''}
                                </div>
                              )}
                            </button>
                          );
                        })
                      )}
                    </div>
                  </div>
                  );
                })}
              </div>
            </div>
          </div>
        </div>
      )}

      {/* Programme Inspector Drawer */}
      {inspected && (
        <div className="rounded-xl border border-indigo-500/30 bg-slate-900/90 p-4 shadow-lg">
          <div className="flex items-start justify-between gap-4">
            <div className="flex items-start gap-3.5 min-w-0">
              {inspected.programme.icon_url && (
                <img
                  src={inspected.programme.icon_url}
                  alt={inspected.programme.title}
                  className="h-24 w-16 rounded-lg object-cover border border-slate-700 shrink-0 shadow"
                />
              )}
              <div className="space-y-1 min-w-0">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-xs font-semibold text-indigo-300">
                    {inspected.channel.channel_number != null ? `#${inspected.channel.channel_number} ` : ''}
                    {inspected.channel.custom_name}
                  </span>
                  <span className="text-xs text-slate-500">•</span>
                  <span className="text-xs font-mono text-slate-300">
                    {formatClock(inspected.programme.start_time)} – {formatClock(inspected.programme.stop_time)}
                  </span>
                  {inspected.programme.episode_num && (
                    <span className="rounded bg-slate-800 px-1.5 py-0.5 text-[10px] font-mono text-slate-300">
                      {inspected.programme.episode_num}
                    </span>
                  )}
                  {inspected.programme.category && (
                    <span className="rounded bg-indigo-500/15 border border-indigo-500/30 px-1.5 py-0.5 text-[10px] text-indigo-300">
                      {inspected.programme.category}
                    </span>
                  )}
                  {inspected.programme.is_fallback && (
                    <span className="rounded bg-emerald-500/15 border border-emerald-500/30 px-1.5 py-0.5 text-[10px] text-emerald-300">
                      Fallback EPG
                    </span>
                  )}
                  {inspected.programme.rating && (
                    <span className="rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-slate-300">
                      {inspected.programme.rating}
                    </span>
                  )}
                  {inspected.programme.is_aed_generated && (
                    <span className="inline-flex items-center gap-1 rounded bg-amber-500/15 border border-amber-500/30 px-1.5 py-0.5 text-[10px] text-amber-300">
                      <Sparkles className="w-3 h-3" />
                      AED / AI Generated
                    </span>
                  )}
                </div>
                <h3 className="text-base font-bold text-white">{inspected.programme.display_title}</h3>
                {inspected.programme.second_line && (
                  <p className="text-xs font-medium text-indigo-200">{inspected.programme.second_line}</p>
                )}
                <p className="text-xs text-slate-300 leading-relaxed max-w-4xl">
                  {inspected.programme.description || 'No synopsis available for this programme. Click Posters (TVMaze) or run AI EPG Enricher to auto-fill missing descriptions.'}
                </p>
              </div>
            </div>

            <div className="flex items-center gap-2 shrink-0">
              {new Date(inspected.programme.start_time).getTime() < nowTick && (
                <button
                  type="button"
                  onClick={() => {
                    const startMs = new Date(inspected.programme.start_time).getTime();
                    const stopMs = new Date(inspected.programme.stop_time).getTime();
                    const durationMin = Math.max(15, Math.round((stopMs - startMs) / 60_000));
                    setPlayingChannel({
                      channel: inspected.channel,
                      catchup: {
                        startTime: inspected.programme.start_time,
                        durationMin,
                        programmeTitle: inspected.programme.title,
                      },
                    });
                  }}
                  className="inline-flex items-center gap-1.5 rounded-lg bg-amber-600 hover:bg-amber-500 px-3 py-1.5 text-xs font-semibold text-white"
                  title={
                    inspected.channel.catchup_enabled
                      ? `Play catch-up archive (${inspected.channel.catchup_days}d available)`
                      : 'Attempt timeshift / catch-up playback from upstream provider'
                  }
                >
                  <History className="w-3.5 h-3.5" />
                  Watch Catch-Up
                </button>
              )}
              <button
                type="button"
                onClick={() => setPlayingChannel({ channel: inspected.channel })}
                className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3 py-1.5 text-xs font-semibold text-white"
              >
                <Play className="w-3.5 h-3.5 fill-current" />
                Watch Live
              </button>
              <button
                type="button"
                onClick={() => setInspected(null)}
                className="p-1.5 rounded-lg text-slate-400 hover:text-white hover:bg-slate-800"
              >
                <X className="w-4 h-4" />
              </button>
            </div>
          </div>
        </div>
      )}

      {!inspected && guide && filteredChannels.length > 0 && (
        <div className="flex items-center gap-2 text-[11px] text-slate-500">
          <Info className="w-3.5 h-3.5" />
          <span>Tip: Configure two-line titles and [LIVE]/[NEW] tags inside Layouts &amp; Editor → Layout Settings.</span>
        </div>
      )}

      {alignChannel && activeLayoutId && (
        <TimeShiftAlignModal
          layoutId={activeLayoutId}
          channel={alignChannel}
          onClose={() => setAlignChannel(null)}
          onSaved={() => void guideQuery.refetch()}
        />
      )}

      {playingChannel && activeLayoutId && (
        <ChannelPlayerModal
          layoutId={activeLayoutId}
          channelId={playingChannel.channel.id}
          channelName={playingChannel.channel.custom_name}
          healthResolution={playingChannel.channel.health_resolution}
          catchup={playingChannel.catchup}
          onClose={() => setPlayingChannel(null)}
        />
      )}
    </div>
  );
}
