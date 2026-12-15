import { useState } from 'react';
import { useMutation, useQuery } from '@tanstack/react-query';
import { Link2, RefreshCw, X } from 'lucide-react';
import { api } from '../../api/client';
import type { FormatRule, LayoutGroup } from '../../types/api';

interface GroupAutoSyncModalProps {
  layoutId: string;
  group: LayoutGroup;
  onClose: () => void;
  onSaved: () => void;
}

export function GroupAutoSyncModal({ layoutId, group, onClose, onSaved }: GroupAutoSyncModalProps) {
  const [name, setName] = useState(group.name);
  const [startingNumber, setStartingNumber] = useState<string>(
    group.starting_number !== null ? String(group.starting_number) : '',
  );
  const [autoSync, setAutoSync] = useState(group.auto_sync_enabled);
  const [selectedSourceId, setSelectedSourceId] = useState('');
  const [linkedCats, setLinkedCats] = useState<Set<string>>(new Set(group.linked_category_ids ?? []));
  const [includeRegex, setIncludeRegex] = useState(group.sync_include_regex ?? '');
  const [excludeRegex, setExcludeRegex] = useState(group.sync_exclude_regex ?? '');
  const [stripTagsOnSync, setStripTagsOnSync] = useState(
    (group.default_format_rules ?? []).some((r) => r.type === 'strip_tags'),
  );

  const sourcesQuery = useQuery({
    queryKey: ['sources'],
    queryFn: api.listSources,
  });

  const activeSourceId = selectedSourceId || sourcesQuery.data?.sources[0]?.id || '';

  const categoriesQuery = useQuery({
    queryKey: ['autosync-categories', activeSourceId],
    queryFn: () => api.listSourceCategories(activeSourceId),
    enabled: Boolean(activeSourceId),
  });

  const saveMutation = useMutation({
    mutationFn: () => {
      const defaultRules: FormatRule[] = stripTagsOnSync
        ? [{ type: 'strip_tags' }, { type: 'trim' }]
        : [];
      return api.updateLayoutGroup(layoutId, group.id, {
        name,
        starting_number: startingNumber.trim() === '' ? null : Number(startingNumber),
        auto_sync_enabled: autoSync,
        linked_category_ids: Array.from(linkedCats),
        sync_include_regex: includeRegex.trim(),
        sync_exclude_regex: excludeRegex.trim(),
        default_format_rules: defaultRules,
      });
    },
    onSuccess: () => {
      onSaved();
      onClose();
    },
  });

  const clearExclusionsMutation = useMutation({
    mutationFn: () => api.clearGroupExclusions(layoutId, group.id),
    onSuccess: () => onSaved(),
  });

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4">
      <div className="w-full max-w-2xl rounded-2xl border border-slate-700 bg-slate-900 p-5 space-y-4">
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2">
            <Link2 className="w-5 h-5 text-emerald-400" />
            <h3 className="text-base font-bold text-white">Group Settings &amp; Auto-Syncing Categories</h3>
          </div>
          <button type="button" onClick={onClose} className="text-slate-400 hover:text-white">
            <X className="w-5 h-5" />
          </button>
        </div>

        <div className="space-y-3 text-xs">
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="block text-slate-300 mb-1">Group Name</label>
              <input
                type="text"
                value={name}
                onChange={(e) => setName(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
              />
            </div>
            <div>
              <label className="block text-slate-300 mb-1">Starting Channel Number (optional)</label>
              <input
                type="number"
                value={startingNumber}
                onChange={(e) => setStartingNumber(e.target.value)}
                placeholder="e.g. 200"
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
              />
            </div>
          </div>

          <label className="flex items-center gap-2 rounded-lg border border-slate-800 bg-slate-950 p-3 text-white font-medium">
            <input
              type="checkbox"
              checked={autoSync}
              onChange={(e) => setAutoSync(e.target.checked)}
            />
            Automatically pull newly added provider channels from linked categories on sync
          </label>

          <div className="rounded-lg border border-slate-800 bg-slate-950 p-3 space-y-2.5">
            <div className="flex items-center justify-between">
              <span className="font-semibold text-slate-300">
                Linked Provider Categories ({linkedCats.size} selected)
              </span>
              <select
                value={activeSourceId}
                onChange={(e) => setSelectedSourceId(e.target.value)}
                className="rounded border border-slate-700 bg-slate-900 px-2.5 py-1 text-xs text-white"
              >
                {(sourcesQuery.data?.sources ?? []).map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.name}
                  </option>
                ))}
              </select>
            </div>

            <div className="max-h-40 overflow-auto grid grid-cols-1 sm:grid-cols-2 gap-1.5">
              {(categoriesQuery.data?.categories ?? []).map((cat) => {
                const checked = linkedCats.has(cat.id);
                return (
                  <label
                    key={cat.id}
                    className={`flex items-center gap-2 rounded px-2 py-1.5 cursor-pointer border ${
                      checked
                        ? 'border-emerald-500/50 bg-emerald-500/10 text-white'
                        : 'border-slate-800 bg-slate-900/50 text-slate-300'
                    }`}
                  >
                    <input
                      type="checkbox"
                      checked={checked}
                      onChange={() => {
                        const next = new Set(linkedCats);
                        if (checked) next.delete(cat.id);
                        else next.add(cat.id);
                        setLinkedCats(next);
                      }}
                    />
                    <span className="truncate flex-1">{cat.name}</span>
                    <span className="text-[10px] text-slate-500">{cat.channel_count}</span>
                  </label>
                );
              })}
            </div>
          </div>

          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="block text-slate-400 mb-1">Include Regex (optional)</label>
              <input
                type="text"
                value={includeRegex}
                onChange={(e) => setIncludeRegex(e.target.value)}
                placeholder="e.g. (?i)FHD|4K"
                className="w-full rounded border border-slate-700 bg-slate-950 px-2.5 py-1.5 font-mono text-white"
              />
            </div>
            <div>
              <label className="block text-slate-400 mb-1">Exclude Regex (optional)</label>
              <input
                type="text"
                value={excludeRegex}
                onChange={(e) => setExcludeRegex(e.target.value)}
                placeholder="e.g. (?i)Backup|SD"
                className="w-full rounded border border-slate-700 bg-slate-950 px-2.5 py-1.5 font-mono text-white"
              />
            </div>
          </div>

          <div className="flex items-center justify-between rounded-lg border border-slate-800 bg-slate-950 p-3">
            <label className="flex items-center gap-2 text-slate-200">
              <input
                type="checkbox"
                checked={stripTagsOnSync}
                onChange={(e) => setStripTagsOnSync(e.target.checked)}
              />
              Auto-strip region/quality tags (US |, FHD, 4K) on newly synced channels
            </label>
            {group.exclusion_count > 0 && (
              <button
                type="button"
                onClick={() => clearExclusionsMutation.mutate()}
                className="inline-flex items-center gap-1 text-[11px] text-amber-400 hover:underline"
              >
                <RefreshCw className="w-3 h-3" />
                Reset {group.exclusion_count} excluded
              </button>
            )}
          </div>
        </div>

        <div className="flex justify-end gap-2 pt-2 border-t border-slate-800">
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg bg-slate-800 px-3.5 py-2 text-xs text-slate-300"
          >
            Cancel
          </button>
          <button
            type="button"
            onClick={() => saveMutation.mutate()}
            disabled={saveMutation.isPending}
            className="rounded-lg bg-emerald-600 hover:bg-emerald-500 px-4 py-2 text-xs font-semibold text-white"
          >
            {saveMutation.isPending ? 'Saving...' : 'Save Group Rules'}
          </button>
        </div>
      </div>
    </div>
  );
}
