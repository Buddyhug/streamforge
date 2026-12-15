import { useState } from 'react';
import { useMutation } from '@tanstack/react-query';
import { CheckCircle2, Shield, Sparkles, X } from 'lucide-react';
import { api } from '../../api/client';
import type { AutoFailoverResult } from '../../types/api';

interface AutoFailoverModalProps {
  layoutId: string;
  layoutName: string;
  onClose: () => void;
  onApplied: (msg: string) => void;
}

export function AutoFailoverModal({
  layoutId,
  layoutName,
  onClose,
  onApplied,
}: AutoFailoverModalProps) {
  const [maxBackups, setMaxBackups] = useState(2);
  const [preferOnline, setPreferOnline] = useState(true);
  const [overwriteExisting, setOverwriteExisting] = useState(false);
  const [preview, setPreview] = useState<AutoFailoverResult | null>(null);
  const [error, setError] = useState<string | null>(null);

  const runMutation = useMutation({
    mutationFn: (dryRun: boolean) =>
      api.autoLinkFailover(layoutId, {
        dry_run: dryRun,
        max_backups_per_channel: maxBackups,
        prefer_online: preferOnline,
        overwrite_existing: overwriteExisting,
      }),
    onSuccess: (res) => {
      setError(null);
      if (res.dry_run) {
        setPreview(res);
      } else {
        onApplied(
          `Auto-Failover linked ${res.total_backups_attached} backup stream(s) across ${res.linked} channel(s).`,
        );
        onClose();
      }
    },
    onError: (err) => setError(err instanceof Error ? err.message : 'Auto-failover failed'),
  });

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4"
      onClick={onClose}
    >
      <div
        className="w-full max-w-3xl rounded-2xl border border-slate-700 bg-slate-900 p-5 space-y-4 shadow-2xl"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2">
            <Shield className="w-5 h-5 text-emerald-400" />
            <div>
              <h3 className="text-sm font-bold text-white">
                Multi-Provider Auto-Failover Rules — {layoutName}
              </h3>
              <p className="text-[11px] text-slate-400">
                Automatically pair each channel with matching backup streams from your other IPTV providers.
              </p>
            </div>
          </div>
          <button type="button" onClick={onClose} className="text-slate-400 hover:text-white">
            <X className="w-4 h-4" />
          </button>
        </div>

        {/* Rule Controls */}
        <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 rounded-xl border border-slate-800 bg-slate-950/70 p-3.5 text-xs">
          <div>
            <label className="block text-slate-400 mb-1">Max Backups / Channel</label>
            <select
              value={maxBackups}
              onChange={(e) => setMaxBackups(Number(e.target.value))}
              className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-white"
            >
              {[1, 2, 3, 4, 5].map((n) => (
                <option key={n} value={n}>
                  Up to {n} backup{n > 1 ? 's' : ''}
                </option>
              ))}
            </select>
          </div>

          <label className="flex items-center gap-2 text-slate-300 cursor-pointer pt-4">
            <input
              type="checkbox"
              checked={preferOnline}
              onChange={(e) => setPreferOnline(e.target.checked)}
            />
            <span>Skip offline/dead streams</span>
          </label>

          <label className="flex items-center gap-2 text-slate-300 cursor-pointer pt-4">
            <input
              type="checkbox"
              checked={overwriteExisting}
              onChange={(e) => setOverwriteExisting(e.target.checked)}
            />
            <span>Replace existing backups</span>
          </label>
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => runMutation.mutate(true)}
            disabled={runMutation.isPending}
            className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 px-3.5 py-2 text-xs font-semibold text-white"
          >
            <Sparkles className="w-3.5 h-3.5" />
            {runMutation.isPending ? 'Scanning...' : 'Preview Cross-Provider Matches'}
          </button>

          {preview && preview.linked > 0 && (
            <button
              type="button"
              onClick={() => runMutation.mutate(false)}
              disabled={runMutation.isPending}
              className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 px-3.5 py-2 text-xs font-semibold text-white"
            >
              <CheckCircle2 className="w-3.5 h-3.5" />
              Apply {preview.total_backups_attached} Backup Link(s)
            </button>
          )}
        </div>

        {error && <p className="text-xs text-rose-400">{error}</p>}

        {/* Dry-Run Preview Results */}
        {preview && (
          <div className="space-y-2">
            <div className="text-xs text-slate-300">
              Scanned <strong>{preview.scanned}</strong> channels → found cross-provider failover backups for{' '}
              <strong className="text-emerald-400">{preview.linked}</strong> channel(s) ({preview.total_backups_attached} total backups).
            </div>

            {preview.matches.length === 0 ? (
              <div className="rounded-lg border border-dashed border-slate-800 p-6 text-center text-xs text-slate-500">
                No cross-provider backup matches found. Connect 2 or more IPTV providers with overlapping channels to automatically pair failover streams.
              </div>
            ) : (
              <div className="max-h-72 overflow-y-auto rounded-lg border border-slate-800 divide-y divide-slate-800/80 bg-slate-950/60">
                {preview.matches.map((m) => (
                  <div key={m.layout_channel_id} className="p-3 text-xs space-y-1.5">
                    <div className="flex items-center justify-between">
                      <span className="font-semibold text-white">{m.channel_name}</span>
                      <span className="text-[11px] text-slate-400">Primary: {m.primary_source}</span>
                    </div>
                    <div className="flex flex-wrap gap-1.5">
                      {m.backups.map((b) => (
                        <span
                          key={b.provider_channel_id}
                          className="inline-flex items-center gap-1.5 rounded-md border border-emerald-500/30 bg-emerald-500/10 px-2 py-0.5 text-[11px] text-emerald-200"
                        >
                          <span
                            className={`h-1.5 w-1.5 rounded-full ${
                              b.health_status === 'online'
                                ? 'bg-emerald-400'
                                : b.health_status === 'degraded'
                                  ? 'bg-amber-400'
                                  : 'bg-slate-500'
                            }`}
                          />
                          <span>{b.source_name}: {b.raw_name}</span>
                          <span className="text-[10px] text-emerald-300/70 font-mono">
                            ({b.match_reason === 'exact_tvg_id' ? 'tvg-id' : 'name'})
                          </span>
                        </span>
                      ))}
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
