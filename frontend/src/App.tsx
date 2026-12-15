import { lazy, Suspense, useEffect, useState } from 'react';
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
  PlayCircle,
  Radio,
  Subtitles,
  Trophy,
  Tv,
  Users,
} from 'lucide-react';
import { api, getStoredToken, setStoredToken } from './api/client';
import type { UserInfo } from './types/api';
import { LoginPage } from './pages/LoginPage';
const DashboardPage = lazy(() => import('./pages/DashboardPage').then((m) => ({ default: m.DashboardPage })));
const SourcesPage = lazy(() => import('./pages/SourcesPage').then((m) => ({ default: m.SourcesPage })));
const EPGPage = lazy(() => import('./pages/EPGPage').then((m) => ({ default: m.EPGPage })));
const LayoutsPage = lazy(() => import('./pages/LayoutsPage').then((m) => ({ default: m.LayoutsPage })));
const GuidePage = lazy(() => import('./pages/GuidePage').then((m) => ({ default: m.GuidePage })));
const UsersPage = lazy(() => import('./pages/UsersPage').then((m) => ({ default: m.UsersPage })));
const CloudSyncPage = lazy(() => import('./pages/CloudSyncPage').then((m) => ({ default: m.CloudSyncPage })));
const AlertsPage = lazy(() => import('./pages/AlertsPage').then((m) => ({ default: m.AlertsPage })));
const SettingsBackupsPage = lazy(() => import('./pages/SettingsBackupsPage').then((m) => ({ default: m.SettingsBackupsPage })));
const SubtitlesPage = lazy(() => import('./pages/SubtitlesPage').then((m) => ({ default: m.SubtitlesPage })));
const MetadataPage = lazy(() => import('./pages/MetadataPage').then((m) => ({ default: m.MetadataPage })));
const WatchPortalPage = lazy(() => import('./pages/WatchPortalPage').then((m) => ({ default: m.WatchPortalPage })));
const AEDPage = lazy(() => import('./pages/AEDPage').then((m) => ({ default: m.AEDPage })));
const AIEPGPage = lazy(() => import('./pages/AIEPGPage').then((m) => ({ default: m.AIEPGPage })));

type Tab = 'dashboard' | 'watch' | 'layouts' | 'guide' | 'sources' | 'epg' | 'metadata' | 'subtitles' | 'ai' | 'aed' | 'cloud' | 'alerts' | 'backups' | 'users';

export function App() {
  const [user, setUser] = useState<UserInfo | null>(null);
  const [checkingAuth, setCheckingAuth] = useState(true);
  const [tab, setTab] = useState<Tab>('dashboard');
  const [cinemaMode, setCinemaMode] = useState(false);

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

  const navItems: Array<{ id: Tab; label: string; icon: typeof Layers; adminOnly?: boolean }> = [
    { id: 'dashboard', label: 'Live Dashboard', icon: Activity },
    { id: 'watch', label: 'Watch Portal (TV & VOD)', icon: PlayCircle },
    { id: 'layouts', label: 'Layouts & Editor', icon: Layers },
    { id: 'guide', label: 'TV Guide Preview', icon: LayoutGrid },
    { id: 'sources', label: 'IPTV Sources (M3U / XC)', icon: Radio },
    { id: 'epg', label: 'EPG & Curated Catalog', icon: Calendar },
    { id: 'metadata', label: 'Content & IMDb Hub', icon: Film },
    { id: 'subtitles', label: 'Subtitles & VOD Studio', icon: Subtitles },
    { id: 'ai', label: 'AI EPG Studio', icon: Brain },
    { id: 'aed', label: 'AED Studio (PPV/Sports)', icon: Trophy },
    { id: 'cloud', label: 'Cloud Sync & Jobs', icon: Cloud },
    { id: 'alerts', label: 'Alerts & Webhooks', icon: Bell },
    { id: 'backups', label: 'Backups & Logo Packs', icon: Archive },
    { id: 'users', label: 'Users & XC Server', icon: Users, adminOnly: true },
  ];

  return (
    <div className="min-h-screen flex bg-slate-950 text-slate-100">
      {/* Sidebar (hidden during Watch Portal Cinema Mode) */}
      {!(tab === 'watch' && cinemaMode) && (
      <aside className="w-64 shrink-0 border-r border-slate-800 bg-slate-900/70 flex flex-col">
        <div className="p-5 border-b border-slate-800 flex items-center gap-2.5">
          <div className="h-9 w-9 rounded-lg bg-indigo-600/20 border border-indigo-500/40 flex items-center justify-center text-indigo-400">
            <Tv className="w-5 h-5" />
          </div>
          <div>
            <div className="font-bold text-white leading-tight">StreamForge</div>
            <div className="text-[11px] text-slate-400">IPTV &amp; EPG Studio</div>
          </div>
        </div>

        <nav className="flex-1 p-3 space-y-1">
          {navItems
            .filter((item) => !item.adminOnly || user.role === 'admin')
            .map((item) => {
              const Icon = item.icon;
              return (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => setTab(item.id)}
                  className={`w-full flex items-center gap-2.5 rounded-lg px-3 py-2 text-xs font-medium transition ${
                    tab === item.id
                      ? 'bg-indigo-600 text-white'
                      : 'text-slate-300 hover:bg-slate-800'
                  }`}
                >
                  <Icon className="w-4 h-4" />
                  {item.label}
                </button>
              );
            })}
        </nav>

        <div className="p-3 border-t border-slate-800 flex items-center justify-between text-xs">
          <span className="text-slate-400 truncate">
            {user.username} ({user.role})
          </span>
          <button
            type="button"
            onClick={() => {
              setStoredToken(null);
              setUser(null);
            }}
            className="p-1.5 text-slate-400 hover:text-rose-400"
            title="Sign out"
          >
            <LogOut className="w-4 h-4" />
          </button>
        </div>
      </aside>
      )}

      {/* Main Content */}
      <main className="flex-1 p-6 overflow-auto">
        <Suspense fallback={<div className="flex min-h-48 items-center justify-center text-sm text-slate-400">Loading workspace…</div>}>
        {tab === 'dashboard' && (
          <DashboardPage
            user={user}
            onUserUpdated={setUser}
            onNavigate={(nextTab) => setTab(nextTab)}
          />
        )}
        {tab === 'watch' && (
          <WatchPortalPage
            cinemaMode={cinemaMode}
            onToggleCinemaMode={() => setCinemaMode((v) => !v)}
          />
        )}
        {tab === 'layouts' && <LayoutsPage />}
        {tab === 'guide' && <GuidePage />}
        {tab === 'sources' && <SourcesPage />}
        {tab === 'epg' && <EPGPage />}
        {tab === 'metadata' && <MetadataPage />}
        {tab === 'subtitles' && <SubtitlesPage />}
        {tab === 'ai' && <AIEPGPage />}
        {tab === 'aed' && <AEDPage />}
        {tab === 'cloud' && <CloudSyncPage />}
        {tab === 'alerts' && <AlertsPage />}
        {tab === 'backups' && <SettingsBackupsPage />}
        {tab === 'users' && <UsersPage />}
        </Suspense>
      </main>
    </div>
  );
}
