import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { CheckCircle2, ExternalLink, Send, Trash2 } from 'lucide-react';
import { api } from '../api/client';

export function SundayRoomPage() {
  const qc = useQueryClient();
  const [name, setName] = useState('SundayRoom production');
  const [endpoint, setEndpoint] = useState('https://');
  const [credential, setCredential] = useState('');
  const [layoutId, setLayoutId] = useState('');
  const [destinationId, setDestinationId] = useState('');
  const [feedback, setFeedback] = useState<string | null>(null);
  const destinations = useQuery({ queryKey: ['sundayroom-destinations'], queryFn: api.listSundayRoomDestinations });
  const layouts = useQuery({ queryKey: ['layouts'], queryFn: api.listLayouts });
  const selectedLayout = layoutId || layouts.data?.layouts?.[0]?.id || '';
  const guide = useQuery({ queryKey: ['sundayroom-guide', selectedLayout], queryFn: () => api.getLayoutGuide(selectedLayout, { hours: 24 }), enabled: Boolean(selectedLayout) });
  const create = useMutation({
    mutationFn: () => api.createSundayRoomDestination({ name, endpoint, credential }),
    onSuccess: () => {
      setCredential('');
      setFeedback('Destination connected. Credentials are encrypted and never shown again.');
      void qc.invalidateQueries({ queryKey: ['sundayroom-destinations'] });
    },
    onError: (err) => setFeedback(err instanceof Error ? err.message : 'Could not connect destination'),
  });
  const remove = useMutation({
    mutationFn: (id: string) => api.deleteSundayRoomDestination(id),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['sundayroom-destinations'] }),
    onError: (err) => setFeedback(err instanceof Error ? err.message : 'Could not remove destination'),
  });
  const publish = useMutation({
    mutationFn: () => api.publishSundayRoomGuide(destinationId, { published_at: new Date().toISOString(), channels: guide.data?.channels ?? [] }),
    onSuccess: (ack) => { setFeedback(`Published revision ${ack.revision} (${ack.status}).`); void qc.invalidateQueries({ queryKey: ['sundayroom-destinations'] }); },
    onError: (err) => setFeedback(err instanceof Error ? err.message : 'Could not publish guide'),
  });

  return <div className="space-y-6">
    <div className="flex flex-wrap items-end justify-between gap-3">
      <div><div className="mb-1 text-[10px] font-semibold uppercase tracking-[.16em] text-indigo-300">Operate / Publishing</div><h2 className="text-2xl font-bold tracking-tight text-white">SundayRoom destinations</h2><p className="text-sm text-slate-400">Connect the viewer experience to a validated, encrypted publishing destination.</p></div>
      <div className="rounded-full border border-emerald-400/15 bg-emerald-400/[.06] px-3 py-1.5 text-xs text-emerald-300">Viewer publishing</div>
    </div>
    <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)]">
      <section className="app-panel p-5 space-y-4"><div className="flex items-center gap-2"><Send className="h-4 w-4 text-indigo-300" /><h3 className="font-semibold text-white">Connect a destination</h3></div><p className="text-xs leading-5 text-slate-500">Only HTTPS endpoints are accepted. StreamForge stores the credential encrypted and exposes it only to the publishing worker.</p>
        <label className="block text-xs text-slate-400">Name<input value={name} onChange={(e) => setName(e.target.value)} className="mt-1 w-full rounded-lg border border-white/10 bg-black/20 px-3 py-2 text-sm text-white" /></label>
        <label className="block text-xs text-slate-400">Publish endpoint<input value={endpoint} onChange={(e) => setEndpoint(e.target.value)} className="mt-1 w-full rounded-lg border border-white/10 bg-black/20 px-3 py-2 text-sm text-white" /></label>
        <label className="block text-xs text-slate-400">Access credential<input type="password" value={credential} onChange={(e) => setCredential(e.target.value)} placeholder="Stored encrypted" className="mt-1 w-full rounded-lg border border-white/10 bg-black/20 px-3 py-2 text-sm text-white" /></label>
        <button type="button" disabled={create.isPending || !credential.trim()} onClick={() => create.mutate()} className="rounded-lg bg-indigo-500 px-4 py-2 text-sm font-semibold text-white disabled:cursor-not-allowed disabled:opacity-50">{create.isPending ? 'Connecting…' : 'Connect destination'}</button>
        {feedback && <p className="text-xs text-slate-400">{feedback}</p>}
      </section>
      <section className="app-panel p-5 space-y-4"><div className="flex items-center justify-between"><h3 className="font-semibold text-white">Connected destinations</h3><ExternalLink className="h-4 w-4 text-slate-500" /></div><div className="grid gap-2 sm:grid-cols-2"><select value={selectedLayout} onChange={(e) => setLayoutId(e.target.value)} className="rounded-lg border border-white/10 bg-black/20 px-3 py-2 text-sm text-white"><option value="">Select layout</option>{layouts.data?.layouts?.map((layout) => <option key={layout.id} value={layout.id}>{layout.name}</option>)}</select><select value={destinationId} onChange={(e) => setDestinationId(e.target.value)} className="rounded-lg border border-white/10 bg-black/20 px-3 py-2 text-sm text-white"><option value="">Select destination</option>{destinations.data?.map((d) => <option key={d.id} value={d.id}>{d.name}</option>)}</select></div><button type="button" disabled={publish.isPending || !destinationId || !guide.data?.channels.length} onClick={() => publish.mutate()} className="rounded-lg border border-indigo-400/30 bg-indigo-400/10 px-4 py-2 text-sm font-semibold text-indigo-200 disabled:cursor-not-allowed disabled:opacity-50">{publish.isPending ? 'Publishing…' : `Publish ${guide.data?.channels.length ?? 0} channels`}</button>{destinations.isLoading ? <p className="text-sm text-slate-500">Loading destinations…</p> : destinations.data?.length ? destinations.data.map((d) => <div key={d.id} className="rounded-xl border border-white/[.07] bg-white/[.02] p-4"><div className="flex items-start justify-between gap-3"><div><div className="text-sm font-semibold text-white">{d.name}</div><div className="mt-1 text-xs text-slate-500">{d.endpoint}</div></div><div className="flex items-center gap-2"><CheckCircle2 className="h-4 w-4 text-emerald-400" /><button type="button" onClick={() => { if (window.confirm(`Remove ${d.name}?`)) remove.mutate(d.id); }} className="rounded-lg p-2 text-slate-500 hover:bg-rose-400/10 hover:text-rose-300" aria-label={`Remove ${d.name}`}><Trash2 className="h-4 w-4" /></button></div></div><div className="mt-3 text-xs text-slate-400">{d.last_status ? `Last publish: ${d.last_status}` : 'Ready for first publish'}</div></div>) : <div className="rounded-xl border border-dashed border-white/10 p-6 text-center text-sm text-slate-500">No SundayRoom destination connected yet.</div>}</section>
    </div>
  </div>;
}
