import { useState } from 'react';
import { useMutation } from '@tanstack/react-query';
import { Plus, Trash2, Wand2, X } from 'lucide-react';
import { api } from '../../api/client';
import type { BulkEditRequest, BulkEditResult, FormatRule } from '../../types/api';

interface BulkEditModalProps {
  layoutId: string;
  selectedChannelIds: string[];
  activeGroupId: string | null;
  onClose: () => void;
  onApplied: () => void;
}

export function BulkEditModal({
  layoutId,
  selectedChannelIds,
  activeGroupId,
  onClose,
  onApplied,
}: BulkEditModalProps) {
  const [rules, setRules] = useState<FormatRule[]>([{ type: 'strip_tags' }, { type: 'trim' }]);
  const [autoRenumber, setAutoRenumber] = useState(false);
  const [startNumber, setStartNumber] = useState(100);
  const [numberStep, setNumberStep] = useState(1);
  const [visibilityAction, setVisibilityAction] = useState<'none' | 'hide' | 'unhide'>('none');
  const [offsetEnabled, setOffsetEnabled] = useState(false);
  const [offsetMin, setOffsetMin] = useState(0);
  const [preview, setPreview] = useState<BulkEditResult | null>(null);
  const [error, setError] = useState<string | null>(null);

  const buildPayload = (dryRun: boolean): BulkEditRequest => ({
    dry_run: dryRun,
    channel_ids: selectedChannelIds.length > 0 ? selectedChannelIds : undefined,
    group_id: selectedChannelIds.length === 0 ? activeGroupId : undefined,
    format_rules: rules,
    auto_renumber: autoRenumber,
    start_number: startNumber,
    number_step: numberStep,
    set_hidden: visibilityAction === 'none' ? undefined : visibilityAction === 'hide',
    set_epg_offset_min: offsetEnabled ? offsetMin : undefined,
  });

  const previewMutation = useMutation({
    mutationFn: () => api.bulkEditLayoutChannels(layoutId, buildPayload(true)),
    onSuccess: (res) => {
      setError(null);
      setPreview(res);
    },
    onError: (err) => setError(err instanceof Error ? err.message : 'Preview failed'),
  });

  const applyMutation = useMutation({
    mutationFn: () => api.bulkEditLayoutChannels(layoutId, buildPayload(false)),
    onSuccess: () => {
      onApplied();
      onClose();
    },
    onError: (err) => setError(err instanceof Error ? err.message : 'Apply failed'),
  });

  const scopeLabel =
    selectedChannelIds.length > 0
      ? `${selectedChannelIds.length} selected channel(s)`
      : activeGroupId
        ? 'all channels in active group'
        : 'all channels in layout';

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4">
      <div className="w-full max-w-4xl max-h-[90vh] flex flex-col rounded-2xl border border-slate-700 bg-slate-900 p-5 space-y-4">
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2">
            <Wand2 className="w-5 h-5 text-indigo-400" />
            <div>
              <h3 className="text-base font-bold text-white">Bulk Edit &amp; Regex Formatting</h3>
              <p className="text-xs text-slate-400">Scope: {scopeLabel}</p>
            </div>
          </div>
          <button type="button" onClick={onClose} className="text-slate-400 hover:text-white">
            <X className="w-5 h-5" />
          </button>
        </div>

        <div className="overflow-auto space-y-4 pr-1">
          {/* Format Rules Pipeline */}
          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold uppercase tracking-wider text-slate-400">
                Name Transformation Pipeline
              </span>
              <button
                type="button"
                onClick={() => setRules([...rules, { type: 'replace', find: '', replacement: '' }])}
                className="inline-flex items-center gap-1 rounded bg-slate-800 hover:bg-slate-700 px-2.5 py-1 text-xs text-indigo-300"
              >
                <Plus className="w-3.5 h-3.5" />
                Add Rule
              </button>
            </div>

            {rules.map((rule, idx) => (
              <div key={idx} className="flex flex-wrap items-center gap-2 rounded-lg border border-slate-800 bg-slate-950 p-2.5">
                <select
                  value={rule.type}
                  onChange={(e) => {
                    const next = [...rules];
                    next[idx] = { type: e.target.value as FormatRule['type'] };
                    setRules(next);
                  }}
                  className="rounded border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs text-white"
                >
                  <option value="strip_tags">Strip Quality/Region Tags (US |, FHD, 4K, HEVC)</option>
                  <option value="replace">Literal Find &amp; Replace</option>
                  <option value="regex_replace">Regex Find &amp; Replace</option>
                  <option value="strip_prefix">Strip Prefix</option>
                  <option value="strip_suffix">Strip Suffix</option>
                  <option value="trim">Trim &amp; Collapse Spaces</option>
                  <option value="case">Case Conversion</option>
                </select>

                {(rule.type === 'replace' ||
                  rule.type === 'regex_replace' ||
                  rule.type === 'strip_prefix' ||
                  rule.type === 'strip_suffix') && (
                  <input
                    type="text"
                    value={rule.find ?? ''}
                    placeholder={rule.type === 'regex_replace' ? 'Regex pattern...' : 'Find text...'}
                    onChange={(e) => {
                      const next = [...rules];
                      next[idx] = { ...rule, find: e.target.value };
                      setRules(next);
                    }}
                    className="flex-1 min-w-[140px] rounded border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs font-mono text-white"
                  />
                )}

                {(rule.type === 'replace' || rule.type === 'regex_replace') && (
                  <input
                    type="text"
                    value={rule.replacement ?? ''}
                    placeholder="Replacement..."
                    onChange={(e) => {
                      const next = [...rules];
                      next[idx] = { ...rule, replacement: e.target.value };
                      setRules(next);
                    }}
                    className="flex-1 min-w-[140px] rounded border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs font-mono text-white"
                  />
                )}

                {rule.type === 'case' && (
                  <select
                    value={rule.case_mode ?? 'title'}
                    onChange={(e) => {
                      const next = [...rules];
                      next[idx] = { ...rule, case_mode: e.target.value as 'title' | 'upper' | 'lower' };
                      setRules(next);
                    }}
                    className="rounded border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs text-white"
                  >
                    <option value="title">Title Case</option>
                    <option value="upper">UPPERCASE</option>
                    <option value="lower">lowercase</option>
                  </select>
                )}

                <button
                  type="button"
                  onClick={() => setRules(rules.filter((_, i) => i !== idx))}
                  className="ml-auto p-1 text-slate-500 hover:text-rose-400"
                >
                  <Trash2 className="w-3.5 h-3.5" />
                </button>
              </div>
            ))}
          </div>

          {/* Renumbering, Visibility & Time-Shift */}
          <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
            <div className="rounded-lg border border-slate-800 bg-slate-950 p-3 space-y-2">
              <label className="flex items-center gap-2 text-xs font-medium text-white">
                <input
                  type="checkbox"
                  checked={autoRenumber}
                  onChange={(e) => setAutoRenumber(e.target.checked)}
                />
                Auto-Renumber Channels
              </label>
              {autoRenumber && (
                <div className="grid grid-cols-2 gap-2">
                  <div>
                    <label className="block text-[11px] text-slate-400">Start #</label>
                    <input
                      type="number"
                      value={startNumber}
                      onChange={(e) => setStartNumber(Number(e.target.value))}
                      className="w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-white"
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] text-slate-400">Step</label>
                    <input
                      type="number"
                      min={1}
                      value={numberStep}
                      onChange={(e) => setNumberStep(Number(e.target.value))}
                      className="w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-white"
                    />
                  </div>
                </div>
              )}
            </div>

            <div className="rounded-lg border border-slate-800 bg-slate-950 p-3 space-y-2">
              <label className="block text-xs font-medium text-white">Visibility</label>
              <select
                value={visibilityAction}
                onChange={(e) => setVisibilityAction(e.target.value as 'none' | 'hide' | 'unhide')}
                className="w-full rounded border border-slate-700 bg-slate-900 px-2 py-1.5 text-xs text-white"
              >
                <option value="none">Leave Unchanged</option>
                <option value="hide">Hide All in Scope</option>
                <option value="unhide">Unhide All in Scope</option>
              </select>
            </div>

            <div className="rounded-lg border border-slate-800 bg-slate-950 p-3 space-y-2">
              <label className="flex items-center gap-2 text-xs font-medium text-white">
                <input
                  type="checkbox"
                  checked={offsetEnabled}
                  onChange={(e) => setOffsetEnabled(e.target.checked)}
                />
                Set EPG Time-Shift (min)
              </label>
              {offsetEnabled && (
                <input
                  type="number"
                  step={30}
                  value={offsetMin}
                  onChange={(e) => setOffsetMin(Number(e.target.value))}
                  placeholder="e.g. +60 or -180"
                  className="w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-white"
                />
              )}
            </div>
          </div>

          {error && (
            <div className="rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">
              {error}
            </div>
          )}

          {/* Dry-Run Preview Table */}
          {preview && (
            <div className="rounded-lg border border-slate-800 bg-slate-950 overflow-hidden">
              <div className="px-3 py-2 bg-slate-900/80 border-b border-slate-800 flex items-center justify-between text-xs">
                <span className="font-semibold text-white">
                  Dry-Run Preview ({preview.total_changed} of {preview.total_scanned} channels will change)
                </span>
                {preview.total_scanned > preview.preview.length && (
                  <span className="text-slate-400">Showing first {preview.preview.length} rows</span>
                )}
              </div>
              <div className="max-h-56 overflow-auto divide-y divide-slate-900 text-xs">
                {preview.preview.map((item) => (
                  <div
                    key={item.channel_id}
                    className={`grid grid-cols-12 px-3 py-1.5 ${item.changed ? 'bg-indigo-500/5' : 'opacity-50'}`}
                  >
                    <div className="col-span-5 truncate text-slate-400">{item.old_name}</div>
                    <div className="col-span-1 text-center text-slate-600">→</div>
                    <div className="col-span-4 truncate font-medium text-emerald-300">{item.new_name}</div>
                    <div className="col-span-2 text-right font-mono text-indigo-300">
                      {item.new_number !== null ? `#${item.new_number}` : '—'}
                    </div>
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>

        <div className="flex items-center justify-end gap-2 pt-2 border-t border-slate-800">
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg bg-slate-800 px-3.5 py-2 text-xs text-slate-300"
          >
            Cancel
          </button>
          <button
            type="button"
            onClick={() => previewMutation.mutate()}
            disabled={previewMutation.isPending}
            className="rounded-lg border border-indigo-500/50 bg-indigo-600/20 hover:bg-indigo-600/30 px-4 py-2 text-xs font-semibold text-indigo-200"
          >
            {previewMutation.isPending ? 'Previewing...' : 'Preview Diff (Dry Run)'}
          </button>
          <button
            type="button"
            onClick={() => applyMutation.mutate()}
            disabled={applyMutation.isPending}
            className="rounded-lg bg-indigo-600 hover:bg-indigo-500 px-4 py-2 text-xs font-semibold text-white"
          >
            {applyMutation.isPending ? 'Applying...' : 'Commit Changes'}
          </button>
        </div>
      </div>
    </div>
  );
}
