import { FormEvent, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Copy, KeyRound, Layers, Plus, Trash2, Users } from 'lucide-react';
import { api } from '../api/client';

export function UsersPage() {
  const qc = useQueryClient();
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [role, setRole] = useState<'user' | 'admin'>('user');
  const [xcUsername, setXcUsername] = useState('');
  const [maxConns, setMaxConns] = useState(2);
  const [selectedUserId, setSelectedUserId] = useState<string | null>(null);

  // Assign layout form
  const [assignLayoutId, setAssignLayoutId] = useState('');
  const [vodSourceId, setVodSourceId] = useState('');
  const [allowedVodCats, setAllowedVodCats] = useState<Set<string>>(new Set());
  const [allowedSeriesCats, setAllowedSeriesCats] = useState<Set<string>>(new Set());
  const [proxyStreams, setProxyStreams] = useState(false);

  // Upstream credential override form
  const [credSourceId, setCredSourceId] = useState('');
  const [credUser, setCredUser] = useState('');
  const [credPass, setCredPass] = useState('');
  const [feedback, setFeedback] = useState<string | null>(null);

  const usersQuery = useQuery({ queryKey: ['users'], queryFn: api.listUsers });
  const layoutsQuery = useQuery({ queryKey: ['layouts'], queryFn: api.listLayouts });
  const sourcesQuery = useQuery({ queryKey: ['sources'], queryFn: api.listSources });
  const xcVodCatsQuery = useQuery({
    queryKey: ['xc-vod-cats', vodSourceId],
    queryFn: () => api.listXCVODSeriesCategories(vodSourceId),
    enabled: Boolean(vodSourceId),
  });

  const allUsers = usersQuery.data?.users ?? [];
  const selectedUser = allUsers.find((u) => u.id === selectedUserId) ?? allUsers[0] ?? null;

  const createUserMutation = useMutation({
    mutationFn: () =>
      api.createUser({
        username,
        password,
        role,
        xc_username: xcUsername || undefined,
        max_connections: maxConns,
      }),
    onSuccess: (created) => {
      setUsername('');
      setPassword('');
      setXcUsername('');
      setSelectedUserId(created.id);
      setFeedback(`Created user "${created.username}" with XC login "${created.xc_username}".`);
      void qc.invalidateQueries({ queryKey: ['users'] });
    },
    onError: (err) => setFeedback(err instanceof Error ? err.message : 'Failed to create user'),
  });

  const deleteUserMutation = useMutation({
    mutationFn: (id: string) => api.deleteUser(id),
    onSuccess: () => {
      setSelectedUserId(null);
      void qc.invalidateQueries({ queryKey: ['users'] });
    },
  });

  const assignLayoutMutation = useMutation({
    mutationFn: () =>
      api.assignUserLayout(selectedUser!.id, {
        layout_id: assignLayoutId,
        is_primary_xc: true,
        vod_source_id: vodSourceId || null,
        allowed_vod_cats: allowedVodCats.size > 0 ? Array.from(allowedVodCats) : null,
        allowed_series_cats: allowedSeriesCats.size > 0 ? Array.from(allowedSeriesCats) : null,
        proxy_streams: proxyStreams,
      }),
    onSuccess: () => {
      setAssignLayoutId('');
      setAllowedVodCats(new Set());
      setAllowedSeriesCats(new Set());
      setFeedback('Layout & VOD/Series filters assigned to user.');
      void qc.invalidateQueries({ queryKey: ['users'] });
    },
  });

  const unassignLayoutMutation = useMutation({
    mutationFn: (layoutId: string) => api.unassignUserLayout(selectedUser!.id, layoutId),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['users'] }),
  });

  const saveCredMutation = useMutation({
    mutationFn: () =>
      api.upsertUserCredential(selectedUser!.id, {
        source_id: credSourceId,
        username: credUser,
        password: credPass,
      }),
    onSuccess: () => {
      setCredUser('');
      setCredPass('');
      setFeedback('Encrypted per-user upstream provider credentials saved.');
      void qc.invalidateQueries({ queryKey: ['users'] });
    },
  });

  const deleteCredMutation = useMutation({
    mutationFn: (sourceId: string) => api.deleteUserCredential(selectedUser!.id, sourceId),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['users'] }),
  });

  const handleCreateUser = (e: FormEvent) => {
    e.preventDefault();
    setFeedback(null);
    createUserMutation.mutate();
  };

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-2xl font-bold text-white">Multi-User Management</h2>
        <p className="text-sm text-slate-400">
          Distribute shared curated layouts to multiple users while swapping each user&apos;s own encrypted IPTV provider credentials dynamically.
        </p>
      </div>

      {/* Create User Form */}
      <form
        onSubmit={handleCreateUser}
        className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 grid grid-cols-1 md:grid-cols-6 gap-2.5"
      >
        <input
          type="text"
          placeholder="Username (e.g. alice)"
          value={username}
          onChange={(e) => setUsername(e.target.value)}
          required
          className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
        />
        <input
          type="password"
          placeholder="Login Password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          required
          className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
        />
        <input
          type="text"
          placeholder="XC Username (optional)"
          value={xcUsername}
          onChange={(e) => setXcUsername(e.target.value)}
          className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
        />
        <select
          value={role}
          onChange={(e) => setRole(e.target.value as 'user' | 'admin')}
          className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
        >
          <option value="user">End User</option>
          <option value="admin">Admin</option>
        </select>
        <input
          type="number"
          min={1}
          max={20}
          value={maxConns}
          onChange={(e) => setMaxConns(Number(e.target.value))}
          title="Max connections"
          className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
        />
        <button
          type="submit"
          disabled={createUserMutation.isPending}
          className="inline-flex items-center justify-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3 py-2 text-xs font-semibold text-white"
        >
          <Plus className="w-4 h-4" />
          Create User
        </button>
      </form>

      {feedback && (
        <p className="text-xs text-indigo-300 bg-indigo-500/10 border border-indigo-500/30 rounded-lg px-3 py-2">
          {feedback}
        </p>
      )}

      <div className="grid grid-cols-1 lg:grid-cols-12 gap-4">
        {/* User Roster */}
        <div className="lg:col-span-4 rounded-xl border border-slate-800 bg-slate-900/60 p-3.5 space-y-2">
          <h3 className="text-xs font-semibold uppercase tracking-wider text-slate-400 flex items-center gap-1.5">
            <Users className="w-4 h-4 text-indigo-400" />
            Accounts ({allUsers.length})
          </h3>
          {allUsers.map((u) => (
            <div
              key={u.id}
              onClick={() => setSelectedUserId(u.id)}
              className={`rounded-lg border p-3 cursor-pointer transition text-xs ${
                selectedUser?.id === u.id
                  ? 'border-indigo-500 bg-indigo-600/15'
                  : 'border-slate-800 bg-slate-950/60 hover:border-slate-700'
              }`}
            >
              <div className="flex items-center justify-between">
                <div>
                  <span className="font-semibold text-white">{u.username}</span>
                  <span className="ml-2 px-1.5 py-0.5 rounded bg-slate-800 text-[10px] text-slate-300 uppercase">
                    {u.role}
                  </span>
                </div>
                {u.role !== 'admin' && (
                  <button
                    type="button"
                    onClick={(e) => {
                      e.stopPropagation();
                      deleteUserMutation.mutate(u.id);
                    }}
                    className="text-slate-500 hover:text-rose-400"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                )}
              </div>
              <div className="mt-1.5 text-[11px] text-slate-400 font-mono">
                XC: {u.xc_username} / {u.xc_password}
              </div>
              <div className="mt-1 text-[11px] text-slate-500">
                {u.layouts.length} layout(s) · {u.credentials.length} provider cred override(s)
              </div>
            </div>
          ))}
        </div>

        {/* Selected User Details */}
        {selectedUser && (
          <div className="lg:col-span-8 space-y-4">
            {/* Self-Hosted Xtream Codes (XC) Quick-Connect Box */}
            <div className="rounded-xl border border-emerald-500/30 bg-emerald-950/20 p-4 space-y-2 text-xs">
              <div className="font-semibold text-emerald-300">
                Xtream Codes (XC) &amp; M3U Player Connection Info — {selectedUser.username}
              </div>
              <div className="grid grid-cols-1 md:grid-cols-3 gap-2 font-mono text-[11px]">
                <div className="rounded bg-slate-950/80 px-2.5 py-2 border border-slate-800">
                  <div className="text-slate-500">XC Server URL</div>
                  <div className="text-white truncate">{window.location.origin}</div>
                </div>
                <div className="rounded bg-slate-950/80 px-2.5 py-2 border border-slate-800">
                  <div className="text-slate-500">XC Username</div>
                  <div className="text-emerald-300 truncate">{selectedUser.xc_username}</div>
                </div>
                <div className="rounded bg-slate-950/80 px-2.5 py-2 border border-slate-800">
                  <div className="text-slate-500">XC Password</div>
                  <div className="text-emerald-300 truncate">{selectedUser.xc_password}</div>
                </div>
              </div>
              <div className="grid grid-cols-1 md:grid-cols-2 gap-2 font-mono text-[11px] text-slate-300">
                <div className="rounded bg-slate-950/80 px-2.5 py-1.5 border border-slate-800 truncate">
                  M3U: {window.location.origin}/get.php?username={selectedUser.xc_username}&amp;password={selectedUser.xc_password}&amp;type=m3u_plus&amp;output=ts
                </div>
                <div className="rounded bg-slate-950/80 px-2.5 py-1.5 border border-slate-800 truncate">
                  XMLTV: {window.location.origin}/xmltv.php?username={selectedUser.xc_username}&amp;password={selectedUser.xc_password}
                </div>
              </div>
            </div>

            {/* Assigned Layouts */}
            <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-4 space-y-3">
              <h3 className="text-sm font-semibold text-white flex items-center gap-2">
                <Layers className="w-4 h-4 text-indigo-400" />
                Assigned Layouts for {selectedUser.username}
              </h3>

              <div className="grid grid-cols-1 sm:grid-cols-4 gap-2 text-xs">
                <select
                  value={assignLayoutId}
                  onChange={(e) => setAssignLayoutId(e.target.value)}
                  className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                >
                  <option value="">Choose Layout...</option>
                  {(layoutsQuery.data?.layouts ?? []).map((l) => (
                    <option key={l.id} value={l.id}>
                      {l.name}
                    </option>
                  ))}
                </select>
                <select
                  value={vodSourceId}
                  onChange={(e) => {
                    setVodSourceId(e.target.value);
                    setAllowedVodCats(new Set());
                    setAllowedSeriesCats(new Set());
                  }}
                  className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                >
                  <option value="">VOD/Series Source (Optional)</option>
                  {(sourcesQuery.data?.sources ?? [])
                    .filter((s) => s.source_type === 'xc_api')
                    .map((s) => (
                      <option key={s.id} value={s.id}>
                        {s.name}
                      </option>
                    ))}
                </select>
                <label className="flex items-center gap-1.5 text-slate-300 px-2">
                  <input
                    type="checkbox"
                    checked={proxyStreams}
                    onChange={(e) => setProxyStreams(e.target.checked)}
                  />
                  Proxy Streams
                </label>
                <button
                  type="button"
                  disabled={!assignLayoutId || assignLayoutMutation.isPending}
                  onClick={() => assignLayoutMutation.mutate()}
                  className="rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-40 px-3 py-1.5 font-semibold text-white"
                >
                  Assign Layout
                </button>
              </div>

              {vodSourceId && (
                <div className="grid grid-cols-1 md:grid-cols-2 gap-3 text-xs rounded-lg border border-slate-800 bg-slate-950 p-3">
                  <div className="space-y-1.5">
                    <div className="font-semibold text-slate-300">
                      Allowed VOD Categories ({allowedVodCats.size === 0 ? 'All Allowed' : `${allowedVodCats.size} selected`})
                    </div>
                    <div className="max-h-28 overflow-auto space-y-1">
                      {(xcVodCatsQuery.data?.vod_categories ?? []).map((c) => {
                        const checked = allowedVodCats.has(c.category_id);
                        return (
                          <label key={c.category_id} className="flex items-center gap-2 text-slate-300 cursor-pointer">
                            <input
                              type="checkbox"
                              checked={checked}
                              onChange={() => {
                                const next = new Set(allowedVodCats);
                                if (checked) next.delete(c.category_id);
                                else next.add(c.category_id);
                                setAllowedVodCats(next);
                              }}
                            />
                            <span className="truncate">{c.category_name}</span>
                          </label>
                        );
                      })}
                      {(xcVodCatsQuery.data?.vod_categories ?? []).length === 0 && (
                        <div className="text-slate-500">All VOD categories exposed by default.</div>
                      )}
                    </div>
                  </div>

                  <div className="space-y-1.5">
                    <div className="font-semibold text-slate-300">
                      Allowed Series Categories ({allowedSeriesCats.size === 0 ? 'All Allowed' : `${allowedSeriesCats.size} selected`})
                    </div>
                    <div className="max-h-28 overflow-auto space-y-1">
                      {(xcVodCatsQuery.data?.series_categories ?? []).map((c) => {
                        const checked = allowedSeriesCats.has(c.category_id);
                        return (
                          <label key={c.category_id} className="flex items-center gap-2 text-slate-300 cursor-pointer">
                            <input
                              type="checkbox"
                              checked={checked}
                              onChange={() => {
                                const next = new Set(allowedSeriesCats);
                                if (checked) next.delete(c.category_id);
                                else next.add(c.category_id);
                                setAllowedSeriesCats(next);
                              }}
                            />
                            <span className="truncate">{c.category_name}</span>
                          </label>
                        );
                      })}
                      {(xcVodCatsQuery.data?.series_categories ?? []).length === 0 && (
                        <div className="text-slate-500">All Series categories exposed by default.</div>
                      )}
                    </div>
                  </div>
                </div>
              )}

              <div className="divide-y divide-slate-800 rounded-lg border border-slate-800 bg-slate-950 text-xs">
                {selectedUser.layouts.map((ul) => (
                  <div key={ul.id} className="flex items-center justify-between px-3 py-2.5">
                    <div>
                      <span className="font-medium text-white">{ul.layout_name}</span>
                      {ul.is_primary_xc && (
                        <span className="ml-2 px-1.5 py-0.5 rounded bg-emerald-500/15 text-emerald-300 text-[10px]">
                          Primary XC
                        </span>
                      )}
                    </div>
                    <div className="flex items-center gap-2">
                      <a
                        href={api.exportUrl(ul.layout_id, 'm3u', selectedUser.id)}
                        className="inline-flex items-center gap-1 rounded bg-slate-800 hover:bg-slate-700 px-2 py-1 text-[11px] text-emerald-300"
                      >
                        <Copy className="w-3 h-3" />
                        User M3U8
                      </a>
                      <button
                        type="button"
                        onClick={() => unassignLayoutMutation.mutate(ul.layout_id)}
                        className="text-slate-500 hover:text-rose-400"
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                      </button>
                    </div>
                  </div>
                ))}
                {selectedUser.layouts.length === 0 && (
                  <div className="p-4 text-center text-slate-500">No layouts assigned yet.</div>
                )}
              </div>
            </div>

            {/* Per-User Upstream Provider Credentials */}
            <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-4 space-y-3">
              <h3 className="text-sm font-semibold text-white flex items-center gap-2">
                <KeyRound className="w-4 h-4 text-amber-400" />
                Upstream Provider Credential Overrides
              </h3>
              <p className="text-xs text-slate-400">
                When set, exported M3U8 and XC stream URLs for {selectedUser.username} dynamically substitute this user&apos;s dedicated provider login.
              </p>

              <div className="grid grid-cols-1 sm:grid-cols-4 gap-2 text-xs">
                <select
                  value={credSourceId}
                  onChange={(e) => setCredSourceId(e.target.value)}
                  className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                >
                  <option value="">Select Provider Source...</option>
                  {(sourcesQuery.data?.sources ?? []).map((s) => (
                    <option key={s.id} value={s.id}>
                      {s.name}
                    </option>
                  ))}
                </select>
                <input
                  type="text"
                  placeholder="User's Provider Username"
                  value={credUser}
                  onChange={(e) => setCredUser(e.target.value)}
                  className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                />
                <input
                  type="password"
                  placeholder="User's Provider Password"
                  value={credPass}
                  onChange={(e) => setCredPass(e.target.value)}
                  className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                />
                <button
                  type="button"
                  disabled={!credSourceId || !credUser || !credPass || saveCredMutation.isPending}
                  onClick={() => saveCredMutation.mutate()}
                  className="rounded-lg bg-amber-600 hover:bg-amber-500 disabled:opacity-40 px-3 py-1.5 font-semibold text-white"
                >
                  Save Override
                </button>
              </div>

              <div className="divide-y divide-slate-800 rounded-lg border border-slate-800 bg-slate-950 text-xs">
                {selectedUser.credentials.map((c) => (
                  <div key={c.id} className="flex items-center justify-between px-3 py-2">
                    <div>
                      <span className="font-medium text-white">{c.source_name}</span>
                      <span className="ml-2 font-mono text-amber-300">{c.username}</span>
                      <span className="ml-2 text-slate-500">(password encrypted)</span>
                    </div>
                    <button
                      type="button"
                      onClick={() => deleteCredMutation.mutate(c.source_id)}
                      className="text-slate-500 hover:text-rose-400"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  </div>
                ))}
                {selectedUser.credentials.length === 0 && (
                  <div className="p-4 text-center text-slate-500">
                    Using shared provider credentials by default.
                  </div>
                )}
              </div>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
