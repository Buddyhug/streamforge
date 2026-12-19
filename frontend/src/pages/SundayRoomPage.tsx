import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { CheckCircle2, ExternalLink, History, Send, Trash2 } from 'lucide-react';
import { api } from '../api/client';

export function SundayRoomPage() {
  const queryClient = useQueryClient();
  const [name, setName] = useState('SundayRoom production');
  const [endpoint, setEndpoint] = useState('https://');
  const [credential, setCredential] = useState('');
  const [layoutId, setLayoutId] = useState('');
  const [destinationId, setDestinationId] = useState('');
  const [feedback, setFeedback] = useState<string | null>(null);

  const destinations = useQuery({
    queryKey: ['sundayroom-destinations'],
    queryFn: api.listSundayRoomDestinations,
  });
  const layouts = useQuery({ queryKey: ['layouts'], queryFn: api.listLayouts });
  const history = useQuery({
    queryKey: ['sundayroom-history', destinationId],
    queryFn: () => api.listSundayRoomHistory(destinationId),
    enabled: Boolean(destinationId),
  });
  const selectedLayout = layoutId || layouts.data?.layouts?.[0]?.id || '';
  const selectedLayoutName = layouts.data?.layouts?.find((layout) => layout.id === selectedLayout)?.name;

  const create = useMutation({
    mutationFn: () => api.createSundayRoomDestination({ name, endpoint, credential }),
    onSuccess: () => {
      setCredential('');
      setFeedback('Destination connected. Credentials are encrypted and never shown again.');
      void queryClient.invalidateQueries({ queryKey: ['sundayroom-destinations'] });
    },
    onError: (error) => setFeedback(error instanceof Error ? error.message : 'Could not connect destination'),
  });

  const remove = useMutation({
    mutationFn: (id: string) => api.deleteSundayRoomDestination(id),
    onSuccess: () => {
      if (destinationId) setDestinationId('');
      void queryClient.invalidateQueries({ queryKey: ['sundayroom-destinations'] });
      void queryClient.invalidateQueries({ queryKey: ['sundayroom-history'] });
    },
    onError: (error) => setFeedback(error instanceof Error ? error.message : 'Could not remove destination'),
  });

  const publish = useMutation({
    mutationFn: () =>
      api.publishSundayRoomLayout(destinationId, {
        layout_id: selectedLayout,
        hours: 24,
        published_at: new Date().toISOString(),
      }),
    onSuccess: (ack) => {
      const count = ack.channel_count == null ? '' : ` ${ack.channel_count} channels`;
      setFeedback(`Published${count} from ${selectedLayoutName ?? 'the selected layout'} — ${ack.status}.`);
      void queryClient.invalidateQueries({ queryKey: ['sundayroom-destinations'] });
      void queryClient.invalidateQueries({ queryKey: ['sundayroom-history', destinationId] });
    },
    onError: (error) => setFeedback(error instanceof Error ? error.message : 'Could not publish layout'),
  });

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <div className="mb-1 text-[10px] font-semibold uppercase tracking-[.16em] text-indigo-300">
            Operate / Publishing
          </div>
          <h2 className="text-2xl font-bold tracking-tight text-white">SundayRoom destinations</h2>
          <p className="text-sm text-slate-400">
            Publish the complete curated layout to the viewer experience with an encrypted destination credential.
          </p>
        </div>
        <div className="rounded-full border border-emerald-400/15 bg-emerald-400/[.06] px-3 py-1.5 text-xs text-emerald-300">
          Viewer publishing
        </div>
      </div>

      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)]">
        <section className="app-panel space-y-4 p-5">
          <div className="flex items-center gap-2">
            <Send className="h-4 w-4 text-indigo-300" />
            <h3 className="font-semibold text-white">Connect a destination</h3>
          </div>
          <p className="text-xs leading-5 text-slate-500">
            Only HTTPS endpoints are accepted. StreamForge encrypts the credential and never displays it again.
          </p>
          <label className="block text-xs text-slate-400">
            Name
            <input
              value={name}
              onChange={(event) => setName(event.target.value)}
              className="mt-1 w-full rounded-lg border border-white/10 bg-black/20 px-3 py-2 text-sm text-white"
            />
          </label>
          <label className="block text-xs text-slate-400">
            Publish endpoint
            <input
              value={endpoint}
              onChange={(event) => setEndpoint(event.target.value)}
              placeholder="https://your-sundayroom-host"
              className="mt-1 w-full rounded-lg border border-white/10 bg-black/20 px-3 py-2 text-sm text-white"
            />
          </label>
          <label className="block text-xs text-slate-400">
            Access credential
            <input
              type="password"
              value={credential}
              onChange={(event) => setCredential(event.target.value)}
              placeholder="Stored encrypted"
              className="mt-1 w-full rounded-lg border border-white/10 bg-black/20 px-3 py-2 text-sm text-white"
            />
          </label>
          <button
            type="button"
            disabled={create.isPending || !credential.trim()}
            onClick={() => create.mutate()}
            className="rounded-lg bg-indigo-500 px-4 py-2 text-sm font-semibold text-white disabled:cursor-not-allowed disabled:opacity-50"
          >
            {create.isPending ? 'Connecting…' : 'Connect destination'}
          </button>
          {feedback && <p className="text-xs text-slate-400">{feedback}</p>}
        </section>

        <section className="app-panel space-y-4 p-5">
          <div className="flex items-center justify-between">
            <div>
              <h3 className="font-semibold text-white">Publish a complete layout</h3>
              <p className="mt-1 text-xs text-slate-500">The server publishes all visible channels, not the browser’s 250-row guide preview.</p>
            </div>
            <ExternalLink className="h-4 w-4 text-slate-500" />
          </div>
          <div className="grid gap-2 sm:grid-cols-2">
            <select
              value={selectedLayout}
              onChange={(event) => setLayoutId(event.target.value)}
              className="rounded-lg border border-white/10 bg-black/20 px-3 py-2 text-sm text-white"
              aria-label="Layout to publish"
            >
              <option value="">Select layout</option>
              {layouts.data?.layouts?.map((layout) => (
                <option key={layout.id} value={layout.id}>
                  {layout.name}
                </option>
              ))}
            </select>
            <select
              value={destinationId}
              onChange={(event) => setDestinationId(event.target.value)}
              className="rounded-lg border border-white/10 bg-black/20 px-3 py-2 text-sm text-white"
              aria-label="Destination to publish to"
            >
              <option value="">Select destination</option>
              {destinations.data?.map((destination) => (
                <option key={destination.id} value={destination.id}>
                  {destination.name}
                </option>
              ))}
            </select>
          </div>
          <p className="text-xs leading-5 text-slate-500">
            A 24-hour guide window is generated server-side. Playback/session state remains owned by SundayRoom.
          </p>
          <button
            type="button"
            disabled={publish.isPending || !destinationId || !selectedLayout}
            onClick={() => publish.mutate()}
            className="rounded-lg border border-indigo-400/30 bg-indigo-400/10 px-4 py-2 text-sm font-semibold text-indigo-200 disabled:cursor-not-allowed disabled:opacity-50"
          >
            {publish.isPending ? 'Publishing…' : 'Publish selected layout'}
          </button>

          {destinations.isLoading ? (
            <p className="text-sm text-slate-500">Loading destinations…</p>
          ) : destinations.data?.length ? (
            <div className="space-y-2">
              {destinations.data.map((destination) => {
                const accepted = destination.last_status === 'accepted';
                return (
                  <div key={destination.id} className="rounded-xl border border-white/[.07] bg-white/[.02] p-4">
                    <div className="flex items-start justify-between gap-3">
                      <div>
                        <div className="text-sm font-semibold text-white">{destination.name}</div>
                        <div className="mt-1 text-xs text-slate-500">{destination.endpoint}</div>
                      </div>
                      <div className="flex items-center gap-2">
                        <span className={`rounded-full px-2 py-1 text-[10px] font-semibold uppercase tracking-wider ${accepted ? 'bg-emerald-400/10 text-emerald-300' : 'bg-slate-400/10 text-slate-400'}`}>
                          {destination.last_status ?? 'Ready'}
                        </span>
                        {accepted && <CheckCircle2 className="h-4 w-4 text-emerald-400" />}
                        <button
                          type="button"
                          onClick={() => {
                            if (window.confirm(`Remove ${destination.name}?`)) remove.mutate(destination.id);
                          }}
                          className="rounded-lg p-2 text-slate-500 hover:bg-rose-400/10 hover:text-rose-300"
                          aria-label={`Remove ${destination.name}`}
                        >
                          <Trash2 className="h-4 w-4" />
                        </button>
                      </div>
                    </div>
                    <div className="mt-3 text-xs text-slate-400">
                      {destination.last_status ? `Last publish: ${destination.last_status}` : 'Ready for first publish'}
                      {destination.last_message ? ` — ${destination.last_message}` : ''}
                    </div>
                  </div>
                );
              })}
            </div>
          ) : (
            <div className="rounded-xl border border-dashed border-white/10 p-6 text-center text-sm text-slate-500">
              No SundayRoom destination connected yet.
            </div>
          )}

          {destinationId && (
            <div className="rounded-xl border border-white/[.07] bg-black/10 p-4">
              <div className="flex items-center gap-2">
                <History className="h-4 w-4 text-indigo-300" />
                <div>
                  <h4 className="text-sm font-semibold text-white">Publish history</h4>
                  <p className="text-xs text-slate-500">Recent acknowledgements for the selected destination.</p>
                </div>
              </div>
              {history.isLoading ? (
                <p className="mt-3 text-xs text-slate-500">Loading publish history…</p>
              ) : history.data?.length ? (
                <div className="mt-3 space-y-2">
                  {history.data.map((item) => {
                    const accepted = item.status === 'accepted';
                    return (
                      <div key={item.id} className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-white/[.06] px-3 py-2">
                        <div className="min-w-0">
                          <div className="flex items-center gap-2 text-xs text-slate-300">
                            <span className={`rounded-full px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wider ${accepted ? 'bg-emerald-400/10 text-emerald-300' : 'bg-amber-400/10 text-amber-300'}`}>
                              {item.status}
                            </span>
                            <span className="truncate font-mono text-slate-400">{item.revision}</span>
                          </div>
                          <div className="mt-1 text-[11px] text-slate-500">
                            {item.channel_count} channels · {new Date(item.created_at).toLocaleString()}
                            {item.message ? ` · ${item.message}` : ''}
                          </div>
                        </div>
                      </div>
                    );
                  })}
                </div>
              ) : (
                <p className="mt-3 text-xs text-slate-500">No acknowledgements yet.</p>
              )}
            </div>
          )}
        </section>
      </div>
    </div>
  );
}
