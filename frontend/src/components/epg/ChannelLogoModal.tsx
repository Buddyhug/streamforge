import { useState } from 'react';
import { useMutation, useQuery } from '@tanstack/react-query';
import { Image as ImageIcon, Search, ShieldCheck, Sparkles, Upload, X } from 'lucide-react';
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
  const [activeTab, setActiveTab] = useState<'library' | 'custom'>('library');
  const [libQuery, setLibQuery] = useState(channel.custom_name.replace(/^(US|UK|CA)\s*[|:]\s*/i, '').split(/\s+/)[0] ?? '');
  const [libCategory, setLibCategory] = useState('');
  const [error, setError] = useState<string | null>(null);

  const libraryQuery = useQuery({
    queryKey: ['logo-library', libQuery, libCategory],
    queryFn: () => api.searchLogoLibrary({ q: libQuery || undefined, category: libCategory || undefined }),
  });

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

  const logos = libraryQuery.data?.logos ?? [];
  const categories = libraryQuery.data?.categories ?? [];

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4" onClick={onClose}>
      <div
        className="w-full max-w-2xl rounded-2xl border border-slate-700 bg-slate-900 p-5 space-y-4 shadow-2xl"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2 min-w-0">
            <ImageIcon className="w-5 h-5 text-indigo-400 shrink-0" />
            <h3 className="text-sm font-bold text-white truncate">
              Logo Picker: {channel.custom_name}
            </h3>
          </div>
          <button type="button" onClick={onClose} className="text-slate-400 hover:text-white">
            <X className="w-4 h-4" />
          </button>
        </div>

        {/* Live Preview Banner */}
        <div className="flex items-center gap-4 rounded-xl border border-slate-800 bg-slate-950 p-3">
          <div className="h-16 w-24 shrink-0 rounded-lg border border-slate-800 bg-slate-900 flex items-center justify-center p-2">
            {logoUrl ? (
              <img
                src={logoUrl}
                alt={channel.custom_name}
                className="max-h-12 max-w-full object-contain"
              />
            ) : (
              <span className="text-[11px] text-slate-500">None</span>
            )}
          </div>
          <div className="flex-1 min-w-0 space-y-1.5 text-xs">
            <div className="text-slate-400 truncate font-mono text-[11px]">
              {logoUrl || 'No logo selected yet'}
            </div>
            <div className="flex flex-wrap gap-2">
              <button
                type="button"
                onClick={useCachedProxy}
                disabled={!logoUrl.startsWith('http')}
                className="inline-flex items-center gap-1 rounded-md bg-slate-800 hover:bg-slate-700 disabled:opacity-40 px-2.5 py-1 text-[11px] text-emerald-300"
                title="Cache remote logo on your StreamForge server"
              >
                <ShieldCheck className="w-3 h-3" />
                Cache Locally
              </button>
              {logoUrl && (
                <button
                  type="button"
                  onClick={() => setLogoUrl('')}
                  className="rounded-md bg-slate-800 hover:bg-slate-700 px-2.5 py-1 text-[11px] text-rose-300"
                >
                  Clear
                </button>
              )}
            </div>
          </div>
        </div>

        {/* Tabs */}
        <div className="flex gap-2 border-b border-slate-800 pb-2 text-xs">
          <button
            type="button"
            onClick={() => setActiveTab('library')}
            className={`inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 font-medium ${
              activeTab === 'library'
                ? 'bg-indigo-600 text-white'
                : 'bg-slate-800 text-slate-300 hover:bg-slate-700'
            }`}
          >
            <Sparkles className="w-3.5 h-3.5" />
            Built-In Logo Pack ({libraryQuery.data?.total ?? 0})
          </button>
          <button
            type="button"
            onClick={() => setActiveTab('custom')}
            className={`inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 font-medium ${
              activeTab === 'custom'
                ? 'bg-indigo-600 text-white'
                : 'bg-slate-800 text-slate-300 hover:bg-slate-700'
            }`}
          >
            <Upload className="w-3.5 h-3.5" />
            Custom URL / Upload
          </button>
        </div>

        {activeTab === 'library' ? (
          <div className="space-y-3">
            <div className="flex flex-wrap items-center gap-2">
              <div className="relative flex-1 min-w-[180px]">
                <Search className="w-3.5 h-3.5 text-slate-500 absolute left-2.5 top-2.5" />
                <input
                  type="text"
                  value={libQuery}
                  onChange={(e) => setLibQuery(e.target.value)}
                  placeholder="Search ESPN, HBO, Sky Sports, CNN..."
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 pl-8 pr-3 py-1.5 text-xs text-white focus:border-indigo-500 focus:outline-none"
                />
              </div>
              <select
                value={libCategory}
                onChange={(e) => setLibCategory(e.target.value)}
                className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white"
              >
                <option value="">All Categories</option>
                {categories.map((c) => (
                  <option key={c} value={c}>
                    {c}
                  </option>
                ))}
              </select>
              {libQuery && (
                <button
                  type="button"
                  onClick={() => setLibQuery('')}
                  className="text-xs text-slate-400 hover:text-white"
                >
                  Show All
                </button>
              )}
            </div>

            <div className="grid grid-cols-3 sm:grid-cols-4 gap-2 max-h-60 overflow-y-auto pr-1">
              {logos.length === 0 ? (
                <div className="col-span-full py-8 text-center text-xs text-slate-500">
                  No matching logos in built-in pack. Clear search or switch to Custom URL / Upload.
                </div>
              ) : (
                logos.map((item) => {
                  const selected = logoUrl === item.url;
                  return (
                    <button
                      key={item.id}
                      type="button"
                      onClick={() => setLogoUrl(item.url)}
                      className={`rounded-lg border p-2 flex flex-col items-center gap-1.5 text-center transition ${
                        selected
                          ? 'border-indigo-400 bg-indigo-600/20'
                          : 'border-slate-800 bg-slate-950/70 hover:border-slate-600'
                      }`}
                    >
                      <div className="h-10 w-full flex items-center justify-center">
                        <img
                          src={item.url}
                          alt={item.name}
                          loading="lazy"
                          className="max-h-9 max-w-full object-contain"
                        />
                      </div>
                      <span className="text-[11px] font-medium text-slate-200 truncate w-full">
                        {item.name}
                      </span>
                      <span className="text-[9px] text-slate-500">
                        {item.category} • {item.country}
                      </span>
                    </button>
                  );
                })
              )}
            </div>
          </div>
        ) : (
          <div className="space-y-3 text-xs">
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

            <label className="w-full inline-flex items-center justify-center gap-1.5 rounded-lg border border-dashed border-slate-700 bg-slate-950 hover:border-indigo-500 py-3 text-slate-300 cursor-pointer">
              <Upload className="w-4 h-4 text-indigo-400" />
              {uploadMutation.isPending ? 'Uploading...' : 'Upload Local Image (PNG / WebP / SVG)'}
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
          </div>
        )}

        {error && <p className="text-xs text-rose-400">{error}</p>}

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
