import { useState } from 'react';
import { useMutation } from '@tanstack/react-query';
import { Image as ImageIcon, ShieldCheck, Upload, X } from 'lucide-react';
import { api } from '../../api/client';
import type { LayoutChannel } from '../../types/api';

interface ChannelLogoModalProps {
  layoutId: string;
  channel: LayoutChannel;
  onClose: () => void;
  onSaved: () => void;
}

export function ChannelLogoModal({ layoutId, channel, onClose, onSaved }: ChannelLogoModalProps) {
  const [logoUrl, setLogoUrl] = useState(channel.custom_logo_url ?? channel.provider_logo_url ?? '');
  const [error, setError] = useState<string | null>(null);

  const uploadMutation = useMutation({
    mutationFn: (file: File) => api.uploadLogo(file),
    onSuccess: (res) => {
      setError(null);
      setLogoUrl(res.url);
    },
    onError: (err) => setError(err instanceof Error ? err.message : 'Upload failed'),
  });

  const saveMutation = useMutation({
    mutationFn: () =>
      api.updateLayoutChannel(layoutId, channel.id, {
        custom_logo_url: logoUrl.trim(),
      }),
    onSuccess: () => {
      onSaved();
      onClose();
    },
    onError: (err) => setError(err instanceof Error ? err.message : 'Save failed'),
  });

  const useCachedProxy = () => {
    const raw = logoUrl.trim() || channel.provider_logo_url || '';
    if (raw.startsWith('http://') || raw.startsWith('https://')) {
      setLogoUrl(api.logoProxyUrl(raw));
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4">
      <div className="w-full max-w-md rounded-2xl border border-slate-700 bg-slate-900 p-5 space-y-4">
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2">
            <ImageIcon className="w-5 h-5 text-indigo-400" />
            <h3 className="text-sm font-bold text-white truncate">
              Logo: {channel.custom_name}
            </h3>
          </div>
          <button type="button" onClick={onClose} className="text-slate-400 hover:text-white">
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="flex items-center justify-center h-24 rounded-xl border border-slate-800 bg-slate-950 p-3">
          {logoUrl ? (
            <img
              src={logoUrl}
              alt={channel.custom_name}
              className="max-h-16 max-w-full object-contain"
            />
          ) : (
            <span className="text-xs text-slate-500">No logo configured</span>
          )}
        </div>

        <div className="space-y-2.5 text-xs">
          <div>
            <label className="block text-slate-400 mb-1">Custom Logo URL</label>
            <input
              type="text"
              value={logoUrl}
              onChange={(e) => setLogoUrl(e.target.value)}
              placeholder="https://... or upload below"
              className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
            />
          </div>

          <div className="flex items-center gap-2">
            <label className="flex-1 inline-flex items-center justify-center gap-1.5 rounded-lg border border-dashed border-slate-700 bg-slate-950 hover:border-indigo-500 py-2 text-slate-300 cursor-pointer">
              <Upload className="w-3.5 h-3.5 text-indigo-400" />
              {uploadMutation.isPending ? 'Uploading...' : 'Upload Local Image'}
              <input
                type="file"
                accept="image/png,image/jpeg,image/webp,image/svg+xml,image/gif"
                className="hidden"
                onChange={(e) => {
                  const f = e.target.files?.[0];
                  if (f) uploadMutation.mutate(f);
                }}
              />
            </label>
            <button
              type="button"
              onClick={useCachedProxy}
              className="inline-flex items-center gap-1 rounded-lg bg-slate-800 hover:bg-slate-700 px-3 py-2 text-emerald-300"
              title="Cache external logo locally via StreamForge proxy"
            >
              <ShieldCheck className="w-3.5 h-3.5" />
              Cache Locally
            </button>
          </div>

          {error && <p className="text-rose-400">{error}</p>}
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
            className="rounded-lg bg-indigo-600 hover:bg-indigo-500 px-4 py-2 text-xs font-semibold text-white"
          >
            Save Logo
          </button>
        </div>
      </div>
    </div>
  );
}
