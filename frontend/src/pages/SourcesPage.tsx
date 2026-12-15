import { FormEvent, useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useVirtualizer } from '@tanstack/react-virtual';
import { Calendar, Plus, RefreshCw, Trash2, Upload, Radio, Server, Search } from 'lucide-react';
import { api } from '../api/client';
import type { Source } from '../types/api';

type CreateMode = 'm3u_url' | 'xc_api' | 'm3u_file';

export function SourcesPage() {
  const qc = useQueryClient();
  const [mode, setMode] = useState<CreateMode>('m3u_url');
  const [name, setName] = useState('');
  const [baseUrl, setBaseUrl] = useState('');
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [autoImportEPG, setAutoImportEPG] = useState(true);
  const [file, setFile] = useState<File | null>(null);
  const [selectedSourceId, setSelectedSourceId] = useState<string | null>(null);
  const [selectedCategoryId, setSelectedCategoryId] = useState<string>('');
  const [langFilter, setLangFilter] = useState<string>('');
  const [channelQuery, setChannelQuery] = useState('');
  const [feedback, setFeedback] = useState<string | null>(null);

  const languagesQuery = useQuery({
    queryKey: ['languages'],
    queryFn: api.listLanguages,
  });

  const sourcesQuery = useQuery({
    queryKey: ['sources'],
    queryFn: api.listSources,
  });

  const categoriesQuery = useQuery({
    queryKey: ['source-categories', selectedSourceId],
    queryFn: () => api.listSourceCategories(selectedSourceId!),
    enabled: Boolean(selectedSourceId),
  });

  const channelsQuery = useQuery({
    queryKey: ['source-channels', selectedSourceId, selectedCategoryId, langFilter, channelQuery],
    queryFn: () =>
      api.listSourceChannels(selectedSourceId!, {
        category_id: selectedCategoryId || undefined,
        lang: langFilter || undefined,
        q: channelQuery || undefined,
        limit: 1000,
      }),
    enabled: Boolean(selectedSourceId),
  });

  const createMutation = useMutation({
    mutationFn: async () => {
      if (mode === 'm3u_file') {
        if (!file) throw new Error('Choose an .m3u or .m3u8 file');
        return api.uploadM3USource(name || file.name, file);
      }
      return api.createSource({
        name,
        source_type: mode,
        base_url: baseUrl,
        username: mode === 'xc_api' ? username : undefined,
        password: mode === 'xc_api' ? password : undefined,
        auto_import_epg: mode === 'xc_api' ? autoImportEPG : undefined,
      });
    },
    onSuccess: (res) => {
      setName('');
      setBaseUrl('');
      setUsername('');
      setPassword('');
      setFile(null);
      const hasAutoEPG = 'epg_source_id' in res && Boolean(res.epg_source_id);
      setFeedback(
        hasAutoEPG
          ? 'Xtream Codes source added & provider XMLTV EPG auto-imported (background sync queued).'
          : 'Source added successfully.',
      );
      void qc.invalidateQueries({ queryKey: ['sources'] });
      if (hasAutoEPG) {
        void qc.invalidateQueries({ queryKey: ['epg-sources'] });
      }
    },
    onError: (err) => setFeedback(err instanceof Error ? err.message : 'Failed to create source'),
  });

  const importEPGMutation = useMutation({
    mutationFn: (id: string) => api.importSourceEPG(id),
    onSuccess: (res) => {
      setFeedback(
        `${res.created ? 'Imported' : 'Updated'} "${res.epg_name}" from provider xmltv.php${
          res.sync_queued ? ' and queued background EPG sync.' : '.'
        }`,
      );
      void qc.invalidateQueries({ queryKey: ['epg-sources'] });
    },
    onError: (err) => setFeedback(err instanceof Error ? err.message : 'Failed to import XC EPG'),
  });

  const syncMutation = useMutation({
    mutationFn: (id: string) => api.syncSource(id),
    onSuccess: (res) => {
      setFeedback(
        `Synced ${res.stats.channels_upserted.toLocaleString()} channels across ${res.stats.categories_upserted} categories in ${res.stats.duration_ms}ms.`,
      );
      void qc.invalidateQueries({ queryKey: ['sources'] });
      void qc.invalidateQueries({ queryKey: ['source-categories'] });
      void qc.invalidateQueries({ queryKey: ['source-channels'] });
    },
    onError: (err) => setFeedback(err instanceof Error ? err.message : 'Sync failed'),
  });

  const deleteMutation = useMutation({
    mutationFn: (id: string) => api.deleteSource(id),
    onSuccess: (_data, id) => {
      if (selectedSourceId === id) setSelectedSourceId(null);
      void qc.invalidateQueries({ queryKey: ['sources'] });
    },
  });

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    setFeedback(null);
    createMutation.mutate();
  };

  const rawChannels = channelsQuery.data?.channels ?? [];
  const parentRef = useRef<HTMLDivElement>(null);
  const rowVirtualizer = useVirtualizer({
    count: rawChannels.length,
    getScrollElement: () => parentRef.current,
    estimateSize: () => 42,
    overscan: 15,
  });

  const badgeLabel = (t: Source['source_type']) => {
    if (t === 'xc_api') return 'Xtream Codes';
    if (t === 'm3u_file') return 'M3U File';
    return 'M3U URL';
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
        <div className="mb-1 text-[10px] font-semibold uppercase tracking-[.16em] text-indigo-300">Build / Providers</div>
        <h2 className="text-2xl font-bold tracking-tight text-white">IPTV Sources</h2>
        <p className="mt-1 max-w-2xl text-sm text-slate-400">
          Connect unlimited M3U playlists and Xtream Codes (XC) providers. Credentials are encrypted at rest with AES-256-GCM.
        </p>
        </div>
        <div className="rounded-full border border-emerald-400/15 bg-emerald-400/[.06] px-3 py-1.5 text-xs text-emerald-300">Encrypted credentials</div>
      </div>

      {/* Add Source Card */}
      <div className="app-panel p-5">
        <div className="flex flex-wrap gap-2 mb-4">
          {(
            [
              ['m3u_url', 'M3U URL'],
              ['xc_api', 'Xtream Codes (XC API)'],
              ['m3u_file', 'Upload M3U File'],
            ] as const
          ).map(([val, label]) => (
            <button
              key={val}
              type="button"
              onClick={() => setMode(val)}
              className={`px-3.5 py-1.5 rounded-lg text-xs font-medium transition ${
                mode === val
                  ? 'bg-indigo-500/20 text-indigo-100 ring-1 ring-inset ring-indigo-400/30'
                  : 'bg-white/[.04] text-slate-400 hover:bg-white/[.08] hover:text-slate-200'
              }`}
            >
              {label}
            </button>
          ))}
        </div>

        <form onSubmit={handleSubmit} className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-3">
          <input
            type="text"
            placeholder="Provider Name (e.g. Primary XC)"
            value={name}
            onChange={(e) => setName(e.target.value)}
            required={mode !== 'm3u_file'}
            className="rounded-lg border border-white/[.12] bg-slate-950/80 px-3 py-2 text-sm text-white placeholder:text-slate-600 focus:border-indigo-500 focus:outline-none"
          />

          {mode !== 'm3u_file' ? (
            <input
              type="url"
              placeholder={mode === 'xc_api' ? 'http://provider.example:8080' : 'https://provider.example/get.php?...'}
              value={baseUrl}
              onChange={(e) => setBaseUrl(e.target.value)}
              required
              className="rounded-lg border border-white/[.12] bg-slate-950/80 px-3 py-2 text-sm text-white placeholder:text-slate-600 focus:border-indigo-500 focus:outline-none"
            />
          ) : (
            <label className="flex items-center gap-2 rounded-lg border border-dashed border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-300 cursor-pointer hover:border-indigo-500">
              <Upload className="w-4 h-4 text-indigo-400" />
              <span className="truncate">{file ? file.name : 'Choose .m3u / .m3u8 file'}</span>
              <input
                type="file"
                accept=".m3u,.m3u8,text/plain"
                className="hidden"
                onChange={(e) => setFile(e.target.files?.[0] ?? null)}
              />
            </label>
          )}

          {mode === 'xc_api' && (
            <>
              <input
                type="text"
                placeholder="XC Username"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                required
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
              />
              <input
                type="password"
                placeholder="XC Password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                required
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
              />
            </>
          )}

          <button
            type="submit"
            disabled={createMutation.isPending}
            className="inline-flex items-center justify-center gap-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 px-4 py-2 text-sm font-semibold text-white"
          >
            <Plus className="w-4 h-4" />
            {createMutation.isPending ? 'Saving...' : mode === 'm3u_file' ? 'Upload & Sync' : 'Add Source'}
          </button>

          {mode === 'xc_api' && (
            <label className="md:col-span-2 lg:col-span-4 inline-flex items-center gap-2 text-xs text-slate-300 cursor-pointer pt-1">
              <input
                type="checkbox"
                checked={autoImportEPG}
                onChange={(e) => setAutoImportEPG(e.target.checked)}
                className="rounded border-slate-700 bg-slate-950 text-indigo-600 focus:ring-indigo-500"
              />
              <span>
                Auto-import provider&apos;s XMLTV EPG (<code className="text-indigo-300">xmltv.php</code>) and queue automatic guide sync
              </span>
            </label>
          )}
        </form>

        {feedback && (
          <p className="mt-3 text-xs text-indigo-300 bg-indigo-500/10 border border-indigo-500/30 rounded-lg px-3 py-2">
            {feedback}
          </p>
        )}
      </div>

      {/* Sources List */}
      <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4">
        {(sourcesQuery.data?.sources ?? []).map((src) => (
          <div
            key={src.id}
            className={`rounded-xl border p-4 transition ${
              selectedSourceId === src.id
                ? 'border-indigo-500 bg-slate-900'
                : 'border-slate-800 bg-slate-900/50 hover:border-slate-700'
            }`}
          >
            <div className="flex items-start justify-between gap-2">
              <div className="flex items-center gap-2.5 min-w-0">
                {src.source_type === 'xc_api' ? (
                  <Server className="w-5 h-5 text-emerald-400 shrink-0" />
                ) : (
                  <Radio className="w-5 h-5 text-indigo-400 shrink-0" />
                )}
                <div className="min-w-0">
                  <h3 className="font-semibold text-white truncate">{src.name}</h3>
                  <span className="inline-block mt-0.5 text-[11px] px-2 py-0.5 rounded bg-slate-800 text-slate-300">
                    {badgeLabel(src.source_type)}
                  </span>
                </div>
              </div>
              <button
                type="button"
                onClick={() => deleteMutation.mutate(src.id)}
                className="p-1.5 text-slate-500 hover:text-rose-400 transition"
                title="Delete source"
              >
                <Trash2 className="w-4 h-4" />
              </button>
            </div>

            <div className="grid grid-cols-2 gap-2 mt-4 text-xs text-slate-400">
              <div className="rounded-lg bg-slate-950/70 px-2.5 py-2">
                <div className="text-slate-500">Categories</div>
                <div className="text-base font-semibold text-white">{src.category_count.toLocaleString()}</div>
              </div>
              <div className="rounded-lg bg-slate-950/70 px-2.5 py-2">
                <div className="text-slate-500">Active Channels</div>
                <div className="text-base font-semibold text-white">{src.channel_count.toLocaleString()}</div>
              </div>
            </div>

            {src.last_sync_error && (
              <p className="mt-2 text-xs text-rose-400 truncate" title={src.last_sync_error}>
                Error: {src.last_sync_error}
              </p>
            )}

            <div className="flex items-center gap-2 mt-4">
              <button
                type="button"
                onClick={() => syncMutation.mutate(src.id)}
                disabled={syncMutation.isPending}
                className="flex-1 inline-flex items-center justify-center gap-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 px-3 py-1.5 text-xs font-medium text-white"
              >
                <RefreshCw className={`w-3.5 h-3.5 ${syncMutation.isPending ? 'animate-spin' : ''}`} />
                Sync Now
              </button>
              <button
                type="button"
                onClick={() => {
                  setSelectedSourceId(src.id);
                  setSelectedCategoryId('');
                  setChannelQuery('');
                }}
                className="flex-1 rounded-lg border border-indigo-500/40 bg-indigo-600/15 hover:bg-indigo-600/25 px-3 py-1.5 text-xs font-medium text-indigo-300"
              >
                Browse
              </button>
              {src.source_type === 'xc_api' && (
                <button
                  type="button"
                  onClick={() => importEPGMutation.mutate(src.id)}
                  disabled={importEPGMutation.isPending}
                  className="inline-flex items-center justify-center gap-1 rounded-lg border border-emerald-500/40 bg-emerald-600/15 hover:bg-emerald-600/25 px-2.5 py-1.5 text-xs font-medium text-emerald-300"
                  title="Auto-import this Xtream Codes provider's xmltv.php EPG feed"
                >
                  <Calendar className="w-3.5 h-3.5" />
                  EPG
                </button>
              )}
            </div>
          </div>
        ))}
      </div>

      {/* Virtualized Raw Channel Inspector */}
      {selectedSourceId && (
        <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-3">
          <div className="flex flex-wrap items-center gap-3">
            <h3 className="text-sm font-semibold text-white">
              Raw Provider Snapshot ({(channelsQuery.data?.total ?? 0).toLocaleString()} channels)
            </h3>
            <select
              value={selectedCategoryId}
              onChange={(e) => setSelectedCategoryId(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-1.5 text-xs text-white"
            >
              <option value="">All Categories</option>
              {(categoriesQuery.data?.categories ?? []).map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name} ({c.channel_count})
                </option>
              ))}
            </select>
            <select
              value={langFilter}
              onChange={(e) => setLangFilter(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-1.5 text-xs text-white"
            >
              <option value="">All Languages</option>
              {(languagesQuery.data?.languages ?? []).map((l) => (
                <option key={l.code} value={l.code}>
                  {l.name}
                </option>
              ))}
            </select>
            <div className="relative flex-1 min-w-[200px]">
              <Search className="w-3.5 h-3.5 text-slate-500 absolute left-3 top-2.5" />
              <input
                type="text"
                value={channelQuery}
                onChange={(e) => setChannelQuery(e.target.value)}
                placeholder="Filter by channel name or tvg-id..."
                className="w-full rounded-lg border border-slate-700 bg-slate-950 pl-8 pr-3 py-1.5 text-xs text-white focus:border-indigo-500 focus:outline-none"
              />
            </div>
          </div>

          <div
            ref={parentRef}
            className="h-80 overflow-auto rounded-lg border border-slate-800 bg-slate-950"
          >
            <div style={{ height: `${rowVirtualizer.getTotalSize()}px`, position: 'relative' }}>
              {rowVirtualizer.getVirtualItems().map((vRow) => {
                const ch = rawChannels[vRow.index];
                return (
                  <div
                    key={ch.id}
                    style={{
                      position: 'absolute',
                      top: 0,
                      left: 0,
                      width: '100%',
                      height: `${vRow.size}px`,
                      transform: `translateY(${vRow.start}px)`,
                    }}
                    className="flex items-center gap-3 px-3 border-b border-slate-900 text-xs"
                  >
                    <span className="w-40 truncate text-slate-400">{ch.category_name}</span>
                    <span className="flex-1 truncate font-medium text-slate-100">{ch.raw_name}</span>
                    <span className="w-40 truncate font-mono text-[11px] text-indigo-300">
                      {ch.tvg_id || '—'}
                    </span>
                  </div>
                );
              })}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
