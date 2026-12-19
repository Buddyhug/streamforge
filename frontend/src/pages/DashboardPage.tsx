import { FormEvent, useState } from 'react';
import { useMutation, useQuery } from '@tanstack/react-query';
import {
  AlertCircle,
  Activity,
  Brain,
  Calendar,
  CheckCircle2,
  Circle,
  Cloud,
  Copy,
  Eye,
  EyeOff,
  KeyRound,
  Layers,
  Radio,
  RefreshCw,
  ServerCog,
  ShieldCheck,
  Tv,
  Users,
} from 'lucide-react';
import { api } from '../api/client';
import type { UserInfo } from '../types/api';
import { TVSetupCard } from '../components/TVSetupCard';

interface DashboardPageProps {
  user: UserInfo;
  onUserUpdated: (u: UserInfo) => void;
  onNavigate: (tab: 'layouts' | 'guide' | 'sources' | 'epg' | 'ai' | 'aed' | 'cloud' | 'users') => void;
}

export function DashboardPage({ user, onUserUpdated, onNavigate }: DashboardPageProps) {
  const [currentPassword, setCurrentPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [pwFeedback, setPwFeedback] = useState<{ ok: boolean; text: string } | null>(null);
  const [xcFeedback, setXcFeedback] = useState<string | null>(null);
  const [showXCPass, setShowXCPass] = useState(false);
  const [copiedKey, setCopiedKey] = useState<string | null>(null);

  const dashboardQuery = useQuery({
    queryKey: ['dashboard'],
    queryFn: api.getDashboard,
    refetchInterval: 5000,
  });

  const readinessQuery = useQuery({
    queryKey: ['readiness'],
    queryFn: api.getReadiness,
    refetchInterval: 15000,
    retry: 1,
  });

  const changePwMutation = useMutation({
    mutationFn: () => api.changePassword(currentPassword, newPassword),
    onSuccess: (res) => {
      setPwFeedback({ ok: true, text: res.message });
      setCurrentPassword('');
      setNewPassword('');
      setConfirmPassword('');
    },
    onError: (err) => {
      setPwFeedback({ ok: false, text: err instanceof Error ? err.message : 'Failed to update password' });
    },
  });

  const rotateXCMutation = useMutation({
    mutationFn: api.rotateXCPassword,
    onSuccess: (res) => {
      onUserUpdated({ ...user, xc_password: res.xc_password });
      setShowXCPass(true);
      setXcFeedback(res.message);
    },
    onError: (err) => {
      setXcFeedback(err instanceof Error ? err.message : 'Failed to rotate XC password');
    },
  });

  const handlePasswordSubmit = (e: FormEvent) => {
    e.preventDefault();
    setPwFeedback(null);
    if (newPassword.length < 8) {
      setPwFeedback({ ok: false, text: 'New password must be at least 8 characters.' });
      return;
    }
    if (newPassword !== confirmPassword) {
      setPwFeedback({ ok: false, text: 'New password and confirmation do not match.' });
      return;
    }
    changePwMutation.mutate();
  };

  const copyText = (key: string, value: string) => {
    navigator.clipboard.writeText(value).catch(() => {});
    setCopiedKey(key);
    window.setTimeout(() => setCopiedKey(null), 1500);
  };

  const d = dashboardQuery.data;
  const m = d?.metrics;
  const epgCoveragePct =
    m && m.layout_channels > 0 ? Math.round((m.mapped_channels / m.layout_channels) * 100) : 0;
  const readinessFallback = readinessQuery.isError ? 'unavailable' : 'checking';
  const readinessSummary = readinessQuery.isPending
    ? 'Checking database and Redis dependencies…'
    : readinessQuery.isError
      ? 'The readiness probe could not be reached.'
      : readinessQuery.data?.status === 'ready'
        ? 'Database and Redis are accepting work.'
        : 'One or more dependencies need attention.';
  const readinessDependencies = [
    ['Database', readinessQuery.data?.dependencies.database ?? readinessFallback],
    ['Redis', readinessQuery.data?.dependencies.redis ?? readinessFallback],
  ] as const;

  const xcBaseUrl = window.location.origin;

  const checklist = [
    {
      done: (m?.sources ?? 0) > 0,
      label: 'Connect your IPTV provider (M3U URL or Xtream Codes)',
      action: () => onNavigate('sources'),
      cta: 'Sources',
    },
    {
      done: (m?.layouts ?? 0) > 0 && (m?.layout_channels ?? 0) > 0,
      label: 'Curate a custom layout & run Stream Health Check',
      action: () => onNavigate('layouts'),
      cta: 'Editor',
    },
    {
      done: (m?.epg_sources ?? 0) > 0 && epgCoveragePct > 0,
      label: 'Map XMLTV / Curated EPG & preview your TV Guide grid',
      action: () => onNavigate('guide'),
      cta: 'TV Guide',
    },
    {
      done: Boolean(d?.ai_settings?.has_api_key || d?.ai_settings?.provider === 'ollama'),
      label: 'Configure AI EPG Studio (Gemini, OpenAI, or local Ollama)',
      action: () => onNavigate('ai'),
      cta: 'AI EPG',
    },
    {
      done: (m?.cloud_sync_targets ?? 0) > 0,
      label: 'Enable automated Dropbox / Google Drive cloud publishing',
      action: () => onNavigate('cloud'),
      cta: 'Cloud Sync',
    },
  ];

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-bold text-white flex items-center gap-2">
            <Activity className="w-5 h-5 text-indigo-400" />
            Live Operations Dashboard
          </h1>
          <p className="text-xs text-slate-400 mt-0.5">
            Real-time overview of streams, EPG coverage, active Xtream Codes connections, automated jobs, and account security.
          </p>
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => onNavigate('guide')}
            className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3 py-1.5 text-xs font-semibold text-white"
          >
            <Tv className="w-3.5 h-3.5" />
            Open TV Guide
          </button>
          <button
            type="button"
            onClick={() => {
              void dashboardQuery.refetch();
              void readinessQuery.refetch();
            }}
            className="inline-flex items-center gap-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 px-3 py-1.5 text-xs text-slate-200"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${dashboardQuery.isFetching ? 'animate-spin' : ''}`} />
            Refresh
          </button>
        </div>
      </div>

      {dashboardQuery.isError && (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-rose-500/25 bg-rose-500/[0.06] px-4 py-3" role="alert">
          <div className="flex items-start gap-2.5">
            <AlertCircle className="mt-0.5 h-4 w-4 shrink-0 text-rose-300" />
            <div>
              <p className="text-sm font-semibold text-rose-200">Live dashboard data is unavailable</p>
              <p className="mt-0.5 text-xs text-rose-300/80">The workspace is still open, but these metrics may be stale until the API responds again.</p>
            </div>
          </div>
          <button
            type="button"
            onClick={() => void dashboardQuery.refetch()}
            className="rounded-lg border border-rose-400/30 bg-rose-400/10 px-3 py-1.5 text-xs font-semibold text-rose-200 hover:bg-rose-400/20"
          >
            Retry dashboard
          </button>
        </div>
      )}

      {/* KPI Metric Cards */}
      <div className="grid grid-cols-2 lg:grid-cols-6 gap-3">
        <div className="metric-card">
          <div className="flex items-center justify-between text-slate-400 text-[11px] font-medium">
            <span>Active Streams</span>
            <Radio className="w-3.5 h-3.5 text-indigo-400" />
          </div>
          <div className="mt-2 text-2xl font-bold text-white">{m?.active_channels ?? 0}</div>
          <div className="mt-1 text-[11px] text-slate-400">{m?.sources ?? 0} sources</div>
        </div>

        <div className="metric-card">
          <div className="flex items-center justify-between text-slate-400 text-[11px] font-medium">
            <span>Stream Health</span>
            <ShieldCheck className="w-3.5 h-3.5 text-emerald-400" />
          </div>
          <div className="mt-2 flex items-baseline gap-2">
            <span className="text-2xl font-bold text-emerald-400">{m?.online_channels ?? 0}</span>
            <span className="text-xs text-rose-400">{m?.offline_channels ?? 0} dead</span>
          </div>
          <div className="mt-1 text-[11px] text-slate-400">{m?.degraded_channels ?? 0} degraded</div>
        </div>

        <div className="metric-card">
          <div className="flex items-center justify-between text-slate-400 text-[11px] font-medium">
            <span>EPG Coverage</span>
            <Calendar className="w-3.5 h-3.5 text-sky-400" />
          </div>
          <div className="mt-2 text-2xl font-bold text-white">{epgCoveragePct}%</div>
          <div className="mt-1 text-[11px] text-slate-400">
            {m?.mapped_channels ?? 0} / {m?.layout_channels ?? 0} mapped
          </div>
        </div>

        <div className="metric-card">
          <div className="flex items-center justify-between text-slate-400 text-[11px] font-medium">
            <span>Live Guide Items</span>
            <Brain className="w-3.5 h-3.5 text-violet-400" />
          </div>
          <div className="mt-2 text-2xl font-bold text-white">
            {(m?.upcoming_programmes ?? 0).toLocaleString()}
          </div>
          <div className="mt-1 text-[11px] text-slate-400">{m?.epg_sources ?? 0} EPG feeds</div>
        </div>

        <div className="metric-card">
          <div className="flex items-center justify-between text-slate-400 text-[11px] font-medium">
            <span>Active XC Streams</span>
            <Activity className="w-3.5 h-3.5 text-rose-400" />
          </div>
          <div className="mt-2 text-2xl font-bold text-white">{m?.active_xc_connections ?? 0}</div>
          <div className="mt-1 text-[11px] text-slate-400">Live proxied players</div>
        </div>

        <div className="metric-card">
          <div className="flex items-center justify-between text-slate-400 text-[11px] font-medium">
            <span>Layouts &amp; Users</span>
            <Users className="w-3.5 h-3.5 text-amber-400" />
          </div>
          <div className="mt-2 text-2xl font-bold text-white">{m?.layouts ?? 0}</div>
          <div className="mt-1 text-[11px] text-slate-400">{m?.active_users ?? 0} active users</div>
        </div>
      </div>

      <div
        className={`rounded-xl border p-4 ${
          readinessQuery.data?.status === 'ready'
            ? 'border-emerald-500/25 bg-emerald-500/[0.06]'
            : 'border-amber-500/25 bg-amber-500/[0.06]'
        }`}
        aria-live="polite"
      >
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="flex items-start gap-3">
            <div className="rounded-lg bg-slate-950/40 p-2">
              <ServerCog
                className={`h-5 w-5 ${
                  readinessQuery.data?.status === 'ready' ? 'text-emerald-300' : 'text-amber-300'
                }`}
              />
            </div>
            <div>
              <h2 className="text-sm font-semibold text-white">System readiness</h2>
              <p className="mt-0.5 text-xs text-slate-300">{readinessSummary}</p>
            </div>
          </div>
          <span
            className={`rounded-full border px-2.5 py-1 text-[11px] font-semibold uppercase tracking-wide ${
              readinessQuery.data?.status === 'ready'
                ? 'border-emerald-400/30 bg-emerald-400/10 text-emerald-300'
                : 'border-amber-400/30 bg-amber-400/10 text-amber-300'
            }`}
          >
            {readinessQuery.isPending ? 'Checking' : readinessQuery.data?.status === 'ready' ? 'Ready' : 'Attention'}
          </span>
        </div>
        <div className="mt-3 grid grid-cols-2 gap-2 sm:max-w-md">
          {readinessDependencies.map(([label, status]) => (
            <div key={label} className="rounded-lg border border-slate-800/80 bg-slate-950/45 px-3 py-2">
              <div className="text-[10px] uppercase tracking-wide text-slate-500">{label}</div>
              <div className={`mt-0.5 text-xs font-semibold ${status === 'ok' ? 'text-emerald-300' : 'text-amber-300'}`}>
                {status === 'ok' ? 'Operational' : status === 'not_configured' ? 'Not configured' : status}
              </div>
            </div>
          ))}
        </div>
      </div>

      {/* Middle Row: Live Connections + Recent Background Jobs */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-3">
          <div className="flex items-center justify-between">
            <h2 className="text-sm font-semibold text-white flex items-center gap-2">
              <Radio className="w-4 h-4 text-rose-400" />
              Active Xtream Codes Connections
            </h2>
            <span className="text-[11px] text-slate-500">Auto-refreshes every 5s</span>
          </div>

          {(d?.active_connections?.length ?? 0) === 0 ? (
            <div className="rounded-lg border border-dashed border-slate-800 p-6 text-center text-xs text-slate-500">
              No active proxied XC playback connections right now. (Users in 302 Redirect mode connect directly to the provider.)
            </div>
          ) : (
            <div className="space-y-2">
              {d?.active_connections.map((c) => (
                <div
                  key={c.user_id}
                  className="flex items-center justify-between rounded-lg border border-slate-800 bg-slate-950/70 px-3 py-2 text-xs"
                >
                  <div>
                    <div className="font-medium text-white">{c.username}</div>
                    <div className="text-[11px] text-slate-500 font-mono">XC: {c.xc_username}</div>
                  </div>
                  <span className="rounded-full bg-emerald-500/15 border border-emerald-500/30 px-2.5 py-0.5 text-xs font-semibold text-emerald-300">
                    {c.active_connections} / {c.max_connections} active
                  </span>
                </div>
              ))}
            </div>
          )}
        </div>

        <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-3">
          <div className="flex items-center justify-between">
            <h2 className="text-sm font-semibold text-white flex items-center gap-2">
              <Cloud className="w-4 h-4 text-indigo-400" />
              Recent Automated Sync Jobs
            </h2>
            <button
              type="button"
              onClick={() => onNavigate('cloud')}
              className="text-[11px] text-indigo-400 hover:text-indigo-300"
            >
              View all →
            </button>
          </div>

          {(d?.recent_jobs?.length ?? 0) === 0 ? (
            <div className="rounded-lg border border-dashed border-slate-800 p-6 text-center text-xs text-slate-500">
              No background sync jobs recorded yet. Sources, EPGs, AEDs, and Cloud Sync targets run automatically on schedule.
            </div>
          ) : (
            <div className="space-y-1.5 max-h-56 overflow-y-auto pr-1">
              {d?.recent_jobs.map((job) => (
                <div
                  key={job.id}
                  className="flex items-center justify-between rounded-lg border border-slate-800/80 bg-slate-950/70 px-3 py-2 text-xs"
                >
                  <div className="flex items-center gap-2 min-w-0">
                    <span
                      className={`h-2 w-2 rounded-full shrink-0 ${
                        job.status === 'completed'
                          ? 'bg-emerald-400'
                          : job.status === 'failed'
                            ? 'bg-rose-500'
                            : 'bg-amber-400 animate-pulse'
                      }`}
                    />
                    <span className="font-mono text-slate-200">{job.job_type}</span>
                    {job.error_message && (
                      <span className="truncate text-[11px] text-rose-400">{job.error_message}</span>
                    )}
                  </div>
                  <span className="text-[11px] text-slate-500 shrink-0">
                    {new Date(job.created_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}
                  </span>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>

      {/* Bottom Row: Account Security & XC Credentials + Setup Checklist */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-4">
          <h2 className="text-sm font-semibold text-white flex items-center gap-2">
            <KeyRound className="w-4 h-4 text-amber-400" />
            Account Security &amp; Your IPTV Player Credentials
          </h2>

          {/* XC Credentials Box */}
          <div className="rounded-lg border border-slate-800 bg-slate-950/80 p-3 space-y-2 text-xs">
            <div className="flex items-center justify-between">
              <span className="font-semibold text-slate-200">Xtream Codes Server Login</span>
              <button
                type="button"
                onClick={() => rotateXCMutation.mutate()}
                disabled={rotateXCMutation.isPending}
                className="inline-flex items-center gap-1 rounded bg-amber-500/15 border border-amber-500/30 hover:bg-amber-500/25 px-2 py-0.5 text-[11px] font-medium text-amber-300"
              >
                <RefreshCw className={`w-3 h-3 ${rotateXCMutation.isPending ? 'animate-spin' : ''}`} />
                Rotate XC Password
              </button>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
              <div className="rounded bg-slate-900 px-2.5 py-1.5 border border-slate-800">
                <div className="text-[10px] text-slate-500">Server URL</div>
                <div className="flex items-center justify-between gap-1 font-mono text-[11px] text-slate-200 truncate">
                  <span className="truncate">{xcBaseUrl}</span>
                  <button
                    type="button"
                    onClick={() => copyText('url', xcBaseUrl)}
                    className="text-slate-400 hover:text-white shrink-0"
                  >
                    <Copy className="w-3 h-3" />
                  </button>
                </div>
              </div>

              <div className="rounded bg-slate-900 px-2.5 py-1.5 border border-slate-800">
                <div className="text-[10px] text-slate-500">XC Username</div>
                <div className="flex items-center justify-between gap-1 font-mono text-[11px] text-slate-200">
                  <span className="truncate">{user.xc_username || user.username}</span>
                  <button
                    type="button"
                    onClick={() => copyText('user', user.xc_username || user.username)}
                    className="text-slate-400 hover:text-white shrink-0"
                  >
                    <Copy className="w-3 h-3" />
                  </button>
                </div>
              </div>

              <div className="rounded bg-slate-900 px-2.5 py-1.5 border border-slate-800">
                <div className="text-[10px] text-slate-500">XC Password</div>
                <div className="flex items-center justify-between gap-1 font-mono text-[11px] text-slate-200">
                  <span className="truncate">
                    {user.xc_password
                      ? showXCPass
                        ? user.xc_password
                        : '••••••••••••••••'
                      : 'Rotate to reveal'}
                  </span>
                  <div className="flex items-center gap-1 shrink-0">
                    {user.xc_password && (
                      <>
                        <button
                          type="button"
                          onClick={() => setShowXCPass((v) => !v)}
                          className="text-slate-400 hover:text-white"
                        >
                          {showXCPass ? <EyeOff className="w-3 h-3" /> : <Eye className="w-3 h-3" />}
                        </button>
                        <button
                          type="button"
                          onClick={() => copyText('pass', user.xc_password ?? '')}
                          className="text-slate-400 hover:text-white"
                        >
                          <Copy className="w-3 h-3" />
                        </button>
                      </>
                    )}
                  </div>
                </div>
              </div>
            </div>

            {copiedKey && <div className="text-[11px] text-emerald-400">Copied to clipboard!</div>}
            {xcFeedback && <div className="text-[11px] text-amber-300">{xcFeedback}</div>}
          </div>

          {/* Change Web Login Password Form */}
          <form onSubmit={handlePasswordSubmit} className="space-y-2.5">
            <div className="text-xs font-semibold text-slate-200">Change Web Studio Password</div>
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
              <input
                type="password"
                required
                value={currentPassword}
                onChange={(e) => setCurrentPassword(e.target.value)}
                placeholder="Current password"
                className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white focus:border-indigo-500 focus:outline-none"
              />
              <input
                type="password"
                required
                minLength={8}
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
                placeholder="New password (8+)"
                className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white focus:border-indigo-500 focus:outline-none"
              />
              <input
                type="password"
                required
                minLength={8}
                value={confirmPassword}
                onChange={(e) => setConfirmPassword(e.target.value)}
                placeholder="Confirm new password"
                className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white focus:border-indigo-500 focus:outline-none"
              />
            </div>

            {pwFeedback && (
              <div
                className={`text-xs rounded-lg px-3 py-1.5 border ${
                  pwFeedback.ok
                    ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-300'
                    : 'border-rose-500/30 bg-rose-500/10 text-rose-300'
                }`}
              >
                {pwFeedback.text}
              </div>
            )}

            <button
              type="submit"
              disabled={changePwMutation.isPending}
              className="rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 px-3.5 py-1.5 text-xs font-semibold text-white"
            >
              {changePwMutation.isPending ? 'Updating...' : 'Update Password'}
            </button>
          </form>
        </div>

        {/* 24/7 Setup & Launch Checklist */}
        <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-3">
          <h2 className="text-sm font-semibold text-white flex items-center gap-2">
            <Layers className="w-4 h-4 text-emerald-400" />
            24/7 Production Readiness Checklist
          </h2>
          <div className="space-y-2">
            {checklist.map((item) => (
              <div
                key={item.label}
                className="flex items-center justify-between gap-3 rounded-lg border border-slate-800/80 bg-slate-950/60 px-3 py-2.5 text-xs"
              >
                <div className="flex items-center gap-2.5 min-w-0">
                  {item.done ? (
                    <CheckCircle2 className="w-4 h-4 text-emerald-400 shrink-0" />
                  ) : (
                    <Circle className="w-4 h-4 text-slate-600 shrink-0" />
                  )}
                  <span className={item.done ? 'text-slate-300' : 'text-white'}>{item.label}</span>
                </div>
                <button
                  type="button"
                  onClick={item.action}
                  className="shrink-0 rounded-md bg-slate-800 hover:bg-slate-700 px-2.5 py-1 text-[11px] font-medium text-indigo-300"
                >
                  {item.cta} →
                </button>
              </div>
            ))}
          </div>
          <p className="text-[11px] text-slate-500 leading-relaxed">
            Going live on a domain? Point DNS to your server, set <code className="text-slate-300">DOMAIN</code> in{' '}
            <code className="text-slate-300">.env</code>, and launch <code className="text-slate-300">docker-compose.prod.yml</code> for automatic HTTPS via Caddy.
          </p>
        </div>
      </div>

      {/* Easy TV Setup, QR Codes, Live LAN/Remote Address & Shared-Tuner Telemetry */}
      <TVSetupCard isAdmin={user.role === 'admin'} />
    </div>
  );
}
