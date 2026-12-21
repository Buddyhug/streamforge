import { Component, lazy, Suspense, useEffect, useState, type ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import {
  Activity,
  Archive,
  Bell,
  Brain,
  Calendar,
  Cloud,
  Film,
  LayoutGrid,
  Layers,
  LogOut,
  Menu,
  PlayCircle,
  Radio,
  Send,
  Subtitles,
  Trophy,
  Tv,
  Users,
  X,
} from 'lucide-react';
import { api, getStoredToken, setStoredToken } from './api/client';
import type { UserInfo } from './types/api';
import { LoginPage } from './pages/LoginPage';

const CHUNK_RELOAD_KEY = 'streamforge_chunk_reload_attempted';

function isDynamicImportFailure(error: unknown): boolean {
  const message = error instanceof Error ? error.message : String(error);
  return /dynamically imported module|loading chunk|failed to fetch/i.test(message);
}

function hasChunkReloadAttempted(): boolean {
  try {
    return Boolean(sessionStorage.getItem(CHUNK_RELOAD_KEY));
  } catch {
    return false;
  }
}

function markChunkReloadAttempted(): void {
  try {
    sessionStorage.setItem(CHUNK_RELOAD_KEY, '1');
  } catch {
    // A restricted browser storage policy should not prevent the error screen.
  }
}

function clearChunkReloadAttempt(): void {
  try {
    sessionStorage.removeItem(CHUNK_RELOAD_KEY);
  } catch {
    // A restricted browser storage policy should not affect normal loading.
  }
}

type LazyRouteLoader = Parameters<typeof lazy>[0];

function lazyRoute(loader: LazyRouteLoader) {
  return lazy(async () => {
    try {
      const module = await loader();
      clearChunkReloadAttempt();
      return module;
    } catch (error) {
      if (isDynamicImportFailure(error) && !hasChunkReloadAttempted()) {
        markChunkReloadAttempted();
        window.location.reload();
      }
      throw error;
    }
  });
}

const DashboardPage = lazyRoute(() => import('./pages/DashboardPage').then((m) => ({ default: m.DashboardPage })));
const SourcesPage = lazyRoute(() => import('./pages/SourcesPage').then((m) => ({ default: m.SourcesPage })));
const EPGPage = lazyRoute(() => import('./pages/EPGPage').then((m) => ({ default: m.EPGPage })));
const LayoutsPage = lazyRoute(() => import('./pages/LayoutsPage').then((m) => ({ default: m.LayoutsPage })));
const GuidePage = lazyRoute(() => import('./pages/GuidePage').then((m) => ({ default: m.GuidePage })));
const UsersPage = lazyRoute(() => import('./pages/UsersPage').then((m) => ({ default: m.UsersPage })));
const CloudSyncPage = lazyRoute(() => import('./pages/CloudSyncPage').then((m) => ({ default: m.CloudSyncPage })));
const AlertsPage = lazyRoute(() => import('./pages/AlertsPage').then((m) => ({ default: m.AlertsPage })));
const SundayRoomPage = lazyRoute(() => import('./pages/SundayRoomPage').then((m) => ({ default: m.SundayRoomPage })));
const SettingsBackupsPage = lazyRoute(() => import('./pages/SettingsBackupsPage').then((m) => ({ default: m.SettingsBackupsPage })));
const SubtitlesPage = lazyRoute(() => import('./pages/SubtitlesPage').then((m) => ({ default: m.SubtitlesPage })));
const MetadataPage = lazyRoute(() => import('./pages/MetadataPage').then((m) => ({ default: m.MetadataPage })));
const WatchPortalPage = lazyRoute(() => import('./pages/WatchPortalPage').then((m) => ({ default: m.WatchPortalPage })));
const AEDPage = lazyRoute(() => import('./pages/AEDPage').then((m) => ({ default: m.AEDPage })));
const AIEPGPage = lazyRoute(() => import('./pages/AIEPGPage').then((m) => ({ default: m.AIEPGPage })));

class WorkspaceErrorBoundary extends Component<{ children: ReactNode }, { error: Error | null }> {
  state: { error: Error | null } = { error: null };

  static getDerivedStateFromError(error: Error): { error: Error } {
    return { error };
  }

  render() {
    if (this.state.error) {
      return (
        <div className="flex min-h-64 items-center justify-center p-8">
          <div className="max-w-md rounded-2xl border border-amber-400/20 bg-amber-400/[.06] p-6 text-center">
            <div className="text-sm font-semibold text-amber-200">Workspace could not load</div>
            <p className="mt-2 text-sm leading-6 text-slate-400">
              If this happened just after an update, reload StreamForge to pick up the latest workspace files and try again.
            </p>
            <button
              type="button"
              onClick={() => window.location.reload()}
              className="mt-5 rounded-lg bg-indigo-500 px-4 py-2 text-sm font-semibold text-white transition hover:bg-indigo-400"
            >
              Reload workspace
            </button>
          </div>
        </div>
      );
    }
    return this.props.children;
  }
}

type Tab = 'dashboard' | 'watch' | 'layouts' | 'guide' | 'sources' | 'epg' | 'metadata' | 'subtitles' | 'ai' | 'aed' | 'cloud' | 'alerts' | 'sundayroom' | 'backups' | 'users';

const TAB_IDS: ReadonlySet<string> = new Set<Tab>([
  'dashboard',
  'watch',
  'layouts',
  'guide',
  'sources',
  'epg',
  'metadata',
  'subtitles',
  'ai',
  'aed',
  'cloud',
  'alerts',
  'sundayroom',
  'backups',
  'users',
]);

function tabFromHash(hash: string): Tab {
  const candidate = hash.replace(/^#/, '');
  return TAB_IDS.has(candidate) ? (candidate as Tab) : 'dashboard';
}

export function App() {
  const [user, setUser] = useState<UserInfo | null>(null);
  const [checkingAuth, setCheckingAuth] = useState(true);
  const [tab, setTab] = useState<Tab>(() => tabFromHash(window.location.hash));
  const [cinemaMode, setCinemaMode] = useState(false);
  const [sidebarOpen, setSidebarOpen] = useState(false);

  useEffect(() => {
    const token = getStoredToken();
    if (!token) {
      setCheckingAuth(false);
      return;
    }
    api
      .me()
      .then((u) => setUser(u))
      .catch(() => setStoredToken(null))
      .finally(() => setCheckingAuth(false));
  }, []);

  useEffect(() => {
    const syncTabFromHistory = () => setTab(tabFromHash(window.location.hash));
    window.addEventListener('hashchange', syncTabFromHistory);
    window.addEventListener('popstate', syncTabFromHistory);
    if (window.location.hash !== `#${tab}`) {
      window.history.replaceState(null, '', `#${tab}`);
    }
    return () => {
      window.removeEventListener('hashchange', syncTabFromHistory);
      window.removeEventListener('popstate', syncTabFromHistory);
    };
  }, []);

  const readinessQuery = useQuery({
    queryKey: ['readiness'],
    queryFn: api.getReadiness,
    enabled: Boolean(user),
    refetchInterval: 15000,
    retry: 1,
  });

  if (checkingAuth) {
    return (
      <div className="min-h-screen flex items-center justify-center bg-slate-950 text-slate-400 text-sm">
        Loading StreamForge...
      </div>
    );
  }

  if (!user) {
    return <LoginPage onSuccess={setUser} />;
  }

  const workspaceStatus = readinessQuery.isPending
    ? 'checking'
    : readinessQuery.isError || readinessQuery.data?.status !== 'ready'
      ? 'attention'
      : 'online';

  const navGroups: Array<{ label: string; items: Array<{ id: Tab; label: string; icon: typeof Layers; adminOnly?: boolean }> }> = [
    { label: 'Overview', items: [
      { id: 'dashboard', label: 'Dashboard', icon: Activity },
      { id: 'watch', label: 'Viewer preview', icon: PlayCircle },
    ] },
    { label: 'Build', items: [
      { id: 'layouts', label: 'Layouts & editor', icon: Layers },
      { id: 'guide', label: 'TV guide', icon: LayoutGrid },
      { id: 'sources', label: 'IPTV sources', icon: Radio },
      { id: 'epg', label: 'EPG catalog', icon: Calendar },
    ] },
    { label: 'Enrich', items: [
      { id: 'metadata', label: 'Metadata hub', icon: Film },
      { id: 'subtitles', label: 'Subtitles studio', icon: Subtitles },
      { id: 'ai', label: 'AI EPG studio', icon: Brain },
      { id: 'aed', label: 'AED studio', icon: Trophy },
    ] },
    { label: 'Operate', items: [
      { id: 'cloud', label: 'Cloud sync', icon: Cloud },
      { id: 'alerts', label: 'Alerts', icon: Bell },
      { id: 'sundayroom', label: 'SundayRoom', icon: Send, adminOnly: true },
      { id: 'backups', label: 'Backups', icon: Archive },
      { id: 'users', label: 'Users & XC server', icon: Users, adminOnly: true },
    ] },
  ];

  const availableTabs = new Set(
    navGroups.flatMap((group) => group.items)
      .filter((item) => !item.adminOnly || user.role === 'admin')
      .map((item) => item.id),
  );
  const currentTab = availableTabs.has(tab) ? tab : 'dashboard';

  const navigateTo = (nextTab: Tab) => {
    if (nextTab !== currentTab) {
      window.history.pushState(null, '', `#${nextTab}`);
      setTab(nextTab);
    }
    setSidebarOpen(false);
  };

  const activeItem = navGroups.flatMap((group) => group.items).find((item) => item.id === currentTab);

  return (
    <div className="min-h-screen flex bg-[#080b12] text-slate-100">
      {/* Sidebar (hidden during Watch Portal Cinema Mode) */}
      {!(currentTab === 'watch' && cinemaMode) && (
      <>
      <div className={`fixed inset-0 z-30 bg-black/60 transition-opacity md:hidden ${sidebarOpen ? 'opacity-100' : 'pointer-events-none opacity-0'}`} onClick={() => setSidebarOpen(false)} />
      <aside className={`fixed inset-y-0 left-0 z-40 w-72 shrink-0 border-r border-white/[.06] bg-[#0d111a] flex flex-col transition-transform md:static md:translate-x-0 ${sidebarOpen ? 'translate-x-0' : '-translate-x-full'}`}>
        <div className="h-20 px-5 border-b border-white/[.06] flex items-center justify-between gap-2.5">
          <div className="flex items-center gap-2.5">
          <div className="h-9 w-9 rounded-xl bg-indigo-500/15 border border-indigo-400/30 flex items-center justify-center text-indigo-300">
            <Tv className="w-5 h-5" />
          </div>
          <div>
            <div className="font-semibold tracking-tight text-white leading-tight">StreamForge</div>
            <div className="text-[11px] text-slate-500">IPTV operations</div>
          </div>
          </div>
          <button type="button" onClick={() => setSidebarOpen(false)} className="p-2 text-slate-500 hover:text-white md:hidden" aria-label="Close navigation"><X className="w-4 h-4" /></button>
        </div>

        <nav className="flex-1 overflow-y-auto p-3 space-y-5">
          {navGroups.map((group) => <div key={group.label}>
            <div className="px-3 mb-2 text-[10px] font-semibold uppercase tracking-[.16em] text-slate-600">{group.label}</div>
            <div className="space-y-0.5">
            {group.items
            .filter((item) => !item.adminOnly || user.role === 'admin')
            .map((item) => {
              const Icon = item.icon;
              return (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => navigateTo(item.id)}
                  aria-current={currentTab === item.id ? 'page' : undefined}
                  className={`w-full flex items-center gap-3 rounded-lg px-3 py-2.5 text-sm transition ${
                    currentTab === item.id
                      ? 'bg-indigo-500/15 text-indigo-200 ring-1 ring-inset ring-indigo-400/20'
                      : 'text-slate-400 hover:bg-white/[.04] hover:text-slate-100'
                  }`}
                >
                  <Icon className={`w-4 h-4 ${currentTab === item.id ? 'text-indigo-300' : 'text-slate-500'}`} />
                  {item.label}
                </button>
              );
            })}
            </div>
          </div>)}
        </nav>

        <div className="p-4 border-t border-white/[.06] flex items-center gap-3">
          <div className="h-8 w-8 rounded-full bg-slate-800 flex items-center justify-center text-xs font-semibold text-slate-300">{user.username.slice(0, 1).toUpperCase()}</div>
          <div className="min-w-0 flex-1"><div className="text-sm text-slate-200 truncate">{user.username}</div><div className="text-[11px] text-slate-500 capitalize">{user.role}</div></div>
          <button
            type="button"
            onClick={() => {
              setStoredToken(null);
              setUser(null);
            }}
            className="p-2 text-slate-500 hover:text-rose-400"
            title="Sign out"
          >
            <LogOut className="w-4 h-4" />
          </button>
        </div>
      </aside>
      </>
      )}

      {/* Main Content */}
      <main className="min-w-0 flex-1 overflow-auto">
        {!(currentTab === 'watch' && cinemaMode) && <header className="sticky top-0 z-20 h-20 border-b border-white/[.06] bg-[#080b12]/90 px-4 sm:px-8 flex items-center gap-4 backdrop-blur-xl">
          <button type="button" onClick={() => setSidebarOpen(true)} className="p-2 -ml-2 text-slate-400 hover:text-white md:hidden" aria-label="Open navigation"><Menu className="w-5 h-5" /></button>
          <div className="min-w-0"><div className="text-xs text-slate-500">Workspace</div><h1 className="truncate text-lg font-semibold tracking-tight text-white">{activeItem?.label}</h1></div>
          <div
            className={`ml-auto hidden items-center gap-2 rounded-full border px-3 py-1.5 text-xs sm:flex ${
              workspaceStatus === 'online'
                ? 'border-emerald-400/15 bg-emerald-400/[.06] text-emerald-300'
                : workspaceStatus === 'checking'
                  ? 'border-sky-400/15 bg-sky-400/[.06] text-sky-300'
                  : 'border-amber-400/20 bg-amber-400/[.06] text-amber-300'
            }`}
            aria-live="polite"
          >
            <span
              className={`h-1.5 w-1.5 rounded-full ${
                workspaceStatus === 'online'
                  ? 'bg-emerald-400'
                  : workspaceStatus === 'checking'
                    ? 'bg-sky-400 animate-pulse'
                    : 'bg-amber-400'
              }`}
            />
            {workspaceStatus === 'online'
              ? 'Workspace online'
              : workspaceStatus === 'checking'
                ? 'Checking workspace'
                : 'Workspace attention'}
          </div>
        </header>}
        <div className={currentTab === 'watch' && cinemaMode ? '' : 'p-4 sm:p-8'}>
        <WorkspaceErrorBoundary>
        <Suspense fallback={<div className="flex min-h-48 items-center justify-center text-sm text-slate-400">Loading workspace…</div>}>
        {currentTab === 'dashboard' && (
          <DashboardPage
            user={user}
            onUserUpdated={setUser}
            onNavigate={(nextTab: Tab) => navigateTo(nextTab)}
          />
        )}
        {currentTab === 'watch' && (
          <WatchPortalPage
            cinemaMode={cinemaMode}
            onToggleCinemaMode={() => setCinemaMode((v) => !v)}
          />
        )}
        {currentTab === 'layouts' && <LayoutsPage />}
        {currentTab === 'guide' && <GuidePage />}
        {currentTab === 'sources' && <SourcesPage />}
        {currentTab === 'epg' && <EPGPage />}
        {currentTab === 'metadata' && <MetadataPage />}
        {currentTab === 'subtitles' && <SubtitlesPage />}
        {currentTab === 'ai' && <AIEPGPage />}
        {currentTab === 'aed' && <AEDPage />}
        {currentTab === 'cloud' && <CloudSyncPage />}
        {currentTab === 'alerts' && <AlertsPage />}
        {currentTab === 'sundayroom' && <SundayRoomPage />}
        {currentTab === 'backups' && <SettingsBackupsPage />}
        {currentTab === 'users' && <UsersPage />}
        </Suspense>
        </WorkspaceErrorBoundary>
        </div>
      </main>
    </div>
  );
}
