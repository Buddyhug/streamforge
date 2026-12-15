import { useState } from 'react';
import { useMutation } from '@tanstack/react-query';
import { Award, CheckCircle2, Shield, Sparkles, X, Zap } from 'lucide-react';
import { api } from '../../api/client';
import type { QualityCandidate, QualityDeduplicateResult } from '../../types/api';

interface QualityDeduplicateModalProps {
  layoutId: string;
  layoutName: string;
  groupId: string | null;
  onClose: () => void;
  onApplied: (msg: string) => void;
}

function formatQualityMeta(c: QualityCandidate): string {
  const parts: string[] = [];
  if (c.resolution) parts.push(c.resolution);
  if (c.fps > 0) parts.push(`${Math.round(c.fps)}fps`);
  if (c.bitrate_kbps > 0) parts.push(`${(c.bitrate_kbps / 1000).toFixed(1)} Mbps`);
  if (c.latency_ms > 0) parts.push(`${c.latency_ms}ms`);
  return parts.length > 0 ? parts.join(' • ') : 'No HLS metadata';
}

function statusPill(status: QualityCandidate['status']): string {
  switch (status) {
    case 'online':
      return 'bg-emerald-500/15 text-emerald-300 border-emerald-500/30';
    case 'degraded':
      return 'bg-amber-500/15 text-amber-300 border-amber-500/30';
    case 'offline':
      return 'bg-rose-500/15 text-rose-300 border-rose-500/30';
    default:
      return 'bg-slate-800 text-slate-400 border-slate-700';
  }
}

export function QualityDeduplicateModal({
  layoutId,
  layoutName,
  groupId,
  onClose,
  onApplied,
}: QualityDeduplicateModalProps) {
  const [probeStreams, setProbeStreams] = useState(true);
  const [demoteToBackups, setDemoteToBackups] = useState(true);
  const [hideOfflineSingles, setHideOfflineSingles] = useState(false);
  const [sdOnlyWhenHD, setSdOnlyWhenHD] = useState(false);
  const [action, setAction] = useState<'hide' | 'delete'>('hide');
  const [preview, setPreview] = useState<QualityDeduplicateResult | null>(null);
  const [error, setError] = useState<string | null>(null);

  const runMutation = useMutation({
    mutationFn: (dryRun: boolean) =>
      api.deduplicateBestQuality(layoutId, {
        dry_run: dryRun,
        probe_streams: dryRun ? probeStreams : false, // reuse fresh telemetry from preview when applying
        group_id: groupId,
        action,
        demote_to_backups: demoteToBackups,
        hide_offline_singles: hideOfflineSingles,
        sd_only_when_hd_exists: sdOnlyWhenHD,
        max_probes: 80,
      }),
    onSuccess: (res) => {
      setError(null);
      if (res.dry_run) {
        setPreview(res);
      } else {
        onApplied(
          `Best-Quality Cleanup complete: kept ${res.duplicate_clusters} winning stream(s), ${
            action === 'delete' ? 'removed' : 'hid'
          } ${res.duplicates_affected} lower-quality/dead duplicate(s) (${res.backups_demoted} demoted to failover backups${
            res.offline_singles_hidden > 0 ? `, ${res.offline_singles_hidden} dead single(s) hidden` : ''
          }).`,
        );
        onClose();
      }
    },
    onError: (err) => setError(err instanceof Error ? err.message : 'Quality test failed'),
  });

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 backdrop-blur-sm p-4"
      onClick={onClose}
    >
      <div
        className="w-full max-w-4xl rounded-2xl border border-slate-700 bg-slate-900 p-5 space-y-4 shadow-2xl"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between gap-3">
          <div className="flex items-center gap-2.5">
            <Award className="w-5 h-5 text-amber-400" />
            <div>
              <h3 className="text-sm font-bold text-white">
                Test Streams &amp; Keep Highest Quality — {layoutName}
              </h3>
              <p className="text-[11px] text-slate-400">
                Concurrently tests duplicate channels for online status, resolution (4K &gt; 1080p &gt; 720p &gt; SD), FPS, bitrate, and latency—keeping only the #1 best stream.
              </p>
            </div>
          </div>
          <button type="button" onClick={onClose} className="text-slate-400 hover:text-white">
            <X className="w-5 h-5" />
          </button>
        </div>

        {/* Cleanup Mode Presets */}
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5 text-xs">
          <button
            type="button"
            onClick={() => {
              setSdOnlyWhenHD(false);
              setPreview(null);
            }}
            className={`rounded-xl border p-3 text-left transition ${
              !sdOnlyWhenHD
                ? 'border-amber-400 bg-amber-500/15 text-white'
                : 'border-slate-800 bg-slate-950/60 text-slate-400 hover:border-slate-700'
            }`}
          >
            <div className="font-semibold text-white">Keep Only #1 Highest Quality (Deduplicate All)</div>
            <p className="text-[11px] text-slate-400 mt-0.5">
              Hides or deletes all duplicate feeds per channel, keeping only the top working 4K / 1080p / 720p stream.
            </p>
          </button>

          <button
            type="button"
            onClick={() => {
              setSdOnlyWhenHD(true);
              setPreview(null);
            }}
            className={`rounded-xl border p-3 text-left transition ${
              sdOnlyWhenHD
                ? 'border-indigo-400 bg-indigo-500/15 text-white'
                : 'border-slate-800 bg-slate-950/60 text-slate-400 hover:border-slate-700'
            }`}
          >
            <div className="font-semibold text-white">Hide / Remove SD Only When HD Exists</div>
            <p className="text-[11px] text-slate-400 mt-0.5">
              Only removes or hides SD (&lt;720p) feeds when a working HD / FHD / 4K version exists—keeps SD if no HD version exists.
            </p>
          </button>
        </div>

        {/* Configuration */}
        <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3 rounded-xl border border-slate-800 bg-slate-950/70 p-3.5 text-xs">
          <label className="flex items-center gap-2 text-slate-200 cursor-pointer">
            <input
              type="checkbox"
              checked={probeStreams}
              onChange={(e) => setProbeStreams(e.target.checked)}
            />
            <span>Live-probe streams now</span>
          </label>

          <label className="flex items-center gap-2 text-emerald-200 cursor-pointer">
            <input
              type="checkbox"
              checked={demoteToBackups}
              onChange={(e) => setDemoteToBackups(e.target.checked)}
            />
            <span>Move working dupes to Failover Backups</span>
          </label>

          <label className="flex items-center gap-2 text-slate-300 cursor-pointer">
            <input
              type="checkbox"
              checked={hideOfflineSingles}
              onChange={(e) => setHideOfflineSingles(e.target.checked)}
            />
            <span>Also hide dead non-duplicates</span>
          </label>

          <div>
            <select
              value={action}
              onChange={(e) => setAction(e.target.value as 'hide' | 'delete')}
              className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-white"
            >
              <option value="hide">Hide lower-quality duplicates (Safe)</option>
              <option value="delete">Remove lower-quality duplicates</option>
            </select>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={() => runMutation.mutate(true)}
            disabled={runMutation.isPending}
            className="inline-flex items-center gap-1.5 rounded-lg bg-amber-600 hover:bg-amber-500 disabled:opacity-50 px-4 py-2 text-xs font-semibold text-white"
          >
            <Zap className={`w-3.5 h-3.5 ${runMutation.isPending ? 'animate-pulse' : ''}`} />
            {runMutation.isPending ? 'Testing & Ranking Streams...' : 'Test & Preview Best Quality'}
          </button>

          {preview && (preview.duplicates_affected > 0 || preview.offline_singles_hidden > 0) && (
            <button
              type="button"
              onClick={() => runMutation.mutate(false)}
              disabled={runMutation.isPending}
              className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 px-4 py-2 text-xs font-semibold text-white"
            >
              <CheckCircle2 className="w-3.5 h-3.5" />
              Apply Cleanup ({preview.duplicates_affected} duplicate{preview.duplicates_affected === 1 ? '' : 's'})
            </button>
          )}
        </div>

        {error && <p className="text-xs text-rose-400">{error}</p>}

        {/* Dry-Run Preview Breakdown */}
        {preview && (
          <div className="space-y-3">
            <div className="flex flex-wrap items-center gap-3 text-xs text-slate-300">
              <span>
                Probed <strong className="text-white">{preview.probed_streams}</strong> streams
              </span>
              <span className="text-slate-600">•</span>
              <span>
                Found <strong className="text-amber-300">{preview.duplicate_clusters}</strong> duplicate channel group(s)
              </span>
              <span className="text-slate-600">•</span>
              <span>
                <strong className="text-emerald-400">{preview.backups_demoted}</strong> working duplicate(s) saved as failover backups
              </span>
            </div>

            {preview.clusters.length === 0 ? (
              <div className="rounded-xl border border-dashed border-slate-800 p-8 text-center text-xs text-slate-400">
                <Sparkles className="w-6 h-6 text-emerald-400 mx-auto mb-2" />
                No duplicate channels detected in this {groupId ? 'category' : 'layout'}! Your lineup is already clean.
              </div>
            ) : (
              <div className="max-h-[48vh] overflow-y-auto space-y-2.5 pr-1">
                {preview.clusters.map((cluster) => (
                  <div
                    key={cluster.cluster_key}
                    className="rounded-xl border border-slate-800 bg-slate-950/70 p-3 space-y-2 text-xs"
                  >
                    <div className="text-[11px] font-semibold uppercase tracking-wider text-slate-400">
                      Channel Group: <span className="text-white">{cluster.cluster_key}</span>
                    </div>

                    {/* Winner */}
                    <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-emerald-500/40 bg-emerald-500/10 px-3 py-2">
                      <div className="flex items-center gap-2 min-w-0">
                        <span className="rounded bg-emerald-600 px-1.5 py-0.5 text-[10px] font-bold text-white shrink-0">
                          KEEP #1
                        </span>
                        <span className="font-semibold text-white truncate">{cluster.winner.custom_name}</span>
                        <span className="text-[11px] text-slate-400">({cluster.winner.source_name})</span>
                      </div>
                      <div className="flex items-center gap-2">
                        <span className="font-mono text-[11px] text-emerald-200">
                          {formatQualityMeta(cluster.winner)}
                        </span>
                        <span
                          className={`rounded-full border px-2 py-0.5 text-[10px] font-semibold uppercase ${statusPill(cluster.winner.status)}`}
                        >
                          {cluster.winner.status}
                        </span>
                      </div>
                    </div>

                    {/* Demoted Duplicates */}
                    <div className="space-y-1 pl-3 border-l-2 border-slate-800">
                      {cluster.demoted.map((d) => (
                        <div
                          key={d.layout_channel_id}
                          className="flex flex-wrap items-center justify-between gap-2 rounded-md bg-slate-900/70 px-2.5 py-1.5 text-[11px]"
                        >
                          <div className="flex items-center gap-2 min-w-0">
                            {d.outcome.startsWith('backup_') ? (
                              <span className="inline-flex items-center gap-1 rounded bg-indigo-500/20 border border-indigo-500/30 px-1.5 py-0.5 text-[10px] text-indigo-300 shrink-0">
                                <Shield className="w-2.5 h-2.5" />
                                Backup + {action === 'delete' ? 'Remove' : 'Hide'}
                              </span>
                            ) : (
                              <span className="rounded bg-rose-500/20 border border-rose-500/30 px-1.5 py-0.5 text-[10px] text-rose-300 shrink-0">
                                {action === 'delete' ? 'Remove' : 'Hide'}
                              </span>
                            )}
                            <span className="text-slate-300 truncate">{d.custom_name}</span>
                            <span className="text-slate-500">({d.source_name})</span>
                          </div>
                          <div className="flex items-center gap-2">
                            <span className="font-mono text-slate-400">{formatQualityMeta(d)}</span>
                            <span
                              className={`rounded-full border px-1.5 py-0.2 text-[9px] uppercase ${statusPill(d.status)}`}
                            >
                              {d.status}
                            </span>
                          </div>
                        </div>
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
