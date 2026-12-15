import { FormEvent, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Calendar, CheckCircle2, Globe, Plus, RefreshCw, Search, Sparkles, Trash2, Upload } from 'lucide-react';
import { api } from '../api/client';

export function EPGPage() {
  const qc = useQueryClient();
  const [sourceKind, setSourceKind] = useState<'xmltv_url' | 'curated_api'>('xmltv_url');
  const [name, setName] = useState('');
  const [url, setUrl] = useState('');
  const [apiKey, setApiKey] = useState('');
  const [uploadName, setUploadName] = useState('');
  const [file, setFile] = useState<File | null>(null);
  const [searchQ, setSearchQ] = useState('');
  const [countryFilter, setCountryFilter] = useState('');
  const [langFilter, setLangFilter] = useState('');
  const [presetLangFilter, setPresetLangFilter] = useState('');
  const [typeFilter, setTypeFilter] = useState('');
  const [feedback, setFeedback] = useState<string | null>(null);

  const languagesQuery = useQuery({
    queryKey: ['languages'],
    queryFn: api.listLanguages,
  });

  const epgSourcesQuery = useQuery({
    queryKey: ['epg-sources'],
    queryFn: api.listEPGSources,
  });

  const presetsQuery = useQuery({
    queryKey: ['epg-presets', presetLangFilter],
    queryFn: () => api.listEPGPresets(presetLangFilter || undefined),
  });

  const installPresetMutation = useMutation({
    mutationFn: (presetId: string) => api.installEPGPreset(presetId),
    onSuccess: (res) => {
      setFeedback(
        `${res.created ? 'Installed' : 'Updated'} "${res.name}"${
          res.sync_queued ? ' and queued background EPG sync!' : '.'
        }`,
      );
      void qc.invalidateQueries({ queryKey: ['epg-sources'] });
      void qc.invalidateQueries({ queryKey: ['epg-presets'] });
    },
    onError: (err) => setFeedback(err instanceof Error ? err.message : 'Failed to install EPG preset'),
  });

  const countriesQuery = useQuery({
    queryKey: ['epg-countries'],
    queryFn: api.listEPGCountries,
  });

  const epgChannelsQuery = useQuery({
    queryKey: ['epg-channels', searchQ, countryFilter, langFilter, typeFilter],
    queryFn: () =>
      api.searchEPGChannels({
        q: searchQ || undefined,
        country: countryFilter || undefined,
        lang: langFilter || undefined,
        epgType: typeFilter || undefined,
      }),
  });

  const addUrlMutation = useMutation({
    mutationFn: () =>
      api.createEPGSource({
        name,
        epg_type: sourceKind,
        url,
        api_key: sourceKind === 'curated_api' ? apiKey : undefined,
      }),
    onSuccess: () => {
      setName('');
      setUrl('');
      setApiKey('');
      setFeedback('EPG source added. Click Sync Now to ingest.');
      void qc.invalidateQueries({ queryKey: ['epg-sources'] });
    },
    onError: (err) => setFeedback(err instanceof Error ? err.message : 'Failed to add EPG source'),
  });

  const uploadMutation = useMutation({
    mutationFn: () => {
      if (!file) throw new Error('Select an .xml, .xml.gz, or .zip file');
      return api.uploadEPGSource(uploadName || file.name, file);
    },
    onSuccess: (res) => {
      setUploadName('');
      setFile(null);
      setFeedback(
        `Ingested ${res.stats.channels_upserted} EPG channels and ${res.stats.programmes_inserted.toLocaleString()} programmes in ${res.stats.duration_ms}ms.`,
      );
      void qc.invalidateQueries({ queryKey: ['epg-sources'] });
      void qc.invalidateQueries({ queryKey: ['epg-channels'] });
      void qc.invalidateQueries({ queryKey: ['epg-countries'] });
    },
    onError: (err) => setFeedback(err instanceof Error ? err.message : 'Upload failed'),
  });

  const syncMutation = useMutation({
    mutationFn: (id: string) => api.syncEPGSource(id),
    onSuccess: (res) => {
      setFeedback(
        `Synced ${res.stats.channels_upserted} EPG channels and ${res.stats.programmes_inserted.toLocaleString()} programmes in ${res.stats.duration_ms}ms.`,
      );
      void qc.invalidateQueries({ queryKey: ['epg-sources'] });
      void qc.invalidateQueries({ queryKey: ['epg-channels'] });
      void qc.invalidateQueries({ queryKey: ['epg-countries'] });
    },
    onError: (err) => setFeedback(err instanceof Error ? err.message : 'EPG sync failed'),
  });

  const deleteMutation = useMutation({
    mutationFn: (id: string) => api.deleteEPGSource(id),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['epg-sources'] });
      void qc.invalidateQueries({ queryKey: ['epg-channels'] });
      void qc.invalidateQueries({ queryKey: ['epg-countries'] });
    },
  });

  const handleAddUrl = (e: FormEvent) => {
    e.preventDefault();
    setFeedback(null);
    addUrlMutation.mutate();
  };

  const handleUpload = (e: FormEvent) => {
    e.preventDefault();
    setFeedback(null);
    uploadMutation.mutate();
  };

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-2xl font-bold text-white">EPG Sources &amp; Curated Catalog</h2>
        <p className="text-sm text-slate-400">
          Stream-parse external XMLTV guides (`.xml`, `.xml.gz`, `.zip`), install free regional EPG presets in one click, or connect a Curated EPG catalog service.
        </p>
      </div>

      {/* One-Click Regional EPG Directory */}
      <div className="rounded-xl border border-indigo-500/30 bg-slate-900/70 p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h3 className="text-sm font-semibold text-white flex items-center gap-2">
              <Sparkles className="w-4 h-4 text-indigo-400" />
              One-Click Regional EPG Directory (Free Public XMLTV)
            </h3>
            <p className="text-xs text-slate-400">
              Add verified open `.xml.gz` regional guides in one click — StreamForge automatically trims them to only your selected channels and refreshes every 12h.
            </p>
          </div>
          <select
            value={presetLangFilter}
            onChange={(e) => setPresetLangFilter(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white"
          >
            <option value="">All Languages</option>
            {(languagesQuery.data?.languages ?? []).map((l) => (
              <option key={l.code} value={l.code}>
                {l.name}
              </option>
            ))}
          </select>
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-5 gap-2.5">
          {(presetsQuery.data?.presets ?? []).map((p) => (
            <div
              key={p.id}
              className="rounded-lg border border-slate-800 bg-slate-950/70 p-3 flex flex-col justify-between gap-2"
            >
              <div className="space-y-1">
                <div className="flex items-center justify-between gap-1.5">
                  <span className="rounded bg-indigo-500/15 border border-indigo-500/30 px-1.5 py-0.5 text-[10px] font-mono font-bold text-indigo-300">
                    {p.country_code}
                  </span>
                  <span className="text-[10px] text-slate-500">
                    {p.language_name} • {p.region}
                  </span>
                </div>
                <div className="text-xs font-semibold text-white leading-snug">{p.name}</div>
                <p className="text-[11px] text-slate-400 leading-snug line-clamp-2">{p.description}</p>
              </div>

              <button
                type="button"
                onClick={() => installPresetMutation.mutate(p.id)}
                disabled={installPresetMutation.isPending}
                className={`w-full inline-flex items-center justify-center gap-1 rounded-md px-2.5 py-1.5 text-[11px] font-medium transition ${
                  p.already_added
                    ? 'border border-emerald-500/30 bg-emerald-500/10 text-emerald-300 hover:bg-emerald-500/20'
                    : 'bg-indigo-600 hover:bg-indigo-500 text-white'
                }`}
              >
                {p.already_added ? (
                  <>
                    <CheckCircle2 className="w-3 h-3" />
                    Added (Re-Sync)
                  </>
                ) : (
                  <>
                    <Plus className="w-3 h-3" />
                    Add &amp; Sync
                  </>
                )}
              </button>
            </div>
          ))}
        </div>
      </div>

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        <form onSubmit={handleAddUrl} className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-3">
          <div className="flex items-center justify-between">
            <h3 className="text-sm font-semibold text-white">Add External / Curated EPG</h3>
            <div className="flex gap-1.5">
              {(
                [
                  ['xmltv_url', 'XMLTV URL'],
                  ['curated_api', 'Curated EPG API'],
                ] as const
              ).map(([val, label]) => (
                <button
                  key={val}
                  type="button"
                  onClick={() => setSourceKind(val)}
                  className={`px-2.5 py-1 rounded text-[11px] font-medium ${
                    sourceKind === val
                      ? 'bg-indigo-600 text-white'
                      : 'bg-slate-800 text-slate-300 hover:bg-slate-700'
                  }`}
                >
                  {label}
                </button>
              ))}
            </div>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
            <input
              type="text"
              placeholder={sourceKind === 'curated_api' ? 'Curated EPG Hub' : 'Guide Name (e.g. US XMLTV)'}
              value={name}
              onChange={(e) => setName(e.target.value)}
              required
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
            />
            <input
              type="url"
              placeholder={
                sourceKind === 'curated_api'
                  ? 'https://epg-cdn.example/catalog'
                  : 'https://epg.example/guide.xml.gz'
              }
              value={url}
              onChange={(e) => setUrl(e.target.value)}
              required
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
            />
            {sourceKind === 'curated_api' && (
              <input
                type="password"
                placeholder="Curated API Key / Subscription Token (optional)"
                value={apiKey}
                onChange={(e) => setApiKey(e.target.value)}
                className="sm:col-span-2 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
              />
            )}
          </div>
          <button
            type="submit"
            disabled={addUrlMutation.isPending}
            className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3.5 py-2 text-xs font-semibold text-white"
          >
            <Plus className="w-4 h-4" />
            {sourceKind === 'curated_api' ? 'Add Curated EPG Service' : 'Add XMLTV URL'}
          </button>
        </form>

        <form onSubmit={handleUpload} className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-3">
          <h3 className="text-sm font-semibold text-white">Upload Local XMLTV (.xml, .xml.gz, .zip)</h3>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
            <input
              type="text"
              placeholder="Guide Name (optional)"
              value={uploadName}
              onChange={(e) => setUploadName(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
            />
            <label className="flex items-center gap-2 rounded-lg border border-dashed border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-300 cursor-pointer hover:border-indigo-500">
              <Upload className="w-4 h-4 text-indigo-400" />
              <span className="truncate">{file ? file.name : 'Choose XMLTV file'}</span>
              <input
                type="file"
                accept=".xml,.gz,.zip"
                className="hidden"
                onChange={(e) => setFile(e.target.files?.[0] ?? null)}
              />
            </label>
          </div>
          <button
            type="submit"
            disabled={uploadMutation.isPending || !file}
            className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 px-3.5 py-2 text-xs font-semibold text-white"
          >
            <Upload className="w-4 h-4" />
            {uploadMutation.isPending ? 'Ingesting...' : 'Upload & Ingest'}
          </button>
        </form>
      </div>

      {feedback && (
        <p className="text-xs text-indigo-300 bg-indigo-500/10 border border-indigo-500/30 rounded-lg px-3 py-2">
          {feedback}
        </p>
      )}

      <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
        {(epgSourcesQuery.data?.epg_sources ?? []).map((src) => (
          <div key={src.id} className="rounded-xl border border-slate-800 bg-slate-900/60 p-4 space-y-3">
            <div className="flex items-start justify-between">
              <div className="flex items-center gap-2">
                {src.epg_type === 'curated_api' ? (
                  <Globe className="w-4 h-4 text-emerald-400" />
                ) : (
                  <Calendar className="w-4 h-4 text-amber-400" />
                )}
                <div>
                  <h3 className="font-semibold text-white text-sm">{src.name}</h3>
                  <span className="text-[10px] uppercase tracking-wider text-slate-400">
                    {src.epg_type === 'curated_api' ? 'Curated Catalog' : 'XMLTV Feed'}
                  </span>
                </div>
              </div>
              <button
                type="button"
                onClick={() => deleteMutation.mutate(src.id)}
                className="text-slate-500 hover:text-rose-400"
              >
                <Trash2 className="w-4 h-4" />
              </button>
            </div>
            <div className="grid grid-cols-2 gap-2 text-xs">
              <div className="rounded-lg bg-slate-950 p-2">
                <div className="text-slate-500">Channels</div>
                <div className="font-semibold text-white text-sm">{src.channel_count.toLocaleString()}</div>
              </div>
              <div className="rounded-lg bg-slate-950 p-2">
                <div className="text-slate-500">Programmes</div>
                <div className="font-semibold text-white text-sm">{src.programme_count.toLocaleString()}</div>
              </div>
            </div>
            <button
              type="button"
              onClick={() => syncMutation.mutate(src.id)}
              disabled={syncMutation.isPending}
              className="w-full inline-flex items-center justify-center gap-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 py-1.5 text-xs font-medium text-white"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${syncMutation.isPending ? 'animate-spin' : ''}`} />
              Sync Guide
            </button>
          </div>
        ))}
      </div>

      {/* EPG & Curated Catalog Browser */}
      <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2.5">
          <h3 className="text-sm font-semibold text-white">EPG &amp; Curated Channel Browser</h3>
          <div className="flex flex-wrap items-center gap-2">
            <select
              value={typeFilter}
              onChange={(e) => setTypeFilter(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white"
            >
              <option value="">All Sources</option>
              <option value="curated_api">Curated EPG Only</option>
              <option value="xmltv_url">External XMLTV Only</option>
            </select>
            <select
              value={langFilter}
              onChange={(e) => setLangFilter(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white"
            >
              <option value="">All Languages</option>
              {(languagesQuery.data?.languages ?? []).map((l) => (
                <option key={l.code} value={l.code}>
                  {l.name}
                </option>
              ))}
            </select>
            <select
              value={countryFilter}
              onChange={(e) => setCountryFilter(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white"
            >
              <option value="">All Countries</option>
              {(countriesQuery.data?.countries ?? []).map((c) => (
                <option key={c.code} value={c.code}>
                  {c.code} ({c.count})
                </option>
              ))}
            </select>
            <div className="relative w-64">
              <Search className="w-3.5 h-3.5 text-slate-500 absolute left-3 top-2.5" />
              <input
                type="text"
                value={searchQ}
                onChange={(e) => setSearchQ(e.target.value)}
                placeholder="Fuzzy search XMLTV ID or name..."
                className="w-full rounded-lg border border-slate-700 bg-slate-950 pl-8 pr-3 py-1.5 text-xs text-white focus:border-indigo-500 focus:outline-none"
              />
            </div>
          </div>
        </div>
        <div className="max-h-72 overflow-auto divide-y divide-slate-800/70 rounded-lg border border-slate-800 bg-slate-950">
          {(epgChannelsQuery.data?.channels ?? []).map((c) => (
            <div key={c.id} className="flex items-center justify-between px-3 py-2 text-xs">
              <div className="flex items-center gap-2 min-w-0">
                {c.country_code && (
                  <span className="px-1.5 py-0.5 rounded bg-emerald-500/15 text-emerald-300 font-mono text-[10px]">
                    {c.country_code}
                  </span>
                )}
                <span className="font-medium text-white truncate">{c.display_name}</span>
                <span className="font-mono text-indigo-400 truncate">{c.xmltv_id}</span>
              </div>
              <span className="text-slate-500 shrink-0 ml-2">{c.epg_source_name}</span>
            </div>
          ))}
          {(epgChannelsQuery.data?.channels ?? []).length === 0 && (
            <div className="p-6 text-center text-xs text-slate-500">
              No EPG channels match your filters yet.
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
