import { FormEvent, useEffect, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Brain, Check, CheckCircle2, Languages, Plug, Sparkles } from 'lucide-react';
import { api } from '../api/client';
import type { AIEnrichResult, AISettings, AISmartMapResult } from '../types/api';

const MODEL_DEFAULTS: Record<AISettings['provider'], string> = {
  gemini: 'gemini-2.5-flash',
  openai_compat: 'gpt-4o-mini',
  ollama: 'llama3.2',
};

export function AIEPGPage() {
  const qc = useQueryClient();

  // Provider Settings State
  const [provider, setProvider] = useState<AISettings['provider']>('gemini');
  const [model, setModel] = useState('gemini-2.5-flash');
  const [baseUrl, setBaseUrl] = useState('');
  const [apiKey, setApiKey] = useState('');
  const [grounding, setGrounding] = useState(false);
  const [settingsMsg, setSettingsMsg] = useState<string | null>(null);

  // Smart Mapper State
  const [selectedLayoutId, setSelectedLayoutId] = useState('');
  const [minConfidence, setMinConfidence] = useState(0.7);
  const [batchLimit, setBatchLimit] = useState(30);
  const [lockMappings, setLockMappings] = useState(true);
  const [scanResult, setScanResult] = useState<AISmartMapResult | null>(null);
  const [approvedIds, setApprovedIds] = useState<Set<string>>(new Set());
  const [mapperMsg, setMapperMsg] = useState<string | null>(null);

  // Guide Enricher & Translator State
  const [fillMissing, setFillMissing] = useState(true);
  const [targetLanguage, setTargetLanguage] = useState('');
  const [enrichLimit, setEnrichLimit] = useState(30);
  const [enrichResult, setEnrichResult] = useState<AIEnrichResult | null>(null);
  const [approvedEnrichIds, setApprovedEnrichIds] = useState<Set<number>>(new Set());
  const [enrichMsg, setEnrichMsg] = useState<string | null>(null);

  const settingsQuery = useQuery({
    queryKey: ['ai-settings'],
    queryFn: api.getAISettings,
  });

  const layoutsQuery = useQuery({
    queryKey: ['layouts'],
    queryFn: api.listLayouts,
  });

  useEffect(() => {
    if (settingsQuery.data) {
      setProvider(settingsQuery.data.provider);
      setModel(settingsQuery.data.model);
      setBaseUrl(settingsQuery.data.base_url);
      setGrounding(settingsQuery.data.enable_search_grounding);
    }
  }, [settingsQuery.data]);

  const activeLayoutId = selectedLayoutId || layoutsQuery.data?.layouts[0]?.id || '';

  const saveSettingsMutation = useMutation({
    mutationFn: () =>
      api.updateAISettings({
        provider,
        model,
        base_url: baseUrl,
        api_key: apiKey.trim() !== '' ? apiKey.trim() : undefined,
        enable_search_grounding: grounding,
      }),
    onSuccess: () => {
      setApiKey('');
      setSettingsMsg('AI provider settings saved (API key encrypted with AES-256-GCM).');
      void qc.invalidateQueries({ queryKey: ['ai-settings'] });
    },
    onError: (err) => setSettingsMsg(err instanceof Error ? err.message : 'Failed to save settings'),
  });

  const testConnMutation = useMutation({
    mutationFn: api.testAIConnection,
    onSuccess: (res) => {
      setSettingsMsg(`Connected to ${res.provider} in ${res.latency_ms}ms.`);
    },
    onError: (err) => setSettingsMsg(err instanceof Error ? err.message : 'Connection test failed'),
  });

  const analyzeMutation = useMutation({
    mutationFn: () =>
      api.aiSmartMapEPG(activeLayoutId, {
        dry_run: true,
        min_confidence: minConfidence,
        limit: batchLimit,
        lock_mappings: lockMappings,
      }),
    onSuccess: (res) => {
      setScanResult(res);
      setApprovedIds(new Set(res.suggestions.map((s) => s.layout_channel_id)));
      setMapperMsg(
        `Analyzed ${res.scanned} unmapped channel(s) via ${res.provider} in ${res.duration_ms}ms — found ${res.matched} confident match(es).`,
      );
    },
    onError: (err) => setMapperMsg(err instanceof Error ? err.message : 'AI analysis failed'),
  });

  const applyMutation = useMutation({
    mutationFn: () => {
      const selected = (scanResult?.suggestions ?? [])
        .filter((s) => approvedIds.has(s.layout_channel_id))
        .map((s) => ({
          layout_channel_id: s.layout_channel_id,
          epg_channel_id: s.epg_channel_id,
        }));
      return api.applyAIMapEPG(activeLayoutId, selected, lockMappings);
    },
    onSuccess: (res) => {
      setMapperMsg(`Applied ${res.applied} AI EPG mapping(s) to layout.`);
      setScanResult(null);
      setApprovedIds(new Set());
      void qc.invalidateQueries({ queryKey: ['layout-channels', activeLayoutId] });
    },
    onError: (err) => setMapperMsg(err instanceof Error ? err.message : 'Failed to apply matches'),
  });

  const enrichAnalyzeMutation = useMutation({
    mutationFn: () =>
      api.aiEnrichEPG(activeLayoutId, {
        dry_run: true,
        fill_missing_descriptions: fillMissing,
        target_language: targetLanguage,
        limit: enrichLimit,
      }),
    onSuccess: (res) => {
      setEnrichResult(res);
      setApprovedEnrichIds(new Set(res.suggestions.map((s) => s.programme_id)));
      setEnrichMsg(
        `Scanned ${res.scanned} programme(s) via ${res.provider} in ${res.duration_ms}ms — prepared ${res.enriched} enrichment/translation update(s).`,
      );
    },
    onError: (err) => setEnrichMsg(err instanceof Error ? err.message : 'AI enrichment failed'),
  });

  const enrichApplyMutation = useMutation({
    mutationFn: () => {
      const updates = (enrichResult?.suggestions ?? [])
        .filter((s) => approvedEnrichIds.has(s.programme_id))
        .map((s) => ({
          programme_id: s.programme_id,
          new_title: s.new_title,
          new_sub_title: s.new_sub_title,
          new_description: s.new_description,
          new_category: s.new_category,
        }));
      return api.applyAIEnrichEPG(activeLayoutId, updates);
    },
    onSuccess: (res) => {
      setEnrichMsg(`Applied ${res.applied} programme enrichment/translation update(s).`);
      setEnrichResult(null);
      setApprovedEnrichIds(new Set());
    },
    onError: (err) => setEnrichMsg(err instanceof Error ? err.message : 'Failed to apply updates'),
  });

  const handleSaveSettings = (e: FormEvent) => {
    e.preventDefault();
    setSettingsMsg(null);
    saveSettingsMutation.mutate();
  };

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-2xl font-bold text-white flex items-center gap-2">
          <Brain className="w-6 h-6 text-indigo-400" />
          AI EPG Studio
        </h2>
        <p className="text-sm text-slate-400">
          Connect Google Gemini (with optional Search Grounding), any OpenAI-compatible API, or a local Ollama LLM to semantically map cryptic IPTV channels to your EPG catalog.
        </p>
      </div>

      {/* Pluggable AI Provider Settings */}
      <form
        onSubmit={handleSaveSettings}
        className="rounded-xl border border-slate-800 bg-slate-900/70 p-5 space-y-4 text-xs"
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-white">AI Provider Configuration</h3>
          <div className="flex gap-1.5">
            {(
              [
                ['gemini', 'Google Gemini API'],
                ['openai_compat', 'OpenAI-Compatible'],
                ['ollama', 'Local Ollama'],
              ] as const
            ).map(([val, label]) => (
              <button
                key={val}
                type="button"
                onClick={() => {
                  setProvider(val);
                  setModel(MODEL_DEFAULTS[val]);
                }}
                className={`px-3 py-1.5 rounded-lg font-medium transition ${
                  provider === val
                    ? 'bg-indigo-600 text-white'
                    : 'bg-slate-800 text-slate-300 hover:bg-slate-700'
                }`}
              >
                {label}
              </button>
            ))}
          </div>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
          <div>
            <label className="block text-slate-300 mb-1">Model Name</label>
            <input
              type="text"
              value={model}
              onChange={(e) => setModel(e.target.value)}
              placeholder={MODEL_DEFAULTS[provider]}
              className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-white"
            />
          </div>

          <div>
            <label className="block text-slate-300 mb-1">
              {provider === 'ollama' ? 'Ollama Base URL' : 'Custom Base URL (optional)'}
            </label>
            <input
              type="text"
              value={baseUrl}
              onChange={(e) => setBaseUrl(e.target.value)}
              placeholder={
                provider === 'ollama'
                  ? 'http://host.docker.internal:11434/v1'
                  : provider === 'gemini'
                    ? 'https://generativelanguage.googleapis.com'
                    : 'https://api.openai.com/v1'
              }
              className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-white"
            />
          </div>

          <div>
            <label className="block text-slate-300 mb-1">
              API Key{' '}
              {settingsQuery.data?.has_api_key && (
                <span className="text-emerald-400 font-normal">(configured &amp; encrypted)</span>
              )}
            </label>
            <input
              type="password"
              value={apiKey}
              onChange={(e) => setApiKey(e.target.value)}
              placeholder={
                provider === 'ollama'
                  ? 'Not required for local Ollama'
                  : settingsQuery.data?.has_api_key
                    ? 'Leave blank to keep saved key'
                    : 'Paste API key...'
              }
              className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
            />
          </div>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-3 pt-1">
          {provider === 'gemini' ? (
            <label className="flex items-center gap-2 text-slate-300 cursor-pointer">
              <input
                type="checkbox"
                checked={grounding}
                onChange={(e) => setGrounding(e.target.checked)}
              />
              Enable Google Search Grounding (powers live schedule lookups in AED Mode D: Zero-Regex AI PPV/Sports Parser)
            </label>
          ) : (
            <span className="text-slate-500">
              {provider === 'ollama'
                ? 'Runs 100% locally via Ollama OpenAI-compatible API — zero external API cost.'
                : 'Works with OpenAI, OpenRouter, Groq, Together, or any OpenAI-compatible endpoint.'}
            </span>
          )}

          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => {
                setSettingsMsg(null);
                testConnMutation.mutate();
              }}
              disabled={testConnMutation.isPending}
              className="inline-flex items-center gap-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 px-3.5 py-2 font-medium text-emerald-300"
            >
              <Plug className="w-3.5 h-3.5" />
              {testConnMutation.isPending ? 'Testing...' : 'Test Connection'}
            </button>
            <button
              type="submit"
              disabled={saveSettingsMutation.isPending}
              className="rounded-lg bg-indigo-600 hover:bg-indigo-500 px-4 py-2 font-semibold text-white"
            >
              {saveSettingsMutation.isPending ? 'Saving...' : 'Save Settings'}
            </button>
          </div>
        </div>

        {settingsMsg && (
          <p className="rounded-lg border border-indigo-500/30 bg-indigo-500/10 px-3 py-2 text-indigo-200">
            {settingsMsg}
          </p>
        )}
      </form>

      {/* AI Smart EPG Auto-Mapper */}
      <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-5 space-y-4 text-xs">
        <div>
          <h3 className="text-sm font-semibold text-white flex items-center gap-2">
            <Sparkles className="w-4 h-4 text-amber-400" />
            AI Smart EPG Auto-Mapper
          </h3>
          <p className="text-slate-400 mt-0.5">
            Uses PostgreSQL trigram candidate retrieval + LLM semantic matching to resolve abbreviated or cryptic channel names (e.g. <code>UK | SKY SP ME 4K RAW</code> → <code>Sky Sports Main Event</code>) with dry-run review before committing.
          </p>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-4 gap-3 items-end">
          <div>
            <label className="block text-slate-300 mb-1">Target Layout</label>
            <select
              value={activeLayoutId}
              onChange={(e) => {
                setSelectedLayoutId(e.target.value);
                setScanResult(null);
              }}
              className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
            >
              {(layoutsQuery.data?.layouts ?? []).map((l) => (
                <option key={l.id} value={l.id}>
                  {l.name} ({l.channel_count} ch)
                </option>
              ))}
            </select>
          </div>

          <div>
            <label className="block text-slate-300 mb-1">
              Min Confidence: {Math.round(minConfidence * 100)}%
            </label>
            <input
              type="range"
              min={0.5}
              max={0.95}
              step={0.05}
              value={minConfidence}
              onChange={(e) => setMinConfidence(Number(e.target.value))}
              className="w-full accent-indigo-500"
            />
          </div>

          <div>
            <label className="block text-slate-300 mb-1">Max Unmapped Channels / Run</label>
            <select
              value={batchLimit}
              onChange={(e) => setBatchLimit(Number(e.target.value))}
              className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
            >
              <option value={15}>15 channels</option>
              <option value={30}>30 channels</option>
              <option value={50}>50 channels</option>
              <option value={100}>100 channels</option>
            </select>
          </div>

          <button
            type="button"
            disabled={!activeLayoutId || analyzeMutation.isPending}
            onClick={() => {
              setMapperMsg(null);
              analyzeMutation.mutate();
            }}
            className="inline-flex items-center justify-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-40 px-4 py-2 font-semibold text-white"
          >
            <Sparkles className="w-4 h-4" />
            {analyzeMutation.isPending ? 'Analyzing with AI...' : 'Analyze Unmapped (Dry Run)'}
          </button>
        </div>

        {mapperMsg && (
          <p className="rounded-lg border border-indigo-500/30 bg-indigo-500/10 px-3 py-2 text-indigo-200">
            {mapperMsg}
          </p>
        )}

        {/* Dry-Run Suggestions Review Table */}
        {scanResult && scanResult.suggestions.length > 0 && (
          <div className="space-y-3">
            <div className="overflow-auto rounded-lg border border-slate-800 bg-slate-950">
              <table className="w-full text-left text-xs">
                <thead className="bg-slate-900/80 text-[11px] uppercase text-slate-400">
                  <tr>
                    <th className="px-3 py-2 w-8">
                      <input
                        type="checkbox"
                        checked={approvedIds.size === scanResult.suggestions.length}
                        onChange={(e) => {
                          if (e.target.checked) {
                            setApprovedIds(new Set(scanResult.suggestions.map((s) => s.layout_channel_id)));
                          } else {
                            setApprovedIds(new Set());
                          }
                        }}
                      />
                    </th>
                    <th className="px-3 py-2">Unmapped Channel</th>
                    <th className="px-3 py-2">AI Suggested EPG</th>
                    <th className="px-3 py-2">Confidence</th>
                    <th className="px-3 py-2">AI Reasoning</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-900">
                  {scanResult.suggestions.map((s) => {
                    const checked = approvedIds.has(s.layout_channel_id);
                    const pct = Math.round(s.confidence * 100);
                    return (
                      <tr key={s.layout_channel_id} className={checked ? 'bg-indigo-500/5' : 'opacity-50'}>
                        <td className="px-3 py-2.5">
                          <input
                            type="checkbox"
                            checked={checked}
                            onChange={() => {
                              const next = new Set(approvedIds);
                              if (checked) next.delete(s.layout_channel_id);
                              else next.add(s.layout_channel_id);
                              setApprovedIds(next);
                            }}
                          />
                        </td>
                        <td className="px-3 py-2.5">
                          <div className="font-medium text-white">{s.channel_name}</div>
                          <div className="text-[11px] text-slate-500">{s.group_name} · {s.provider_raw_name}</div>
                        </td>
                        <td className="px-3 py-2.5">
                          <div className="font-medium text-emerald-300 flex items-center gap-1.5">
                            {s.epg_country && (
                              <span className="px-1.5 py-0.5 rounded bg-emerald-500/15 text-[10px] font-mono">
                                {s.epg_country}
                              </span>
                            )}
                            {s.epg_display_name}
                          </div>
                          <div className="font-mono text-[11px] text-indigo-400">{s.epg_xmltv_id}</div>
                        </td>
                        <td className="px-3 py-2.5">
                          <span
                            className={`inline-flex items-center gap-1 px-2 py-0.5 rounded font-semibold ${
                              pct >= 90
                                ? 'bg-emerald-500/15 text-emerald-300'
                                : pct >= 75
                                  ? 'bg-amber-500/15 text-amber-300'
                                  : 'bg-slate-800 text-slate-300'
                            }`}
                          >
                            <CheckCircle2 className="w-3 h-3" />
                            {pct}%
                          </span>
                        </td>
                        <td className="px-3 py-2.5 text-slate-300 max-w-md">{s.reason}</td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>

            <div className="flex flex-wrap items-center justify-between gap-3">
              <label className="flex items-center gap-2 text-slate-300 cursor-pointer">
                <input
                  type="checkbox"
                  checked={lockMappings}
                  onChange={(e) => setLockMappings(e.target.checked)}
                />
                Lock applied mappings (prevents standard auto-mapper from overwriting them)
              </label>

              <button
                type="button"
                disabled={approvedIds.size === 0 || applyMutation.isPending}
                onClick={() => applyMutation.mutate()}
                className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-500 disabled:opacity-40 px-4 py-2 font-semibold text-white"
              >
                <Check className="w-4 h-4" />
                {applyMutation.isPending ? 'Applying...' : `Apply ${approvedIds.size} Approved Match(es)`}
              </button>
            </div>
          </div>
        )}
      </div>

      {/* AI Guide Description Enricher & Translator */}
      <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-5 space-y-4 text-xs">
        <div>
          <h3 className="text-sm font-semibold text-white flex items-center gap-2">
            <Languages className="w-4 h-4 text-emerald-400" />
            AI Guide Enricher &amp; Translator
          </h3>
          <p className="text-slate-400 mt-0.5">
            Automatically fills sparse or missing TV guide descriptions &amp; genre categories, and optionally translates foreign-language EPG guides into your preferred language (with 7-day Redis caching).
          </p>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-4 gap-3 items-end">
          <label className="flex items-center gap-2 rounded-lg border border-slate-800 bg-slate-950 px-3 py-2 text-slate-200 cursor-pointer">
            <input
              type="checkbox"
              checked={fillMissing}
              onChange={(e) => setFillMissing(e.target.checked)}
            />
            Fill missing descriptions &amp; genres
          </label>

          <div>
            <label className="block text-slate-300 mb-1">Translate Guide To (optional)</label>
            <select
              value={targetLanguage}
              onChange={(e) => setTargetLanguage(e.target.value)}
              className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
            >
              <option value="">Keep Original Language</option>
              <option value="English">English</option>
              <option value="Spanish">Spanish</option>
              <option value="French">French</option>
              <option value="German">German</option>
              <option value="Portuguese">Portuguese</option>
              <option value="Italian">Italian</option>
              <option value="Arabic">Arabic</option>
            </select>
          </div>

          <div>
            <label className="block text-slate-300 mb-1">Max Programmes / Run</label>
            <select
              value={enrichLimit}
              onChange={(e) => setEnrichLimit(Number(e.target.value))}
              className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
            >
              <option value={15}>15 programmes</option>
              <option value={30}>30 programmes</option>
              <option value={60}>60 programmes</option>
              <option value={100}>100 programmes</option>
            </select>
          </div>

          <button
            type="button"
            disabled={!activeLayoutId || (!fillMissing && !targetLanguage) || enrichAnalyzeMutation.isPending}
            onClick={() => {
              setEnrichMsg(null);
              enrichAnalyzeMutation.mutate();
            }}
            className="inline-flex items-center justify-center gap-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-500 disabled:opacity-40 px-4 py-2 font-semibold text-white"
          >
            <Languages className="w-4 h-4" />
            {enrichAnalyzeMutation.isPending ? 'Processing Guide...' : 'Preview Enrichments (Dry Run)'}
          </button>
        </div>

        {enrichMsg && (
          <p className="rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-emerald-200">
            {enrichMsg}
          </p>
        )}

        {enrichResult && enrichResult.suggestions.length > 0 && (
          <div className="space-y-3">
            <div className="overflow-auto rounded-lg border border-slate-800 bg-slate-950">
              <table className="w-full text-left text-xs">
                <thead className="bg-slate-900/80 text-[11px] uppercase text-slate-400">
                  <tr>
                    <th className="px-3 py-2 w-8">
                      <input
                        type="checkbox"
                        checked={approvedEnrichIds.size === enrichResult.suggestions.length}
                        onChange={(e) => {
                          if (e.target.checked) {
                            setApprovedEnrichIds(new Set(enrichResult.suggestions.map((s) => s.programme_id)));
                          } else {
                            setApprovedEnrichIds(new Set());
                          }
                        }}
                      />
                    </th>
                    <th className="px-3 py-2">Channel &amp; Original</th>
                    <th className="px-3 py-2">AI Enriched / Translated</th>
                    <th className="px-3 py-2">Category</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-900">
                  {enrichResult.suggestions.map((s) => {
                    const checked = approvedEnrichIds.has(s.programme_id);
                    return (
                      <tr key={s.programme_id} className={checked ? 'bg-emerald-500/5' : 'opacity-50'}>
                        <td className="px-3 py-2.5">
                          <input
                            type="checkbox"
                            checked={checked}
                            onChange={() => {
                              const next = new Set(approvedEnrichIds);
                              if (checked) next.delete(s.programme_id);
                              else next.add(s.programme_id);
                              setApprovedEnrichIds(next);
                            }}
                          />
                        </td>
                        <td className="px-3 py-2.5 max-w-xs">
                          <div className="text-[10px] uppercase text-slate-500">{s.channel_name}</div>
                          <div className="font-medium text-slate-300">{s.old_title}</div>
                          <div className="text-[11px] text-slate-500 truncate">{s.old_description || '(no description)'}</div>
                        </td>
                        <td className="px-3 py-2.5 max-w-md">
                          <div className="font-semibold text-white">
                            {s.new_title}
                            {s.new_sub_title ? ` — ${s.new_sub_title}` : ''}
                          </div>
                          <div className="text-[11px] text-emerald-300">{s.new_description}</div>
                        </td>
                        <td className="px-3 py-2.5">
                          <span className="px-2 py-0.5 rounded bg-indigo-500/15 text-indigo-300 font-medium">
                            {s.new_category || 'General'}
                          </span>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>

            <div className="flex justify-end">
              <button
                type="button"
                disabled={approvedEnrichIds.size === 0 || enrichApplyMutation.isPending}
                onClick={() => enrichApplyMutation.mutate()}
                className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-500 disabled:opacity-40 px-4 py-2 font-semibold text-white"
              >
                <Check className="w-4 h-4" />
                {enrichApplyMutation.isPending
                  ? 'Applying...'
                  : `Apply ${approvedEnrichIds.size} Guide Update(s)`}
              </button>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
