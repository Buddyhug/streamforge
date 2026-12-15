import { useMemo, useState } from 'react';
import { useMutation, useQuery } from '@tanstack/react-query';
import { Check, Loader2, MapPin, Search, Sparkles, Tv, X } from 'lucide-react';
import { api } from '../../api/client';
import type { RegionalGroupResult } from '../../types/api';

interface RegionalGroupModalProps {
  layoutId: string;
  layoutName: string;
  onClose: () => void;
  onCreated: (message: string) => void;
}

export function RegionalGroupModal({
  layoutId,
  layoutName,
  onClose,
  onCreated,
}: RegionalGroupModalProps) {
  const [mode, setMode] = useState<'region' | 'state'>('region');
  const [selectedRegionId, setSelectedRegionId] = useState('tristate');
  const [selectedStates, setSelectedStates] = useState<string[]>(['NY', 'NJ', 'CT']);
  const [stateSearch, setStateSearch] = useState('');
  const [customGroupName, setCustomGroupName] = useState('');
  const [startingNumber, setStartingNumber] = useState(2);
  const [includeLocals, setIncludeLocals] = useState(true);
  const [includeRegionalSports, setIncludeRegionalSports] = useState(true);
  const [autoMapEPG, setAutoMapEPG] = useState(true);
  const [preview, setPreview] = useState<RegionalGroupResult | null>(null);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);

  const regionsQuery = useQuery({
    queryKey: ['regions'],
    queryFn: api.listRegions,
  });

  const allRegions = regionsQuery.data?.regions ?? [];
  const regionPresets = useMemo(() => allRegions.filter((r) => r.kind === 'region'), [allRegions]);
  const statePresets = useMemo(() => {
    const q = stateSearch.trim().toLowerCase();
    return allRegions.filter(
      (r) =>
        r.kind === 'state' &&
        (!q || r.name.toLowerCase().includes(q) || r.states.some((s) => s.toLowerCase().includes(q))),
    );
  }, [allRegions, stateSearch]);

  const toggleState = (code: string) => {
    setPreview(null);
    setSelectedStates((prev) =>
      prev.includes(code) ? prev.filter((c) => c !== code) : [...prev, code],
    );
  };

  const buildPayload = (dryRun: boolean) => ({
    ...(mode === 'region' ? { region_id: selectedRegionId } : { states: selectedStates }),
    group_name: customGroupName.trim() || undefined,
    starting_number: startingNumber,
    include_locals: includeLocals,
    include_regional_sports: includeRegionalSports,
    auto_map_epg: autoMapEPG,
    dry_run: dryRun,
  });

  const runMutation = useMutation({
    mutationFn: (dryRun: boolean) => api.createRegionalGroup(layoutId, buildPayload(dryRun)),
    onSuccess: (res) => {
      setErrorMsg(null);
      if (res.dry_run) {
        setPreview(res);
      } else {
        onCreated(
          `Created "${res.group_name}" with ${res.total_channels_added ?? 0} regional channels (${res.local_channels_added ?? 0} locals + ${res.regional_sports_added ?? 0} regional sports, ${res.epg_newly_mapped ?? 0} EPG auto-mapped).`,
        );
        onClose();
      }
    },
    onError: (err) => setErrorMsg((err as Error).message),
  });

  const canRun = mode === 'region' ? Boolean(selectedRegionId) : selectedStates.length > 0;

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4">
      <div className="w-full max-w-3xl max-h-[90vh] flex flex-col rounded-xl border border-slate-700 bg-slate-900 shadow-2xl overflow-hidden">
        {/* Header */}
        <div className="flex items-center justify-between border-b border-slate-800 px-5 py-4">
          <div className="flex items-center gap-2.5">
            <div className="h-8 w-8 rounded-lg bg-emerald-500/20 border border-emerald-500/40 flex items-center justify-center text-emerald-300">
              <MapPin className="w-4 h-4" />
            </div>
            <div>
              <h2 className="text-sm font-bold text-white">
                Add Regional / State Programming — {layoutName}
              </h2>
              <p className="text-xs text-slate-400">
                Build an auto-syncing local broadcast group (ABC, CBS, FOX, NBC, CW, PBS + Regional Sports) filtered to your region or state.
              </p>
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-800 hover:text-white"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        {/* Body */}
        <div className="flex-1 overflow-y-auto p-5 space-y-5">
          {/* Mode Tabs */}
          <div className="grid grid-cols-2 gap-2">
            <button
              type="button"
              onClick={() => {
                setMode('region');
                setPreview(null);
              }}
              className={`rounded-lg border px-3 py-2.5 text-left transition ${
                mode === 'region'
                  ? 'border-emerald-500 bg-emerald-500/15 text-white'
                  : 'border-slate-700 bg-slate-950/60 text-slate-300 hover:border-slate-600'
              }`}
            >
              <div className="text-xs font-semibold">By US Region</div>
              <div className="text-[11px] text-slate-400">
                Tri-State Area (NY/NJ/CT), East Coast, Northeast, Midwest, South, West Coast
              </div>
            </button>
            <button
              type="button"
              onClick={() => {
                setMode('state');
                setPreview(null);
              }}
              className={`rounded-lg border px-3 py-2.5 text-left transition ${
                mode === 'state'
                  ? 'border-emerald-500 bg-emerald-500/15 text-white'
                  : 'border-slate-700 bg-slate-950/60 text-slate-300 hover:border-slate-600'
              }`}
            >
              <div className="text-xs font-semibold">By State (Single or Multi-Select)</div>
              <div className="text-[11px] text-slate-400">
                Pick 1 state (e.g., New York or Florida) or any custom combination of states
              </div>
            </button>
          </div>

          {/* Region Picker */}
          {mode === 'region' ? (
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
              {regionPresets.map((reg) => {
                const active = selectedRegionId === reg.id;
                return (
                  <button
                    key={reg.id}
                    type="button"
                    onClick={() => {
                      setSelectedRegionId(reg.id);
                      setPreview(null);
                    }}
                    className={`rounded-lg border p-3 text-left transition ${
                      active
                        ? 'border-emerald-500 bg-emerald-500/10'
                        : 'border-slate-800 bg-slate-950/60 hover:border-slate-700'
                    }`}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-xs font-semibold text-white">{reg.name}</span>
                      {active && <Check className="w-3.5 h-3.5 text-emerald-400 shrink-0" />}
                    </div>
                    <p className="text-[11px] text-slate-400 mt-1">{reg.description}</p>
                    {reg.sports_hint && (
                      <p className="text-[10px] text-emerald-300/80 mt-1">
                        RSNs: {reg.sports_hint}
                      </p>
                    )}
                  </button>
                );
              })}
            </div>
          ) : (
            <div className="space-y-2.5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="relative flex-1 min-w-[200px]">
                  <Search className="w-3.5 h-3.5 text-slate-400 absolute left-3 top-2.5" />
                  <input
                    type="text"
                    value={stateSearch}
                    onChange={(e) => setStateSearch(e.target.value)}
                    placeholder="Filter states (e.g. New York, NJ, Florida, TX)..."
                    className="w-full rounded-lg border border-slate-700 bg-slate-950 pl-8 pr-3 py-1.5 text-xs text-white focus:border-emerald-500 focus:outline-none"
                  />
                </div>
                <div className="flex items-center gap-1.5 text-[11px]">
                  <span className="text-slate-400">Selected:</span>
                  <span className="font-semibold text-emerald-300">
                    {selectedStates.length > 0 ? selectedStates.join(', ') : 'None'}
                  </span>
                  {selectedStates.length > 0 && (
                    <button
                      type="button"
                      onClick={() => {
                        setSelectedStates([]);
                        setPreview(null);
                      }}
                      className="text-rose-400 hover:underline ml-1"
                    >
                      Clear
                    </button>
                  )}
                </div>
              </div>

              <div className="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 gap-1.5 max-h-52 overflow-y-auto pr-1">
                {statePresets.map((st) => {
                  const code = st.states[0];
                  const active = selectedStates.includes(code);
                  return (
                    <button
                      key={st.id}
                      type="button"
                      onClick={() => toggleState(code)}
                      className={`rounded-md border px-2.5 py-1.5 text-left text-xs transition flex items-center justify-between ${
                        active
                          ? 'border-emerald-500 bg-emerald-500/20 text-white font-medium'
                          : 'border-slate-800 bg-slate-950/60 text-slate-300 hover:border-slate-700'
                      }`}
                    >
                      <span className="truncate">{st.name}</span>
                      {active && <Check className="w-3 h-3 text-emerald-400 shrink-0 ml-1" />}
                    </button>
                  );
                })}
              </div>
            </div>
          )}

          {/* Options */}
          <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-3.5 space-y-3">
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div>
                <label className="block text-[11px] font-medium text-slate-300 mb-1">
                  Custom Group Name (Optional)
                </label>
                <input
                  type="text"
                  value={customGroupName}
                  onChange={(e) => setCustomGroupName(e.target.value)}
                  placeholder="Auto-named from region/state..."
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-white focus:border-emerald-500 focus:outline-none"
                />
              </div>
              <div>
                <label className="block text-[11px] font-medium text-slate-300 mb-1">
                  Starting Channel Number
                </label>
                <input
                  type="number"
                  min={1}
                  value={startingNumber}
                  onChange={(e) => setStartingNumber(Number(e.target.value) || 2)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-white focus:border-emerald-500 focus:outline-none"
                />
              </div>
            </div>

            <div className="flex flex-wrap gap-4 text-xs text-slate-200">
              <label className="flex items-center gap-2 cursor-pointer">
                <input
                  type="checkbox"
                  checked={includeLocals}
                  onChange={(e) => {
                    setIncludeLocals(e.target.checked);
                    setPreview(null);
                  }}
                  className="rounded border-slate-600 bg-slate-900 text-emerald-500"
                />
                Include Local Broadcasts (ABC, CBS, FOX, NBC, CW, PBS, Spectrum)
              </label>
              <label className="flex items-center gap-2 cursor-pointer">
                <input
                  type="checkbox"
                  checked={includeRegionalSports}
                  onChange={(e) => {
                    setIncludeRegionalSports(e.target.checked);
                    setPreview(null);
                  }}
                  className="rounded border-slate-600 bg-slate-900 text-emerald-500"
                />
                Include Regional Sports (MSG, SNY, YES, NESN, MASN, etc.)
              </label>
              <label className="flex items-center gap-2 cursor-pointer">
                <input
                  type="checkbox"
                  checked={autoMapEPG}
                  onChange={(e) => setAutoMapEPG(e.target.checked)}
                  className="rounded border-slate-600 bg-slate-900 text-emerald-500"
                />
                Auto-Map Local EPG Immediately
              </label>
            </div>
          </div>

          {errorMsg && (
            <div className="rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-xs text-rose-200">
              {errorMsg}
            </div>
          )}

          {/* Dry-Run Preview */}
          {preview && (
            <div className="rounded-lg border border-emerald-500/30 bg-emerald-500/5 p-3.5 space-y-2.5">
              <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                <span className="font-semibold text-emerald-300 flex items-center gap-1.5">
                  <Tv className="w-3.5 h-3.5" />
                  Preview: {preview.total_channels_found ?? 0} Channels Matched for &ldquo;{preview.group_name}&rdquo;
                </span>
                <span className="text-[11px] text-slate-400">
                  {preview.local_channels_found ?? 0} locals · {preview.regional_sports_found ?? 0} regional sports
                </span>
              </div>

              {preview.sample.length > 0 && (
                <div className="max-h-40 overflow-y-auto divide-y divide-slate-800/70 rounded border border-slate-800 bg-slate-950/70 text-[11px]">
                  {preview.sample.map((ch) => (
                    <div key={ch.id} className="px-2.5 py-1.5 flex items-center justify-between gap-2">
                      <span className="text-slate-200 truncate">{ch.raw_name}</span>
                      <span
                        className={`px-1.5 py-0.5 rounded text-[10px] shrink-0 ${
                          ch.kind === 'regional_sports'
                            ? 'bg-amber-500/20 text-amber-300'
                            : 'bg-sky-500/20 text-sky-300'
                        }`}
                      >
                        {ch.kind === 'regional_sports' ? 'Regional Sports' : ch.category || 'Local'}
                      </span>
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}
        </div>

        {/* Footer */}
        <div className="flex items-center justify-end gap-2 border-t border-slate-800 px-5 py-3.5 bg-slate-950/60">
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg border border-slate-700 px-3.5 py-2 text-xs text-slate-300 hover:bg-slate-800"
          >
            Cancel
          </button>
          <button
            type="button"
            disabled={!canRun || runMutation.isPending}
            onClick={() => runMutation.mutate(true)}
            className="inline-flex items-center gap-1.5 rounded-lg border border-emerald-500/40 bg-emerald-500/10 px-4 py-2 text-xs font-semibold text-emerald-300 hover:bg-emerald-500/20 disabled:opacity-50"
          >
            {runMutation.isPending ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Search className="w-3.5 h-3.5" />}
            Preview Channels
          </button>
          <button
            type="button"
            disabled={!canRun || runMutation.isPending}
            onClick={() => runMutation.mutate(false)}
            className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 px-4 py-2 text-xs font-semibold text-white hover:bg-emerald-500 disabled:opacity-50"
          >
            {runMutation.isPending ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Sparkles className="w-3.5 h-3.5" />}
            Create Auto-Sync Regional Group
          </button>
        </div>
      </div>
    </div>
  );
}
