import { FormEvent, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Play, Plus, Sparkles, Trash2, Trophy } from 'lucide-react';
import { api } from '../api/client';
import type { AEDProfile, AEDTestResult } from '../types/api';

const DEFAULT_REGEX =
  '(?P<league>UFC\\s+\\d+):\\s+(?P<team1>.+?)\\s+vs\\s+(?P<team2>.+?)\\s+\\((?P<time>[^)]+)\\)';

export function AEDPage() {
  const qc = useQueryClient();
  const [name, setName] = useState('UFC / PPV Event Parser');
  const [mode, setMode] = useState<AEDProfile['mode']>('regex_only');
  const [regex, setRegex] = useState(DEFAULT_REGEX);
  const [leagueId, setLeagueId] = useState('NFL');
  const [durationM, setDurationM] = useState(180);
  const [timezone, setTimezone] = useState('America/New_York');
  const [titleTmpl, setTitleTmpl] = useState('{{league}}: {{team1}} vs {{team2}}');
  const [descTmpl, setDescTmpl] = useState('Live event coverage — {{team1}} vs {{team2}} {{venue}}');
  const [fallbackTitle, setFallbackTitle] = useState('No Event Scheduled');
  const [fallbackDesc, setFallbackDesc] = useState('Check back later for upcoming live events.');
  const [sampleNames, setSampleNames] = useState(
    'PPV 04 | UFC 320: Fighter A vs Fighter B (Sat 10:00 PM ET)\nPPV 05 | UFC 320: Contender X vs Contender Y (Sat 8:00 PM ET)',
  );
  const [testResults, setTestResults] = useState<AEDTestResult[]>([]);
  const [feedback, setFeedback] = useState<string | null>(null);

  const profilesQuery = useQuery({
    queryKey: ['aed-profiles'],
    queryFn: api.listAEDProfiles,
  });

  const buildProfilePayload = (): Omit<AEDProfile, 'id' | 'created_at'> => ({
    name,
    mode,
    channel_name_regex: mode === 'regex_only' || mode === 'sports_matcher' ? regex.trim() || null : null,
    sports_league_id: mode === 'sports_matcher' || mode === 'ai_parser' ? leagueId.trim() || null : null,
    default_duration_m: durationM,
    timezone,
    title_template: titleTmpl,
    desc_template: descTmpl,
    fallback_title: fallbackTitle,
    fallback_desc: fallbackDesc,
  });

  const createMutation = useMutation({
    mutationFn: () => api.createAEDProfile(buildProfilePayload()),
    onSuccess: (created) => {
      setFeedback(`Saved AED profile "${created.name}". Assign it to PPV/sports channels in the Layout Editor.`);
      void qc.invalidateQueries({ queryKey: ['aed-profiles'] });
    },
    onError: (err) => setFeedback(err instanceof Error ? err.message : 'Failed to create AED profile'),
  });

  const testMutation = useMutation({
    mutationFn: () =>
      api.testAED(
        buildProfilePayload(),
        sampleNames
          .split('\n')
          .map((s) => s.trim())
          .filter(Boolean),
      ),
    onSuccess: (res) => {
      setFeedback(null);
      setTestResults(res.results);
    },
    onError: (err) => setFeedback(err instanceof Error ? err.message : 'Test failed'),
  });

  const deleteMutation = useMutation({
    mutationFn: (id: string) => api.deleteAEDProfile(id),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['aed-profiles'] }),
  });

  const handleSave = (e: FormEvent) => {
    e.preventDefault();
    setFeedback(null);
    createMutation.mutate();
  };

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-2xl font-bold text-white flex items-center gap-2">
          <Trophy className="w-6 h-6 text-amber-400" />
          Advanced EPG Dummies (AED Studio)
        </h2>
        <p className="text-sm text-slate-400">
          Dynamically parse live PPV &amp; sports channel names with Regex or match against TheSportsDB schedules to synthesize XMLTV &amp; Xtream Codes guide data.
        </p>
      </div>

      <div className="grid grid-cols-1 lg:grid-cols-12 gap-5">
        {/* Rule Builder & Live Tester */}
        <form
          onSubmit={handleSave}
          className="lg:col-span-7 rounded-xl border border-slate-800 bg-slate-900/70 p-5 space-y-3.5 text-xs"
        >
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-slate-300 mb-1">Profile Name</label>
              <input
                type="text"
                value={name}
                onChange={(e) => setName(e.target.value)}
                required
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
              />
            </div>
            <div>
              <label className="block text-slate-300 mb-1">Generator Mode</label>
              <select
                value={mode}
                onChange={(e) => setMode(e.target.value as AEDProfile['mode'])}
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
              >
                <option value="regex_only">Mode A: Regex Channel Parser</option>
                <option value="sports_matcher">Mode B: Sports / League Schedule Matcher</option>
                <option value="static_block">Mode C: Static 3-Hour Filler Blocks</option>
                <option value="ai_parser">Mode D: Zero-Regex AI PPV &amp; Sports Parser (Gemini / Ollama)</option>
              </select>
            </div>
          </div>

          {mode !== 'static_block' && mode !== 'ai_parser' && (
            <div>
              <label className="block text-slate-300 mb-1">
                Channel Name Regex (Named Groups: (?P&lt;league&gt;), (?P&lt;title&gt;), (?P&lt;team1&gt;), (?P&lt;team2&gt;), (?P&lt;date&gt;), (?P&lt;time&gt;))
              </label>
              <input
                type="text"
                value={regex}
                onChange={(e) => setRegex(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-indigo-300"
              />
            </div>
          )}

          {mode === 'ai_parser' && (
            <div className="rounded-lg border border-indigo-500/30 bg-indigo-500/10 px-3 py-2 text-indigo-200">
              Zero-Regex AI mode parses any messy live sports/PPV channel name automatically using your configured provider in <strong>AI EPG Studio</strong> (and uses Gemini Google Search Grounding for exact start times &amp; venues when enabled).
            </div>
          )}

          <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
            {(mode === 'sports_matcher' || mode === 'ai_parser') && (
              <div>
                <label className="block text-slate-300 mb-1">Sports League Hint (optional)</label>
                <input
                  type="text"
                  value={leagueId}
                  onChange={(e) => setLeagueId(e.target.value)}
                  placeholder="NFL, NBA, UFC, EPL..."
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
                />
              </div>
            )}
            <div>
              <label className="block text-slate-300 mb-1">Default Duration (min)</label>
              <input
                type="number"
                min={15}
                value={durationM}
                onChange={(e) => setDurationM(Number(e.target.value))}
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
              />
            </div>
            <div>
              <label className="block text-slate-300 mb-1">Event Timezone</label>
              <input
                type="text"
                value={timezone}
                onChange={(e) => setTimezone(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-white"
              />
            </div>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-slate-300 mb-1">Title Template</label>
              <input
                type="text"
                value={titleTmpl}
                onChange={(e) => setTitleTmpl(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-white"
              />
            </div>
            <div>
              <label className="block text-slate-300 mb-1">Description Template</label>
              <input
                type="text"
                value={descTmpl}
                onChange={(e) => setDescTmpl(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-white"
              />
            </div>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-slate-300 mb-1">Fallback Filler Title</label>
              <input
                type="text"
                value={fallbackTitle}
                onChange={(e) => setFallbackTitle(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
              />
            </div>
            <div>
              <label className="block text-slate-300 mb-1">Fallback Filler Description</label>
              <input
                type="text"
                value={fallbackDesc}
                onChange={(e) => setFallbackDesc(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
              />
            </div>
          </div>

          <div>
            <label className="block text-slate-300 mb-1">Sample Provider Channel Names (one per line for Live Tester)</label>
            <textarea
              rows={3}
              value={sampleNames}
              onChange={(e) => setSampleNames(e.target.value)}
              className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-slate-200"
            />
          </div>

          {feedback && (
            <p className="text-indigo-300 bg-indigo-500/10 border border-indigo-500/30 rounded-lg px-3 py-2">
              {feedback}
            </p>
          )}

          <div className="flex items-center gap-2.5 pt-1">
            <button
              type="button"
              onClick={() => testMutation.mutate()}
              disabled={testMutation.isPending}
              className="inline-flex items-center gap-1.5 rounded-lg bg-amber-600 hover:bg-amber-500 px-4 py-2 font-semibold text-white"
            >
              <Play className="w-3.5 h-3.5" />
              {testMutation.isPending ? 'Testing...' : 'Test Pattern & Preview XMLTV'}
            </button>
            <button
              type="submit"
              disabled={createMutation.isPending}
              className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 px-4 py-2 font-semibold text-white"
            >
              <Plus className="w-3.5 h-3.5" />
              Save AED Profile
            </button>
          </div>
        </form>

        {/* Saved Profiles & Live Preview */}
        <div className="lg:col-span-5 space-y-4">
          <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-4 space-y-2.5">
            <h3 className="text-sm font-semibold text-white flex items-center gap-2">
              <Sparkles className="w-4 h-4 text-amber-400" />
              Saved AED Profiles ({(profilesQuery.data?.profiles ?? []).length})
            </h3>
            <div className="space-y-2">
              {(profilesQuery.data?.profiles ?? []).map((p) => (
                <div
                  key={p.id}
                  className="rounded-lg border border-slate-800 bg-slate-950 p-3 flex items-start justify-between text-xs"
                >
                  <div className="min-w-0">
                    <div className="font-semibold text-white">{p.name}</div>
                    <div className="text-slate-400 mt-0.5">
                      Mode: <span className="font-mono text-amber-300">{p.mode}</span>
                      {p.sports_league_id ? ` · League: ${p.sports_league_id}` : ''} · {p.default_duration_m}m
                    </div>
                  </div>
                  <button
                    type="button"
                    onClick={() => deleteMutation.mutate(p.id)}
                    className="text-slate-500 hover:text-rose-400"
                  >
                    <Trash2 className="w-4 h-4" />
                  </button>
                </div>
              ))}
              {(profilesQuery.data?.profiles ?? []).length === 0 && (
                <p className="text-xs text-slate-500">No saved AED profiles yet.</p>
              )}
            </div>
          </div>

          {testResults.length > 0 && (
            <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-4 space-y-3 text-xs">
              <h3 className="text-sm font-semibold text-white">Live XMLTV Preview</h3>
              {testResults.map((r, i) => (
                <div key={i} className="space-y-2 rounded-lg border border-slate-800 bg-slate-950 p-3">
                  <div className="font-medium text-indigo-300 truncate">{r.channel_name}</div>
                  {Object.keys(r.matched_captures ?? {}).length > 0 && (
                    <div className="flex flex-wrap gap-1.5">
                      {Object.entries(r.matched_captures).map(([k, v]) => (
                        <span
                          key={k}
                          className="px-2 py-0.5 rounded bg-emerald-500/15 text-emerald-300 font-mono text-[10px]"
                        >
                          {k}={v}
                        </span>
                      ))}
                    </div>
                  )}
                  <pre className="overflow-auto max-h-48 text-[10px] text-slate-300 font-mono bg-slate-900 p-2 rounded">
                    {r.xmltv_preview}
                  </pre>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
