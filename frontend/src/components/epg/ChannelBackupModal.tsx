import { useState } from 'react';
import { useMutation, useQuery } from '@tanstack/react-query';
import { Shield, Trash2, X } from 'lucide-react';
import { api } from '../../api/client';
import type { LayoutChannel } from '../../types/api';

interface ChannelBackupModalProps {
  layoutId: string;
  channel: LayoutChannel;
  onClose: () => void;
  onSaved: () => void;
}

export function ChannelBackupModal({ layoutId, channel, onClose, onSaved }: ChannelBackupModalProps) {
  const [backupIds, setBackupIds] = useState<string[]>(channel.backup_channel_ids ?? []);
  const [sourceId, setSourceId] = useState('');
  const [searchQ, setSearchQ] = useState('');

  const sourcesQuery = useQuery({
    queryKey: ['sources'],
    queryFn: api.listSources,
  });

  const activeSourceId = sourceId || sourcesQuery.data?.sources[0]?.id || '';

  const channelsQuery = useQuery({
    queryKey: ['backup-picker', activeSourceId, searchQ],
    queryFn: () =>
      api.listSourceChannels(activeSourceId, {
        q: searchQ || undefined,
        limit: 100,
      }),
    enabled: Boolean(activeSourceId),
  });

  const saveMutation = useMutation({
    mutationFn: () =>
      api.updateLayoutChannel(layoutId, channel.id, {
        backup_channel_ids: backupIds,
      }),
    onSuccess: () => {
      onSaved();
      onClose();
    },
  });

  const addBackup = (id: string) => {
    if (!backupIds.includes(id) && id !== channel.provider_channel_id) {
      setBackupIds([...backupIds, id]);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4">
      <div className="w-full max-w-xl rounded-2xl border border-slate-700 bg-slate-900 p-5 space-y-4 text-xs">
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2">
            <Shield className="w-5 h-5 text-emerald-400" />
            <div>
              <h3 className="text-sm font-bold text-white">Failover Backup Streams</h3>
              <p className="text-slate-400">{channel.custom_name}</p>
            </div>
          </div>
          <button type="button" onClick={onClose} className="text-slate-400 hover:text-white">
            <X className="w-4 h-4" />
          </button>
        </div>

        <p className="text-slate-400">
          When XC Stream Proxy mode is enabled for a user, StreamForge automatically tries these backup provider streams in order if the primary stream fails.
        </p>

        {/* Current Backup Chain */}
        <div className="space-y-1.5">
          <div className="text-[11px] font-semibold uppercase text-slate-400">
            Configured Failover Chain ({backupIds.length})
          </div>
          <div className="rounded-lg border border-slate-800 bg-slate-950 divide-y divide-slate-900">
            {backupIds.map((id, idx) => (
              <div key={id} className="flex items-center justify-between px-3 py-2">
                <span className="font-mono text-emerald-300">
                  Backup #{idx + 1}: {id}
                </span>
                <button
                  type="button"
                  onClick={() => setBackupIds(backupIds.filter((x) => x !== id))}
                  className="text-slate-500 hover:text-rose-400"
                >
                  <Trash2 className="w-3.5 h-3.5" />
                </button>
              </div>
            ))}
            {backupIds.length === 0 && (
              <div className="p-3 text-slate-500">No backup failover streams configured.</div>
            )}
          </div>
        </div>

        {/* Picker */}
        <div className="space-y-2">
          <div className="grid grid-cols-2 gap-2">
            <select
              value={activeSourceId}
              onChange={(e) => setSourceId(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
            >
              {(sourcesQuery.data?.sources ?? []).map((s) => (
                <option key={s.id} value={s.id}>
                  {s.name}
                </option>
              ))}
            </select>
            <input
              type="text"
              value={searchQ}
              onChange={(e) => setSearchQ(e.target.value)}
              placeholder="Search backup stream..."
              className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
            />
          </div>

          <div className="max-h-48 overflow-auto divide-y divide-slate-900 rounded-lg border border-slate-800 bg-slate-950">
            {(channelsQuery.data?.channels ?? []).map((c) => {
              const alreadyAdded = backupIds.includes(c.id);
              return (
                <button
                  key={c.id}
                  type="button"
                  disabled={alreadyAdded || c.id === channel.provider_channel_id}
                  onClick={() => addBackup(c.id)}
                  className="w-full flex items-center justify-between px-3 py-2 text-left hover:bg-emerald-600/15 disabled:opacity-40"
                >
                  <span className="text-white truncate">{c.raw_name}</span>
                  <span className="text-slate-400 shrink-0 ml-2">
                    {alreadyAdded ? 'Added' : c.category_name}
                  </span>
                </button>
              );
            })}
          </div>
        </div>

        <div className="flex justify-end gap-2 pt-2 border-t border-slate-800">
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg bg-slate-800 px-3.5 py-2 text-slate-300"
          >
            Cancel
          </button>
          <button
            type="button"
            onClick={() => saveMutation.mutate()}
            disabled={saveMutation.isPending}
            className="rounded-lg bg-emerald-600 hover:bg-emerald-500 px-4 py-2 font-semibold text-white"
          >
            Save Failover Chain
          </button>
        </div>
      </div>
    </div>
  );
}
