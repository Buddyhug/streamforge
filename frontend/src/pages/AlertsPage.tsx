import { FormEvent, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Bell, CheckCircle2, Plus, Send, Trash2, Webhook, XCircle } from 'lucide-react';
import { api } from '../api/client';

const ALL_EVENTS = [
  { id: 'sync_failed', label: 'Sync / Job Failed', desc: 'Alert immediately when an M3U, XC, EPG, or Cloud job fails' },
  { id: 'health_offline', label: 'Dead Channels Detected', desc: 'Alert when a Stream Health Check discovers offline channels' },
  { id: 'cloud_pushed', label: 'Cloud Sync Published', desc: 'Notify when trimmed M3U & XMLTV upload to Dropbox / Google Drive' },
  { id: 'sync_completed', label: 'Sync Completed', desc: 'Notify on every successful background source / EPG sync' },
] as const;

export function AlertsPage() {
  const qc = useQueryClient();
  const [name, setName] = useState('');
  const [provider, setProvider] = useState<'discord' | 'telegram' | 'webhook'>('discord');
  const [webhookUrl, setWebhookUrl] = useState('');
  const [telegramChatId, setTelegramChatId] = useState('');
  const [events, setEvents] = useState<string[]>(['sync_failed', 'health_offline', 'cloud_pushed']);
  const [feedback, setFeedback] = useState<{ ok: boolean; text: string } | null>(null);

  const webhooksQuery = useQuery({
    queryKey: ['alert-webhooks'],
    queryFn: api.listAlertWebhooks,
  });

  const createMutation = useMutation({
    mutationFn: () =>
      api.createAlertWebhook({
        name,
        provider,
        webhook_url: webhookUrl,
        telegram_chat_id: provider === 'telegram' ? telegramChatId : undefined,
        events,
      }),
    onSuccess: (created) => {
      setName('');
      setWebhookUrl('');
      setTelegramChatId('');
      setFeedback({ ok: true, text: `Added ${created.provider} alert "${created.name}". Click Test to verify delivery!` });
      void qc.invalidateQueries({ queryKey: ['alert-webhooks'] });
    },
    onError: (err) => setFeedback({ ok: false, text: err instanceof Error ? err.message : 'Failed to create webhook' }),
  });

  const toggleMutation = useMutation({
    mutationFn: (vars: { id: string; is_enabled: boolean }) =>
      api.updateAlertWebhook(vars.id, { is_enabled: vars.is_enabled }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['alert-webhooks'] }),
  });

  const testMutation = useMutation({
    mutationFn: (id: string) => api.testAlertWebhook(id),
    onSuccess: (res) => {
      setFeedback({ ok: true, text: res.message });
      void qc.invalidateQueries({ queryKey: ['alert-webhooks'] });
    },
    onError: (err) => {
      setFeedback({ ok: false, text: err instanceof Error ? err.message : 'Test delivery failed' });
      void qc.invalidateQueries({ queryKey: ['alert-webhooks'] });
    },
  });

  const deleteMutation = useMutation({
    mutationFn: (id: string) => api.deleteAlertWebhook(id),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['alert-webhooks'] }),
  });

  const toggleEvent = (id: string) => {
    setEvents((prev) => (prev.includes(id) ? prev.filter((e) => e !== id) : [...prev, id]));
  };

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    setFeedback(null);
    if (events.length === 0) {
      setFeedback({ ok: false, text: 'Select at least one alert event.' });
      return;
    }
    createMutation.mutate();
  };

  const webhooks = webhooksQuery.data?.webhooks ?? [];

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
        <div className="mb-1 text-[10px] font-semibold uppercase tracking-[.16em] text-indigo-300">Operate / Notifications</div>
        <h2 className="text-2xl font-bold tracking-tight text-white flex items-center gap-2">
          <Bell className="w-6 h-6 text-indigo-400" />
          Alerts &amp; Webhooks
        </h2>
        <p className="text-sm text-slate-400">
          Receive instant Discord, Telegram, or custom webhook alerts for failed syncs, dead channels, and cloud publishing. Secrets are encrypted at rest with AES-256-GCM.
        </p>
        </div>
        <div className="rounded-full border border-amber-400/15 bg-amber-400/[.06] px-3 py-1.5 text-xs text-amber-300">Actionable alerts</div>
      </div>

      {/* Add Webhook Form */}
      <div className="app-panel p-5 space-y-4">
        <div className="flex flex-wrap gap-2">
          {(
            [
              ['discord', 'Discord Webhook'],
              ['telegram', 'Telegram Bot'],
              ['webhook', 'Generic Webhook (Slack / ntfy / Gotify)'],
            ] as const
          ).map(([val, label]) => (
            <button
              key={val}
              type="button"
              onClick={() => setProvider(val)}
              className={`px-3.5 py-1.5 rounded-lg text-xs font-medium transition ${
                provider === val
                  ? 'bg-indigo-600 text-white'
                  : 'bg-slate-800 text-slate-300 hover:bg-slate-700'
              }`}
            >
              {label}
            </button>
          ))}
        </div>

        <form onSubmit={handleSubmit} className="space-y-4">
          <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
            <input
              type="text"
              required
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="Label (e.g. Ops Discord)"
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
            />
            <input
              type={provider === 'telegram' ? 'password' : 'url'}
              required
              value={webhookUrl}
              onChange={(e) => setWebhookUrl(e.target.value)}
              placeholder={
                provider === 'discord'
                  ? 'https://discord.com/api/webhooks/...'
                  : provider === 'telegram'
                    ? 'Telegram Bot Token (from @BotFather)'
                    : 'https://ntfy.sh/my-topic or webhook URL'
              }
              className={`rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none ${
                provider === 'telegram' ? '' : 'md:col-span-2'
              }`}
            />
            {provider === 'telegram' && (
              <input
                type="text"
                required
                value={telegramChatId}
                onChange={(e) => setTelegramChatId(e.target.value)}
                placeholder="Chat ID (e.g. -1001234567890)"
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
              />
            )}
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-2">
            {ALL_EVENTS.map((ev) => (
              <label
                key={ev.id}
                className={`rounded-lg border p-2.5 text-xs cursor-pointer transition ${
                  events.includes(ev.id)
                    ? 'border-indigo-500/60 bg-indigo-600/15 text-white'
                    : 'border-slate-800 bg-slate-950/60 text-slate-400 hover:border-slate-700'
                }`}
              >
                <div className="flex items-center gap-2 font-semibold">
                  <input
                    type="checkbox"
                    checked={events.includes(ev.id)}
                    onChange={() => toggleEvent(ev.id)}
                  />
                  <span>{ev.label}</span>
                </div>
                <p className="text-[11px] text-slate-400 mt-1 leading-snug">{ev.desc}</p>
              </label>
            ))}
          </div>

          <div className="flex items-center gap-3">
            <button
              type="submit"
              disabled={createMutation.isPending}
              className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 px-4 py-2 text-xs font-semibold text-white"
            >
              <Plus className="w-4 h-4" />
              {createMutation.isPending ? 'Saving...' : 'Add Alert Channel'}
            </button>
            {feedback && (
              <span
                className={`text-xs ${feedback.ok ? 'text-emerald-300' : 'text-rose-400'}`}
              >
                {feedback.text}
              </span>
            )}
          </div>
        </form>
      </div>

      {/* Configured Webhooks List */}
      <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
        {webhooks.length === 0 ? (
          <div className="md:col-span-2 rounded-xl border border-dashed border-slate-800 bg-slate-900/40 p-10 text-center text-sm text-slate-500">
            No alert channels configured yet. Add a Discord webhook or Telegram bot above to monitor your 24/7 StreamForge server.
          </div>
        ) : (
          webhooks.map((wh) => (
            <div
              key={wh.id}
              className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-3"
            >
              <div className="flex items-start justify-between gap-2">
                <div className="flex items-center gap-2.5 min-w-0">
                  <div className="h-9 w-9 rounded-lg bg-indigo-600/15 border border-indigo-500/30 flex items-center justify-center text-indigo-400 shrink-0">
                    <Webhook className="w-4 h-4" />
                  </div>
                  <div className="min-w-0">
                    <div className="font-semibold text-white truncate">{wh.name}</div>
                    <div className="flex items-center gap-2 text-[11px] text-slate-400">
                      <span className="uppercase font-mono text-indigo-300">{wh.provider}</span>
                      {wh.telegram_chat_id && <span>Chat: {wh.telegram_chat_id}</span>}
                    </div>
                  </div>
                </div>

                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    onClick={() => toggleMutation.mutate({ id: wh.id, is_enabled: !wh.is_enabled })}
                    className={`rounded-full px-2.5 py-0.5 text-[11px] font-medium border ${
                      wh.is_enabled
                        ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-300'
                        : 'border-slate-700 bg-slate-800 text-slate-400'
                    }`}
                  >
                    {wh.is_enabled ? 'Enabled' : 'Paused'}
                  </button>
                  <button
                    type="button"
                    onClick={() => deleteMutation.mutate(wh.id)}
                    className="p-1.5 text-slate-500 hover:text-rose-400"
                    title="Delete alert channel"
                  >
                    <Trash2 className="w-4 h-4" />
                  </button>
                </div>
              </div>

              <div className="flex flex-wrap gap-1.5">
                {wh.events.map((ev) => (
                  <span
                    key={ev}
                    className="rounded bg-slate-950 border border-slate-800 px-2 py-0.5 text-[11px] font-mono text-slate-300"
                  >
                    {ev}
                  </span>
                ))}
              </div>

              <div className="flex items-center justify-between pt-2 border-t border-slate-800/80 text-[11px]">
                <div className="flex items-center gap-1.5 min-w-0">
                  {wh.last_error ? (
                    <span className="inline-flex items-center gap-1 text-rose-400 truncate" title={wh.last_error}>
                      <XCircle className="w-3.5 h-3.5 shrink-0" />
                      {wh.last_error}
                    </span>
                  ) : wh.last_sent_at ? (
                    <span className="inline-flex items-center gap-1 text-emerald-400">
                      <CheckCircle2 className="w-3.5 h-3.5 shrink-0" />
                      Last sent {new Date(wh.last_sent_at).toLocaleString()}
                    </span>
                  ) : (
                    <span className="text-slate-500">Never sent yet</span>
                  )}
                </div>

                <button
                  type="button"
                  onClick={() => testMutation.mutate(wh.id)}
                  disabled={testMutation.isPending}
                  className="inline-flex items-center gap-1 rounded-lg bg-slate-800 hover:bg-slate-700 px-2.5 py-1 text-xs font-medium text-white shrink-0"
                >
                  <Send className="w-3 h-3" />
                  Send Test
                </button>
              </div>
            </div>
          ))
        )}
      </div>
    </div>
  );
}
