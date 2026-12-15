import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Cloud, ExternalLink, Play, RefreshCw, Trash2, Activity } from 'lucide-react';
import { api } from '../api/client';

export function CloudSyncPage() {
  const qc = useQueryClient();
  const [provider, setProvider] = useState<'dropbox' | 'google_drive'>('dropbox');
  const [layoutId, setLayoutId] = useState('');
  const [userId, setUserId] = useState('');
  const [folderPath, setFolderPath] = useState('/StreamForge');
  const [m3uFilename, setM3uFilename] = useState('playlist.m3u8');
  const [epgFilename, setEpgFilename] = useState('guide.xml.gz');
  const [cronSchedule, setCronSchedule] = useState('0 4 * * *');
  const [feedback, setFeedback] = useState<string | null>(null);

  const layoutsQuery = useQuery({ queryKey: ['layouts'], queryFn: api.listLayouts });
  const usersQuery = useQuery({ queryKey: ['users'], queryFn: api.listUsers });
  const targetsQuery = useQuery({ queryKey: ['cloud-targets'], queryFn: api.listCloudTargets });
  const jobsQuery = useQuery({
    queryKey: ['sync-jobs'],
    queryFn: () => api.listJobs(30),
    refetchInterval: 5000,
  });

  const oauthStartMutation = useMutation({
    mutationFn: () =>
      api.startCloudOAuth(provider, {
        layout_id: layoutId,
        user_id: userId || undefined,
        remote_folder_path: folderPath,
        m3u_filename: m3uFilename,
        epg_filename: epgFilename,
        cron_schedule: cronSchedule,
      }),
    onSuccess: (res) => {
      window.open(res.auth_url, '_blank', 'noopener,noreferrer');
      setFeedback('Opened OAuth2 authorization window. Refresh targets once authorized.');
    },
    onError: (err) => setFeedback(err instanceof Error ? err.message : 'OAuth start failed'),
  });

  const runTargetMutation = useMutation({
    mutationFn: (id: string) => api.runCloudTarget(id, true),
    onSuccess: (res) => {
      setFeedback(`Queued cloud push job (${res.job_id ?? res.status}).`);
      void qc.invalidateQueries({ queryKey: ['sync-jobs'] });
      void qc.invalidateQueries({ queryKey: ['cloud-targets'] });
    },
    onError: (err) => setFeedback(err instanceof Error ? err.message : 'Cloud push failed'),
  });

  const deleteTargetMutation = useMutation({
    mutationFn: (id: string) => api.deleteCloudTarget(id),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['cloud-targets'] }),
  });

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
        <div className="mb-1 text-[10px] font-semibold uppercase tracking-[.16em] text-indigo-300">Operate / Publishing</div>
        <h2 className="text-2xl font-bold tracking-tight text-white">Scheduled Cloud Sync &amp; Background Jobs</h2>
        <p className="text-sm text-slate-400">
          Automatically build and overwrite trimmed M3U8 &amp; XMLTV files in Dropbox or Google Drive on a cron schedule while preserving static download URLs.
        </p>
        </div>
        <div className="rounded-full border border-sky-400/15 bg-sky-400/[.06] px-3 py-1.5 text-xs text-sky-300">Automated publishing</div>
      </div>

      {/* Connect OAuth2 Target */}
      <div className="app-panel p-4 space-y-3">
        <div className="flex items-center justify-between">
          <h3 className="text-sm font-semibold text-white flex items-center gap-2">
            <Cloud className="w-4 h-4 text-sky-400" />
            Connect Cloud Sync Target
          </h3>
          <div className="flex gap-1.5">
            {(
              [
                ['dropbox', 'Dropbox'],
                ['google_drive', 'Google Drive'],
              ] as const
            ).map(([val, label]) => (
              <button
                key={val}
                type="button"
                onClick={() => setProvider(val)}
                className={`px-3 py-1 rounded-lg text-xs font-medium ${
                  provider === val ? 'bg-indigo-600 text-white' : 'bg-slate-800 text-slate-300'
                }`}
              >
                {label}
              </button>
            ))}
          </div>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-3 lg:grid-cols-6 gap-2.5 text-xs">
          <select
            value={layoutId}
            onChange={(e) => setLayoutId(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
          >
            <option value="">Select Layout...</option>
            {(layoutsQuery.data?.layouts ?? []).map((l) => (
              <option key={l.id} value={l.id}>
                {l.name}
              </option>
            ))}
          </select>

          <select
            value={userId}
            onChange={(e) => setUserId(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
          >
            <option value="">Shared Credentials</option>
            {(usersQuery.data?.users ?? []).map((u) => (
              <option key={u.id} value={u.id}>
                User: {u.username}
              </option>
            ))}
          </select>

          <input
            type="text"
            value={folderPath}
            onChange={(e) => setFolderPath(e.target.value)}
            placeholder={provider === 'dropbox' ? '/StreamForge' : 'Drive Folder ID (optional)'}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
          />

          <input
            type="text"
            value={m3uFilename}
            onChange={(e) => setM3uFilename(e.target.value)}
            placeholder="playlist.m3u8"
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 font-mono text-white"
          />

          <input
            type="text"
            value={cronSchedule}
            onChange={(e) => setCronSchedule(e.target.value)}
            placeholder="0 4 * * *"
            title="Standard 5-field cron schedule (UTC)"
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 font-mono text-white"
          />

          <button
            type="button"
            disabled={!layoutId || oauthStartMutation.isPending}
            onClick={() => oauthStartMutation.mutate()}
            className="inline-flex items-center justify-center gap-1.5 rounded-lg bg-sky-600 hover:bg-sky-500 disabled:opacity-40 px-3 py-2 font-semibold text-white"
          >
            <ExternalLink className="w-3.5 h-3.5" />
            Authorize {provider === 'dropbox' ? 'Dropbox' : 'Drive'}
          </button>
        </div>

        <div className="flex items-center gap-2 text-[11px] text-slate-400">
          <span>EPG filename:</span>
          <input
            type="text"
            value={epgFilename}
            onChange={(e) => setEpgFilename(e.target.value)}
            className="rounded border border-slate-800 bg-slate-950 px-2 py-0.5 font-mono text-slate-200 w-36"
          />
          <span>Set `DROPBOX_CLIENT_ID` / `GOOGLE_CLIENT_ID` in `.env` to enable live OAuth2.</span>
        </div>

        {feedback && (
          <p className="text-xs text-indigo-300 bg-indigo-500/10 border border-indigo-500/30 rounded-lg px-3 py-2">
            {feedback}
          </p>
        )}
      </div>

      {/* Active Cloud Targets */}
      <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
        {(targetsQuery.data?.targets ?? []).map((t) => (
          <div key={t.id} className="rounded-xl border border-slate-800 bg-slate-900/60 p-4 space-y-3 text-xs">
            <div className="flex items-start justify-between">
              <div>
                <div className="font-semibold text-white text-sm">
                  {t.layout_name} {t.username ? `(${t.username})` : ''}
                </div>
                <div className="text-slate-400 mt-0.5">
                  {t.provider === 'dropbox' ? 'Dropbox' : 'Google Drive'} · Folder:{' '}
                  <span className="font-mono">{t.remote_folder_path}</span> · Cron:{' '}
                  <span className="font-mono text-indigo-300">{t.cron_schedule}</span>
                </div>
              </div>
              <button
                type="button"
                onClick={() => deleteTargetMutation.mutate(t.id)}
                className="text-slate-500 hover:text-rose-400"
              >
                <Trash2 className="w-4 h-4" />
              </button>
            </div>

            {t.m3u_public_url && (
              <div className="rounded bg-slate-950 p-2 font-mono text-[11px] text-emerald-300 truncate">
                M3U: {t.m3u_public_url}
              </div>
            )}
            {t.epg_public_url && (
              <div className="rounded bg-slate-950 p-2 font-mono text-[11px] text-amber-300 truncate">
                EPG: {t.epg_public_url}
              </div>
            )}
            {t.last_sync_error && <div className="text-rose-400">Error: {t.last_sync_error}</div>}

            <div className="flex items-center justify-between pt-1">
              <span className="text-slate-500">
                Status: {t.last_sync_status ?? 'never run'}
              </span>
              <button
                type="button"
                onClick={() => runTargetMutation.mutate(t.id)}
                disabled={runTargetMutation.isPending}
                className="inline-flex items-center gap-1.5 rounded-lg bg-slate-800 hover:bg-indigo-600 px-3 py-1.5 font-medium text-white"
              >
                <Play className="w-3.5 h-3.5" />
                Run Sync Now
              </button>
            </div>
          </div>
        ))}
      </div>

      {/* Sync Jobs Audit History */}
      <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-4 space-y-3">
        <div className="flex items-center justify-between">
          <h3 className="text-sm font-semibold text-white flex items-center gap-2">
            <Activity className="w-4 h-4 text-emerald-400" />
            Background Job Audit History
          </h3>
          <button
            type="button"
            onClick={() => void qc.invalidateQueries({ queryKey: ['sync-jobs'] })}
            className="inline-flex items-center gap-1 text-xs text-slate-400 hover:text-white"
          >
            <RefreshCw className="w-3.5 h-3.5" />
            Refresh
          </button>
        </div>

        <div className="overflow-auto rounded-lg border border-slate-800 bg-slate-950">
          <table className="w-full text-left text-xs">
            <thead className="bg-slate-900/80 text-[11px] uppercase text-slate-400">
              <tr>
                <th className="px-3 py-2">Type</th>
                <th className="px-3 py-2">Status</th>
                <th className="px-3 py-2">Created</th>
                <th className="px-3 py-2">Details / Stats</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-900">
              {(jobsQuery.data?.jobs ?? []).map((j) => (
                <tr key={j.id}>
                  <td className="px-3 py-2 font-mono text-indigo-300">{j.job_type}</td>
                  <td className="px-3 py-2">
                    <span
                      className={`px-2 py-0.5 rounded text-[10px] font-semibold uppercase ${
                        j.status === 'completed'
                          ? 'bg-emerald-500/15 text-emerald-300'
                          : j.status === 'failed'
                            ? 'bg-rose-500/15 text-rose-300'
                            : 'bg-amber-500/15 text-amber-300'
                      }`}
                    >
                      {j.status}
                    </span>
                  </td>
                  <td className="px-3 py-2 text-slate-400">
                    {new Date(j.created_at).toLocaleString()}
                  </td>
                  <td className="px-3 py-2 font-mono text-[11px] text-slate-300 max-w-md truncate">
                    {j.error_message || JSON.stringify(j.stats)}
                  </td>
                </tr>
              ))}
              {(jobsQuery.data?.jobs ?? []).length === 0 && (
                <tr>
                  <td colSpan={4} className="px-3 py-6 text-center text-slate-500">
                    No background jobs logged yet.
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
