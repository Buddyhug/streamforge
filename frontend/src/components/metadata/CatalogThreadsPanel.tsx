import { FormEvent, useEffect, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  ExternalLink,
  Film,
  Link2,
  Layers3,
  Loader2,
  Plus,
  RefreshCw,
  Save,
  Sparkles,
  Trash2,
  Tv,
} from 'lucide-react';
import { api } from '../../api/client';
import type { CatalogThread } from '../../types/api';

const inputClass = 'w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-xs text-white focus:border-indigo-500 focus:outline-none';

function mediaLabel(mediaType: CatalogThread['media_type']): string {
  if (mediaType === 'movie') return 'Movies';
  if (mediaType === 'series') return 'Shows';
  return 'Movies + shows';
}

export function CatalogThreadsPanel() {
  const qc = useQueryClient();
  const [selectedID, setSelectedID] = useState('');
  const [traktClientID, setTraktClientID] = useState('');
  const [traktAccessToken, setTraktAccessToken] = useState('');
  const [settingsMessage, setSettingsMessage] = useState<string | null>(null);
  const [formMessage, setFormMessage] = useState<string | null>(null);
  const [name, setName] = useState('My ChillLink picks');
  const [description, setDescription] = useState('');
  const [mediaType, setMediaType] = useState<'movie' | 'series' | 'mixed'>('movie');
  const [provider, setProvider] = useState<'trakt' | 'chilllink'>('trakt');
  const [sourceRef, setSourceRef] = useState('movies/popular');
  const [matchSourceID, setMatchSourceID] = useState('');
  const [matchMessage, setMatchMessage] = useState<string | null>(null);

  const settingsQuery = useQuery({
    queryKey: ['catalog-settings'],
    queryFn: api.getCatalogSettings,
  });
  const threadsQuery = useQuery({
    queryKey: ['catalog-threads'],
    queryFn: api.listCatalogThreads,
  });
  const threads = threadsQuery.data?.threads ?? [];
  const sourcesQuery = useQuery({
    queryKey: ['sources'],
    queryFn: api.listSources,
  });
  const xcSources = (sourcesQuery.data?.sources ?? []).filter((source) => source.source_type === 'xc_api');

  useEffect(() => {
    if (!selectedID && threads.length > 0) setSelectedID(threads[0].id);
  }, [selectedID, threads]);

  useEffect(() => {
    if (!matchSourceID && xcSources.length > 0) setMatchSourceID(xcSources[0].id);
  }, [matchSourceID, xcSources]);

  const itemsQuery = useQuery({
    queryKey: ['catalog-thread-items', selectedID],
    queryFn: () => api.listCatalogThreadItems(selectedID, 12),
    enabled: Boolean(selectedID),
  });

  const saveSettingsMut = useMutation({
    mutationFn: () =>
      api.updateCatalogSettings({
        ...(traktClientID.trim() ? { trakt_client_id: traktClientID.trim() } : {}),
        ...(traktAccessToken.trim() ? { trakt_access_token: traktAccessToken.trim() } : {}),
      }),
    onSuccess: () => {
      setTraktClientID('');
      setTraktAccessToken('');
      setSettingsMessage('Trakt credentials saved encrypted.');
      qc.invalidateQueries({ queryKey: ['catalog-settings'] });
    },
    onError: (error) => setSettingsMessage(`Save failed: ${(error as Error).message}`),
  });

  const syncMut = useMutation({
    mutationFn: (id: string) => api.syncCatalogThread(id),
    onSuccess: (result) => {
      setFormMessage(`Synced ${result.items_fetched} catalog items.`);
      qc.invalidateQueries({ queryKey: ['catalog-threads'] });
      qc.invalidateQueries({ queryKey: ['catalog-thread-items'] });
    },
    onError: (error) => setFormMessage(`Sync failed: ${(error as Error).message}`),
  });

  const createMut = useMutation({
    mutationFn: () =>
      api.createCatalogThread({
        name: name.trim(),
        description: description.trim(),
        media_type: mediaType,
        source_provider: provider,
        source_ref: sourceRef.trim(),
        max_items: 50,
      }),
    onSuccess: (thread) => {
      setSelectedID(thread.id);
      setFormMessage('Catalog thread created. Sync it when you are ready.');
      qc.invalidateQueries({ queryKey: ['catalog-threads'] });
    },
    onError: (error) => setFormMessage(`Create failed: ${(error as Error).message}`),
  });

  const deleteMut = useMutation({
    mutationFn: (id: string) => api.deleteCatalogThread(id),
    onSuccess: () => {
      setSelectedID('');
      setFormMessage('Catalog thread removed.');
      qc.invalidateQueries({ queryKey: ['catalog-threads'] });
    },
    onError: (error) => setFormMessage(`Delete failed: ${(error as Error).message}`),
  });

  const handleProviderChange = (next: 'trakt' | 'chilllink') => {
    setProvider(next);
    setSourceRef(next === 'trakt' ? 'movies/popular' : 'https://link.chillio.app/your-feed.json');
    if (next === 'chilllink') setMediaType('mixed');
  };

  const handleCreate = (event: FormEvent) => {
    event.preventDefault();
    if (!name.trim() || !sourceRef.trim()) return;
    createMut.mutate();
  };

  const selectedThread = threads.find((thread) => thread.id === selectedID);
  const items = itemsQuery.data?.items ?? [];
  const matchesQuery = useQuery({
    queryKey: ['catalog-matches', selectedID, matchSourceID],
    queryFn: () => api.listCatalogMatches(selectedID, matchSourceID),
    enabled: Boolean(selectedID && matchSourceID),
  });
  const matches = matchesQuery.data?.matches ?? [];
  const reviewMatches = matches.filter((match) => !match.is_approved);
  const matchMut = useMutation({
    mutationFn: () => api.matchCatalogThread(selectedID, matchSourceID),
    onSuccess: (result) => {
      setMatchMessage(`${result.approved} approved · ${result.needs_review} need review · ${result.unmatched} unmatched.`);
      qc.invalidateQueries({ queryKey: ['catalog-matches'] });
    },
    onError: (error) => setMatchMessage(`Match failed: ${(error as Error).message}`),
  });
  const approveMut = useMutation({
    mutationFn: (input: { id: string; approved: boolean }) => api.setCatalogMatchApproval(input.id, input.approved),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['catalog-matches'] }),
    onError: (error) => setMatchMessage(`Approval failed: ${(error as Error).message}`),
  });

  return (
    <section className="rounded-xl border border-indigo-500/20 bg-gradient-to-br from-indigo-500/[.08] via-slate-900/70 to-slate-900/70 p-5 space-y-5">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <h2 className="text-sm font-semibold text-white flex items-center gap-2">
            <Layers3 className="w-4 h-4 text-indigo-300" />
            Catalog threads
          </h2>
          <p className="text-xs text-slate-400 mt-1 max-w-2xl">
            Precreated movie and show lists that can link to playable XC titles. Matching stores stable IDs only; raw provider categories, credentials, and stream URLs stay untouched.
          </p>
        </div>
        <div className="rounded-lg border border-slate-700/80 bg-slate-950/60 px-3 py-2 text-[11px] text-slate-400">
          <span className="text-indigo-300 font-semibold">{threads.length}</span> threads ·{' '}
          <span className="text-emerald-300 font-semibold">{threads.filter((thread) => thread.last_sync_status === 'ok').length}</span> synced
        </div>
      </div>

      <div className="grid grid-cols-1 xl:grid-cols-[minmax(250px,0.8fr)_minmax(0,1.4fr)] gap-4">
        <div className="space-y-4">
          <div className="rounded-lg border border-slate-800 bg-slate-950/55 p-4 space-y-3">
            <div className="text-xs font-semibold text-slate-200 flex items-center gap-2">
              <Sparkles className="w-3.5 h-3.5 text-amber-300" /> Trakt connection
            </div>
            <p className="text-[11px] text-slate-500">
              Public Trakt categories need a client ID. An access token is optional and reserved for personal lists later.
            </p>
            <input value={traktClientID} onChange={(event) => setTraktClientID(event.target.value)} placeholder={settingsQuery.data?.has_trakt_client_id ? 'Client ID already saved' : 'Trakt client ID'} className={inputClass} type="password" autoComplete="off" />
            <input value={traktAccessToken} onChange={(event) => setTraktAccessToken(event.target.value)} placeholder={settingsQuery.data?.has_trakt_access_token ? 'Access token already saved' : 'Optional access token'} className={inputClass} type="password" autoComplete="off" />
            <button type="button" onClick={() => saveSettingsMut.mutate()} disabled={saveSettingsMut.isPending || (!traktClientID.trim() && !traktAccessToken.trim())} className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-500 px-3 py-2 text-xs font-semibold text-white hover:bg-indigo-400 disabled:opacity-50">
              {saveSettingsMut.isPending ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Save className="w-3.5 h-3.5" />}
              Save encrypted credentials
            </button>
            {settingsMessage && <p className="text-[11px] text-slate-300">{settingsMessage}</p>}
          </div>

          <form onSubmit={handleCreate} className="rounded-lg border border-slate-800 bg-slate-950/55 p-4 space-y-3">
            <div className="text-xs font-semibold text-slate-200 flex items-center gap-2">
              <Plus className="w-3.5 h-3.5 text-emerald-300" /> Add a custom thread
            </div>
            <input value={name} onChange={(event) => setName(event.target.value)} placeholder="Thread name" className={inputClass} />
            <input value={description} onChange={(event) => setDescription(event.target.value)} placeholder="Short description (optional)" className={inputClass} />
            <div className="grid grid-cols-2 gap-2">
              <select value={provider} onChange={(event) => handleProviderChange(event.target.value as 'trakt' | 'chilllink')} className={inputClass}>
                <option value="trakt">Trakt</option>
                <option value="chilllink">ChillLink feed</option>
              </select>
              <select value={mediaType} onChange={(event) => setMediaType(event.target.value as 'movie' | 'series' | 'mixed')} className={inputClass}>
                <option value="movie">Movies</option>
                <option value="series">Shows</option>
                <option value="mixed">Mixed</option>
              </select>
            </div>
            <input value={sourceRef} onChange={(event) => setSourceRef(event.target.value)} placeholder={provider === 'trakt' ? 'movies/popular or lists/123/items/movie' : 'https://link.chillio.app/feed.json'} className={inputClass} />
            <p className="text-[10px] text-slate-500">
              {provider === 'trakt' ? 'Use a relative Trakt path such as movies/trending or shows/popular.' : 'Paste a ChillLink-compatible JSON feed URL. Query tokens are encrypted at rest.'}
            </p>
            <button type="submit" disabled={createMut.isPending || !name.trim() || !sourceRef.trim()} className="w-full inline-flex items-center justify-center gap-1.5 rounded-lg border border-emerald-400/30 bg-emerald-500/10 px-3 py-2 text-xs font-semibold text-emerald-200 hover:bg-emerald-500/20 disabled:opacity-50">
              {createMut.isPending ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Plus className="w-3.5 h-3.5" />}
              Create thread
            </button>
            {formMessage && <p className="text-[11px] text-slate-300">{formMessage}</p>}
          </form>
        </div>

        <div className="space-y-3 min-w-0">
          {threadsQuery.isPending ? (
            <div className="flex items-center gap-2 text-xs text-slate-400 p-4"><Loader2 className="w-4 h-4 animate-spin" /> Loading catalog threads…</div>
          ) : threads.length === 0 ? (
            <div className="rounded-lg border border-dashed border-slate-700 p-8 text-center text-xs text-slate-500">No catalog threads yet.</div>
          ) : (
            <div className="grid grid-cols-1 md:grid-cols-2 gap-2.5">
              {threads.map((thread) => {
                const active = thread.id === selectedID;
                return (
                  <div key={thread.id} className={`rounded-lg border p-3 transition ${active ? 'border-indigo-400/50 bg-indigo-500/[.10]' : 'border-slate-800 bg-slate-950/55 hover:border-slate-700'}`}>
                    <button type="button" onClick={() => setSelectedID(thread.id)} className="w-full text-left">
                      <div className="flex items-start gap-2">
                        <div className={`mt-0.5 rounded-md p-1.5 ${thread.media_type === 'series' ? 'bg-sky-500/10 text-sky-300' : 'bg-amber-500/10 text-amber-300'}`}>
                          {thread.media_type === 'series' ? <Tv className="w-3.5 h-3.5" /> : <Film className="w-3.5 h-3.5" />}
                        </div>
                        <div className="min-w-0 flex-1">
                          <div className="text-xs font-semibold text-white truncate">{thread.name}</div>
                          <div className="text-[10px] text-slate-500 mt-0.5">{mediaLabel(thread.media_type)} · {thread.source_provider}</div>
                        </div>
                        {thread.is_system && <span className="text-[9px] uppercase tracking-wide text-indigo-300">Built-in</span>}
                      </div>
                      <div className="mt-2 flex items-center justify-between text-[10px] text-slate-500">
                        <span>{thread.item_count}/{thread.max_items} items</span>
                        <span className={thread.last_sync_status === 'ok' ? 'text-emerald-300' : thread.last_sync_status === 'error' ? 'text-rose-300' : 'text-slate-500'}>{thread.last_sync_status || 'Not synced'}</span>
                      </div>
                      <div className="mt-1 text-[10px] text-slate-600 truncate">{thread.source_ref}</div>
                    </button>
                    <div className="mt-2 flex items-center gap-2">
                      <button type="button" onClick={() => syncMut.mutate(thread.id)} disabled={syncMut.isPending} className="inline-flex items-center gap-1 rounded-md bg-slate-800 px-2 py-1.5 text-[10px] font-semibold text-slate-200 hover:bg-slate-700 disabled:opacity-50">
                        {syncMut.isPending && syncMut.variables === thread.id ? <Loader2 className="w-3 h-3 animate-spin" /> : <RefreshCw className="w-3 h-3" />}
                        Sync
                      </button>
                      {!thread.is_system && <button type="button" onClick={() => deleteMut.mutate(thread.id)} disabled={deleteMut.isPending} className="ml-auto p-1.5 text-slate-600 hover:text-rose-300" title="Delete custom thread"><Trash2 className="w-3.5 h-3.5" /></button>}
                    </div>
                    {thread.last_sync_error && <div className="mt-2 text-[10px] text-rose-300 line-clamp-2">{thread.last_sync_error}</div>}
                  </div>
                );
              })}
            </div>
          )}

          {selectedThread && (
            <div className="rounded-lg border border-slate-800 bg-slate-950/55 p-4">
              <div className="flex flex-wrap items-center justify-between gap-2 mb-3">
                <div>
                  <div className="text-xs font-semibold text-white">{selectedThread.name} preview</div>
                  <div className="text-[10px] text-slate-500 mt-0.5">{selectedThread.description || 'Sync this thread to cache its current titles.'}</div>
                </div>
                {selectedThread.last_synced_at && <span className="text-[10px] text-slate-500">Updated {new Date(selectedThread.last_synced_at).toLocaleString()}</span>}
              </div>
              <div className="mb-4 rounded-lg border border-indigo-500/20 bg-indigo-500/[.06] p-3 space-y-2">
                <div className="flex flex-wrap items-center gap-2">
                  <Link2 className="w-3.5 h-3.5 text-indigo-300" />
                  <span className="text-[11px] font-semibold text-slate-200">Connect to a playable XC source</span>
                  <select value={matchSourceID} onChange={(event) => setMatchSourceID(event.target.value)} className={`${inputClass} max-w-xs`}>
                    <option value="">Choose source…</option>
                    {xcSources.map((source) => <option key={source.id} value={source.id}>{source.name}</option>)}
                  </select>
                  <button type="button" onClick={() => matchMut.mutate()} disabled={!matchSourceID || matchMut.isPending || items.length === 0} className="inline-flex items-center gap-1.5 rounded-md bg-indigo-500 px-2.5 py-1.5 text-[10px] font-semibold text-white hover:bg-indigo-400 disabled:opacity-50">
                    {matchMut.isPending ? <Loader2 className="w-3 h-3 animate-spin" /> : <Link2 className="w-3 h-3" />}
                    Match &amp; enable playback
                  </button>
                </div>
                <p className="text-[10px] text-slate-500">IDs are matched first, then exact title/year. Fuzzy matches stay off until you approve them.</p>
                {matchMessage && <p className="text-[10px] text-slate-300">{matchMessage}</p>}
                {reviewMatches.length > 0 && (
                  <div className="space-y-1.5 pt-1">
                    <div className="text-[10px] font-semibold text-amber-300">Review {reviewMatches.length} fuzzy match{reviewMatches.length === 1 ? '' : 'es'}</div>
                    {reviewMatches.slice(0, 4).map((match) => (
                      <div key={match.id} className="flex items-center justify-between gap-2 rounded-md bg-slate-950/70 px-2 py-1.5 text-[10px]">
                        <span className="truncate text-slate-300">{match.catalog_title} → {match.source_title}</span>
                        <button type="button" onClick={() => approveMut.mutate({ id: match.id, approved: true })} disabled={approveMut.isPending} className="shrink-0 rounded bg-emerald-500/15 px-2 py-1 font-semibold text-emerald-300 hover:bg-emerald-500/25 disabled:opacity-50">Approve</button>
                      </div>
                    ))}
                  </div>
                )}
              </div>
              {itemsQuery.isPending ? (
                <div className="flex items-center gap-2 text-xs text-slate-500 py-6"><Loader2 className="w-4 h-4 animate-spin" /> Loading items…</div>
              ) : items.length === 0 ? (
                <div className="py-8 text-center text-xs text-slate-500">No cached items yet. Add credentials or a feed, then press Sync.</div>
              ) : (
                <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-4 gap-2.5">
                  {items.map((item) => (
                    <a key={item.id} href={item.external_url || '#'} target="_blank" rel="noreferrer" className="group overflow-hidden rounded-lg border border-slate-800 bg-slate-900/70 hover:border-indigo-400/40">
                      {item.poster_url ? <img src={item.poster_url} alt="" className="h-32 w-full object-cover bg-slate-900" loading="lazy" /> : <div className="h-32 flex items-center justify-center bg-slate-900 text-slate-700"><Film className="w-6 h-6" /></div>}
                      <div className="p-2">
                        <div className="text-[11px] font-semibold text-slate-200 truncate group-hover:text-white">{item.title}</div>
                        <div className="mt-1 flex items-center justify-between text-[10px] text-slate-500">
                          <span>{item.release_year || '—'}</span>
                          {item.rating ? <span className="text-amber-300">★ {item.rating.toFixed(1)}</span> : <ExternalLink className="w-3 h-3" />}
                        </div>
                      </div>
                    </a>
                  ))}
                </div>
              )}
            </div>
          )}
        </div>
      </div>
    </section>
  );
}
