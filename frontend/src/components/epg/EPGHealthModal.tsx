import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { AlertTriangle, CheckCircle2, HeartPulse, RefreshCw, Sparkles, X } from 'lucide-react';
import { api } from '../../api/client';

interface EPGHealthModalProps {
  layoutId: string;
  layoutName: string;
  onClose: () => void;
  onChanged: () => void;
}

type FilterStatus = 'needs_attention' | 'all' | 'unmapped' | 'empty' | 'expiring' | 'healthy';

export function EPGHealthModal({ layoutId, layoutName, onClose, onChanged }: EPGHealthModalProps) {
  const qc = useQueryClient();
  const [filter, setFilter] = useState<FilterStatus>('needs_attention');
  const [msg, setMsg] = useState<string | null>(null);

  const healthQuery = useQuery({
    queryKey: ['epg-health', layoutId],
    queryFn: () => api.getLayoutEPGHealth(layoutId),
  });

  const applyMapMutation = useMutation({
    mutationFn: (vars: { channelId: string; epgChannelId: string; asFallback: boolean }) =>
      api.updateLayoutChannel(
        layoutId,
        vars.channelId,
        vars.asFallback
          ? { fallback_epg_channel_id: vars.epgChannelId }
          : { epg_channel_id: vars.epgChannelId },
      ),
    onSuccess: (_res, vars) => {
      setMsg(vars.asFallback ? 'Secondary fallback EPG linked!' : 'Primary EPG mapped & locked!');
      void qc.invalidateQueries({ queryKey: ['epg-health', layoutId] });
      onChanged();
    },
  });

  const data = healthQuery.data;
  const summary = data?.summary;
  const allChannels = data?.channels ?? [];
  const filtered = allChannels.filter((c) => {
    if (filter === 'all') return true;
    if (filter === 'needs_attention') return c.status !== 'healthy';
    return c.status === filter;
  });

  const badgeForStatus = (status: string) => {
    switch (status) {
      case 'healthy':
        return 'bg-emerald-500/15 text-emerald-300 border-emerald-500/30';
      case 'expiring':
        return 'bg-amber-500/15 text-amber-300 border-amber-500/30';
      case 'empty':
        return 'bg-orange-500/15 text-orange-300 border-orange-500/30';
      default:
        return 'bg-rose-500/15 text-rose-300 border-rose-500/30';
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4"
      onClick={onClose}
    >
      <div
        className="w-full max-w-4xl rounded-2xl border border-slate-700 bg-slate-900 p-5 space-y-4 shadow-2xl"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between gap-3">
          <div className="flex items-center gap-2">
            <HeartPulse className="w-5 h-5 text-emerald-400" />
            <div>
              <h3 className="text-sm font-bold text-white">
                EPG Health &amp; Fix Missing Guides — {layoutName}
              </h3>
              <p className="text-[11px] text-slate-400">
                Spot unmapped, empty, or expiring channels and click any suggested EPG chip to fix inline.
              </p>
            </div>
          </div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => healthQuery.refetch()}
              className="p-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-slate-300"
              title="Refresh EPG health"
            >
              <RefreshCw className={`w-4 h-4 ${healthQuery.isFetching ? 'animate-spin' : ''}`} />
            </button>
            <button type="button" onClick={onClose} className="text-slate-400 hover:text-white">
              <X className="w-5 h-5" />
            </button>
          </div>
        </div>

        {/* Summary Filter Pills */}
        {summary && (
          <div className="flex flex-wrap gap-2 text-xs">
            {(
              [
                ['needs_attention', `Needs Fix (${summary.unmapped + summary.empty + summary.expiring})`],
                ['unmapped', `Unmapped (${summary.unmapped})`],
                ['empty', `Empty 0 Shows (${summary.empty})`],
                ['expiring', `Expiring <24h (${summary.expiring})`],
                ['healthy', `Healthy (${summary.healthy})`],
                ['all', `All (${summary.total})`],
              ] as const
            ).map(([val, label]) => (
              <button
                key={val}
                type="button"
                onClick={() => setFilter(val)}
                className={`rounded-lg px-3 py-1.5 font-medium border transition ${
                  filter === val
                    ? 'border-indigo-400 bg-indigo-600 text-white'
                    : 'border-slate-800 bg-slate-950 text-slate-300 hover:border-slate-700'
                }`}
              >
                {label}
              </button>
            ))}
          </div>
        )}

        {msg && (
          <div className="text-xs rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-1.5 text-emerald-300">
            {msg}
          </div>
        )}

        {/* Channel Queue */}
        <div className="max-h-[55vh] overflow-y-auto rounded-xl border border-slate-800 bg-slate-950/70 divide-y divide-slate-800/80">
          {healthQuery.isLoading ? (
            <div className="p-8 text-center text-xs text-slate-400">Analyzing EPG coverage...</div>
          ) : filtered.length === 0 ? (
            <div className="p-10 text-center space-y-2">
              <CheckCircle2 className="w-8 h-8 text-emerald-400 mx-auto" />
              <div className="text-sm font-medium text-white">All clear in this view!</div>
              <div className="text-xs text-slate-400">
                Switch to <strong>All</strong> to inspect healthy channels or assign secondary fallback EPGs.
              </div>
            </div>
          ) : (
            filtered.map((ch) => (
              <div key={ch.layout_channel_id} className="p-3.5 space-y-2 text-xs">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2 min-w-0">
                    <span
                      className={`rounded-full border px-2 py-0.5 text-[10px] font-semibold uppercase ${badgeForStatus(ch.status)}`}
                    >
                      {ch.status}
                    </span>
                    <span className="font-semibold text-white truncate">
                      {ch.channel_number != null ? `#${ch.channel_number} ` : ''}
                      {ch.custom_name}
                    </span>
                    <span className="text-slate-500">({ch.group_name})</span>
                  </div>
                  <div className="flex items-center gap-2 text-[11px] text-slate-400">
                    {ch.epg_xmltv_id && (
                      <span className="font-mono text-indigo-300">Primary: {ch.epg_xmltv_id}</span>
                    )}
                    {ch.fallback_epg_xmltv_id && (
                      <span className="font-mono text-emerald-300">
                        Fallback: {ch.fallback_epg_xmltv_id}
                      </span>
                    )}
                    <span>
                      {ch.upcoming_count} shows ({ch.hours_remaining}h left)
                    </span>
                  </div>
                </div>

                {ch.suggestions.length > 0 && (
                  <div className="flex flex-wrap items-center gap-1.5 pt-1">
                    <span className="inline-flex items-center gap-1 text-[11px] text-slate-400 mr-1">
                      <Sparkles className="w-3 h-3 text-indigo-400" />
                      1-Click Fix:
                    </span>
                    {ch.suggestions.map((sug) => (
                      <div
                        key={sug.epg_channel_id}
                        className="inline-flex items-center rounded-lg border border-indigo-500/30 bg-indigo-600/10 overflow-hidden"
                      >
                        <button
                          type="button"
                          onClick={() =>
                            applyMapMutation.mutate({
                              channelId: ch.layout_channel_id,
                              epgChannelId: sug.epg_channel_id,
                              asFallback: false,
                            })
                          }
                          disabled={applyMapMutation.isPending}
                          className="px-2.5 py-1 text-[11px] text-indigo-200 hover:bg-indigo-600/30 transition"
                          title={`Set as Primary EPG (${sug.epg_source_name})`}
                        >
                          <strong>{sug.display_name}</strong>{' '}
                          <span className="text-indigo-300/70 font-mono">
                            ({Math.round(sug.score * 100)}% • {sug.upcoming_count} shows)
                          </span>
                        </button>
                        {ch.epg_channel_id && (
                          <button
                            type="button"
                            onClick={() =>
                              applyMapMutation.mutate({
                                channelId: ch.layout_channel_id,
                                epgChannelId: sug.epg_channel_id,
                                asFallback: true,
                              })
                            }
                            disabled={applyMapMutation.isPending}
                            className="border-l border-indigo-500/30 px-2 py-1 text-[10px] text-emerald-300 hover:bg-emerald-600/20"
                            title="Assign as Secondary Fallback EPG"
                          >
                            +Fallback
                          </button>
                        )}
                      </div>
                    ))}
                  </div>
                )}

                {ch.status !== 'healthy' && ch.suggestions.length === 0 && (
                  <div className="flex items-center gap-1.5 text-[11px] text-slate-500">
                    <AlertTriangle className="w-3.5 h-3.5 text-amber-400" />
                    No fuzzy matches yet — install a regional EPG preset in <strong>EPG &amp; Curated Catalog</strong> or run <strong>AI EPG Studio</strong>.
                  </div>
                )}
              </div>
            ))
          )}
        </div>
      </div>
    </div>
  );
}
