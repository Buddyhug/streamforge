import { FormEvent, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Archive,
  Download,
  HardDrive,
  Image as ImageIcon,
  Plus,
  RotateCcw,
  Trash2,
  Upload,
} from 'lucide-react';
import { api } from '../api/client';

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

export function SettingsBackupsPage() {
  const qc = useQueryClient();

  // Backups state
  const [backupMsg, setBackupMsg] = useState<{ ok: boolean; text: string } | null>(null);

  // Logo Pack importer state
  const [packMode, setPackMode] = useState<'url' | 'paste'>('url');
  const [packName, setPackName] = useState('');
  const [packUrl, setPackUrl] = useState('');
  const [packRaw, setPackRaw] = useState('');
  const [packCategory, setPackCategory] = useState('Custom Pack');
  const [packCountry, setPackCountry] = useState('US');
  const [packMsg, setPackMsg] = useState<{ ok: boolean; text: string } | null>(null);

  const backupsQuery = useQuery({
    queryKey: ['studio-backups'],
    queryFn: api.listBackups,
  });

  const packsQuery = useQuery({
    queryKey: ['logo-packs'],
    queryFn: api.listLogoPacks,
  });

  const createBackupMutation = useMutation({
    mutationFn: api.createBackup,
    onSuccess: (res) => {
      setBackupMsg({
        ok: true,
        text: `Created snapshot ${res.filename} (${res.summary.layouts_count} layout(s), ${res.summary.channels_count} channel(s), ${res.summary.aed_count} AED profile(s), ${res.summary.logo_packs_count} logo pack(s)).`,
      });
      void qc.invalidateQueries({ queryKey: ['studio-backups'] });
    },
    onError: (err) => setBackupMsg({ ok: false, text: err instanceof Error ? err.message : 'Backup failed' }),
  });

  const restoreServerMutation = useMutation({
    mutationFn: (filename: string) => api.restoreBackupFromServer(filename),
    onSuccess: (res) => {
      setBackupMsg({
        ok: true,
        text: `Restored ${res.layouts_restored} layout(s), ${res.channels_restored} channel(s), ${res.aeds_restored} AED profile(s), and ${res.logo_packs_restored} logo pack(s).`,
      });
      void qc.invalidateQueries({ queryKey: ['layouts'] });
      void qc.invalidateQueries({ queryKey: ['logo-packs'] });
    },
    onError: (err) => setBackupMsg({ ok: false, text: err instanceof Error ? err.message : 'Restore failed' }),
  });

  const restoreFileMutation = useMutation({
    mutationFn: (file: File) => api.restoreBackupFromFile(file),
    onSuccess: (res) => {
      setBackupMsg({
        ok: true,
        text: `Restored from uploaded archive: ${res.layouts_restored} layout(s), ${res.channels_restored} channel(s), ${res.aeds_restored} AED(s), ${res.logo_packs_restored} logo pack(s).`,
      });
      void qc.invalidateQueries({ queryKey: ['layouts'] });
      void qc.invalidateQueries({ queryKey: ['logo-packs'] });
    },
    onError: (err) => setBackupMsg({ ok: false, text: err instanceof Error ? err.message : 'Upload restore failed' }),
  });

  const deleteBackupMutation = useMutation({
    mutationFn: (filename: string) => api.deleteBackup(filename),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['studio-backups'] }),
  });

  const importPackMutation = useMutation({
    mutationFn: () =>
      api.importLogoPack({
        name: packName,
        source_url: packMode === 'url' ? packUrl : undefined,
        raw_content: packMode === 'paste' ? packRaw : undefined,
        category: packCategory,
        country: packCountry,
      }),
    onSuccess: (res) => {
      setPackName('');
      setPackUrl('');
      setPackRaw('');
      setPackMsg({
        ok: true,
        text: `Imported "${res.name}" with ${res.logo_count} logo(s). They are now live in Logo Picker & Auto-Match Logos!`,
      });
      void qc.invalidateQueries({ queryKey: ['logo-packs'] });
      void qc.invalidateQueries({ queryKey: ['logo-library'] });
    },
    onError: (err) => setPackMsg({ ok: false, text: err instanceof Error ? err.message : 'Logo pack import failed' }),
  });

  const deletePackMutation = useMutation({
    mutationFn: (id: string) => api.deleteLogoPack(id),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['logo-packs'] });
      void qc.invalidateQueries({ queryKey: ['logo-library'] });
    },
  });

  const handleImportPack = (e: FormEvent) => {
    e.preventDefault();
    setPackMsg(null);
    importPackMutation.mutate();
  };

  const backups = backupsQuery.data?.backups ?? [];
  const packs = packsQuery.data?.packs ?? [];

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-2xl font-bold text-white flex items-center gap-2">
          <Archive className="w-6 h-6 text-indigo-400" />
          Backups &amp; Custom Logo Packs
        </h2>
        <p className="text-sm text-slate-400">
          Create portable gzipped snapshots of your entire StreamForge configuration (layouts, AEDs, custom logo packs) and import third-party logo packs from any URL or JSON list.
        </p>
      </div>

      {/* Section 1: Full Studio Backups & Restore */}
      <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-5 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h3 className="text-base font-semibold text-white flex items-center gap-2">
              <HardDrive className="w-4 h-4 text-emerald-400" />
              Full Studio Snapshots &amp; Restore
            </h3>
            <p className="text-xs text-slate-400">
              Snapshots are stored in <code className="text-slate-300">data/exports/backups/</code> (retains latest 20 archives).
            </p>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={() => createBackupMutation.mutate()}
              disabled={createBackupMutation.isPending}
              className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 px-3.5 py-2 text-xs font-semibold text-white"
            >
              <Plus className="w-4 h-4" />
              {createBackupMutation.isPending ? 'Creating Snapshot...' : 'Create Backup Now'}
            </button>

            <label className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 hover:bg-slate-700 px-3.5 py-2 text-xs font-medium text-slate-200 cursor-pointer">
              <Upload className="w-3.5 h-3.5 text-emerald-400" />
              {restoreFileMutation.isPending ? 'Restoring...' : 'Restore from File (.json / .gz)'}
              <input
                type="file"
                accept=".json,.gz,application/json,application/gzip"
                className="hidden"
                onChange={(e) => {
                  const f = e.target.files?.[0];
                  if (f) restoreFileMutation.mutate(f);
                  e.target.value = '';
                }}
              />
            </label>
          </div>
        </div>

        {backupMsg && (
          <div
            className={`text-xs rounded-lg px-3 py-2 border ${
              backupMsg.ok
                ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-300'
                : 'border-rose-500/30 bg-rose-500/10 text-rose-300'
            }`}
          >
            {backupMsg.text}
          </div>
        )}

        {backups.length === 0 ? (
          <div className="rounded-lg border border-dashed border-slate-800 p-6 text-center text-xs text-slate-500">
            No studio backup snapshots saved yet. Click <strong>Create Backup Now</strong> to save your first gzipped snapshot.
          </div>
        ) : (
          <div className="divide-y divide-slate-800 rounded-lg border border-slate-800 bg-slate-950/60">
            {backups.map((b) => (
              <div
                key={b.filename}
                className="flex flex-wrap items-center justify-between gap-3 px-4 py-2.5 text-xs"
              >
                <div className="min-w-0">
                  <div className="font-mono font-medium text-white truncate">{b.filename}</div>
                  <div className="text-[11px] text-slate-500">
                    {formatBytes(b.size_bytes)} • {new Date(b.created_at).toLocaleString()}
                  </div>
                </div>
                <div className="flex items-center gap-2">
                  <a
                    href={api.downloadBackupUrl(b.filename)}
                    className="inline-flex items-center gap-1 rounded-md bg-slate-800 hover:bg-slate-700 px-2.5 py-1 text-slate-200"
                  >
                    <Download className="w-3.5 h-3.5" />
                    Download
                  </a>
                  <button
                    type="button"
                    onClick={() => restoreServerMutation.mutate(b.filename)}
                    disabled={restoreServerMutation.isPending}
                    className="inline-flex items-center gap-1 rounded-md border border-amber-500/40 bg-amber-500/15 hover:bg-amber-500/25 px-2.5 py-1 text-amber-200"
                  >
                    <RotateCcw className="w-3.5 h-3.5" />
                    Restore
                  </button>
                  <button
                    type="button"
                    onClick={() => deleteBackupMutation.mutate(b.filename)}
                    className="p-1 text-slate-500 hover:text-rose-400"
                    title="Delete snapshot"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      {/* Section 2: Custom Logo Pack URL Importer */}
      <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-5 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h3 className="text-base font-semibold text-white flex items-center gap-2">
              <ImageIcon className="w-4 h-4 text-sky-400" />
              Custom Logo Pack URL Importer
            </h3>
            <p className="text-xs text-slate-400">
              Import custom TV logo collections from any JSON manifest or newline-separated URL list. Imported packs take priority in <strong>Logo Picker</strong> and <strong>Auto-Match Logos</strong>.
            </p>
          </div>

          <div className="flex gap-1.5 text-xs">
            <button
              type="button"
              onClick={() => setPackMode('url')}
              className={`rounded-lg px-3 py-1 font-medium ${
                packMode === 'url' ? 'bg-indigo-600 text-white' : 'bg-slate-800 text-slate-300'
              }`}
            >
              Import from URL
            </button>
            <button
              type="button"
              onClick={() => setPackMode('paste')}
              className={`rounded-lg px-3 py-1 font-medium ${
                packMode === 'paste' ? 'bg-indigo-600 text-white' : 'bg-slate-800 text-slate-300'
              }`}
            >
              Paste JSON / URLs
            </button>
          </div>
        </div>

        <form onSubmit={handleImportPack} className="space-y-3">
          <div className="grid grid-cols-1 md:grid-cols-4 gap-3">
            <input
              type="text"
              required
              value={packName}
              onChange={(e) => setPackName(e.target.value)}
              placeholder="Pack Name (e.g. UK Sports Pack)"
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white focus:border-indigo-500 focus:outline-none"
            />
            <input
              type="text"
              value={packCategory}
              onChange={(e) => setPackCategory(e.target.value)}
              placeholder="Default Category (e.g. Sports)"
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white focus:border-indigo-500 focus:outline-none"
            />
            <input
              type="text"
              value={packCountry}
              onChange={(e) => setPackCountry(e.target.value)}
              placeholder="Country (e.g. US, UK)"
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white focus:border-indigo-500 focus:outline-none"
            />
            <button
              type="submit"
              disabled={importPackMutation.isPending}
              className="inline-flex items-center justify-center gap-1.5 rounded-lg bg-sky-600 hover:bg-sky-500 disabled:opacity-50 px-4 py-2 text-xs font-semibold text-white"
            >
              <Plus className="w-4 h-4" />
              {importPackMutation.isPending ? 'Importing...' : 'Import Logo Pack'}
            </button>
          </div>

          {packMode === 'url' ? (
            <input
              type="url"
              required
              value={packUrl}
              onChange={(e) => setPackUrl(e.target.value)}
              placeholder="https://raw.githubusercontent.com/.../logos.json (JSON array, key-value map, or text URL list)"
              className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white focus:border-indigo-500 focus:outline-none"
            />
          ) : (
            <textarea
              rows={4}
              required
              value={packRaw}
              onChange={(e) => setPackRaw(e.target.value)}
              placeholder={'Paste JSON [{"name":"ESPN","url":"https://..."}] OR lines like:\nESPN,https://cdn.example.com/espn.png\nhttps://cdn.example.com/hbo-east.png'}
              className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs font-mono text-white focus:border-indigo-500 focus:outline-none"
            />
          )}
        </form>

        {packMsg && (
          <div
            className={`text-xs rounded-lg px-3 py-2 border ${
              packMsg.ok
                ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-300'
                : 'border-rose-500/30 bg-rose-500/10 text-rose-300'
            }`}
          >
            {packMsg.text}
          </div>
        )}

        {packs.length === 0 ? (
          <div className="rounded-lg border border-dashed border-slate-800 p-6 text-center text-xs text-slate-500">
            No custom logo packs imported yet. The 59-network built-in logo pack is already active in Logo Picker.
          </div>
        ) : (
          <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
            {packs.map((p) => (
              <div
                key={p.id}
                className="flex items-center justify-between gap-3 rounded-lg border border-slate-800 bg-slate-950/60 px-3.5 py-2.5 text-xs"
              >
                <div className="min-w-0">
                  <div className="font-semibold text-white truncate">{p.name}</div>
                  <div className="text-[11px] text-slate-400">
                    {p.logo_count.toLocaleString()} logos • Imported {new Date(p.last_imported_at).toLocaleDateString()}
                  </div>
                  {p.source_url && (
                    <div className="text-[10px] font-mono text-slate-500 truncate">{p.source_url}</div>
                  )}
                </div>
                <button
                  type="button"
                  onClick={() => deletePackMutation.mutate(p.id)}
                  className="p-1.5 text-slate-500 hover:text-rose-400 shrink-0"
                  title="Delete logo pack"
                >
                  <Trash2 className="w-4 h-4" />
                </button>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
