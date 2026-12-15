import { useState } from 'react';
import { useMutation } from '@tanstack/react-query';
import { Settings, X } from 'lucide-react';
import { api } from '../../api/client';
import type { EPGFormatConfig, Layout } from '../../types/api';

interface LayoutSettingsModalProps {
  layout: Layout;
  onClose: () => void;
  onSaved: () => void;
}

const DEFAULT_CFG: EPGFormatConfig = {
  two_line_title: false,
  title_template: '{{title}}',
  second_line_template: '{{episode_num}} - {{sub_title}}',
  prepend_live_tag: false,
  prepend_new_tag: false,
};

export function LayoutSettingsModal({ layout, onClose, onSaved }: LayoutSettingsModalProps) {
  const initialCfg: EPGFormatConfig = {
    ...DEFAULT_CFG,
    ...(layout.epg_format_config ?? {}),
  };

  const [name, setName] = useState(layout.name);
  const [daysPast, setDaysPast] = useState(layout.epg_days_past);
  const [daysFuture, setDaysFuture] = useState(layout.epg_days_future);
  const [cfg, setCfg] = useState<EPGFormatConfig>(initialCfg);
  const [fillGaps, setFillGaps] = useState(Boolean(layout.fill_epg_gaps));
  const [gapFillerTitle, setGapFillerTitle] = useState(
    layout.gap_filler_title || 'Programming Info Unavailable',
  );

  const saveMutation = useMutation({
    mutationFn: () =>
      api.updateLayout(layout.id, {
        name,
        epg_days_past: daysPast,
        epg_days_future: daysFuture,
        epg_format_config: cfg,
        fill_epg_gaps: fillGaps,
        gap_filler_title: gapFillerTitle.trim() || 'Programming Info Unavailable',
      }),
    onSuccess: () => {
      onSaved();
      onClose();
    },
  });

  const renderSample = (tmpl: string) =>
    tmpl
      .replaceAll('{{title}}', 'Monday Night Football')
      .replaceAll('{{sub_title}}', 'Bills vs Chiefs')
      .replaceAll('{{episode_num}}', 'S02E05')
      .replaceAll('{{category}}', 'Sports')
      .replaceAll('{{rating}}', 'TV-G')
      .replaceAll('{{live_tag}}', '[LIVE]')
      .replaceAll('{{new_tag}}', '[NEW]')
      .trim();

  const previewLine1 = `${cfg.prepend_live_tag ? '[LIVE] ' : ''}${cfg.prepend_new_tag ? '[NEW] ' : ''}${renderSample(cfg.title_template || '{{title}}')}`;
  const previewLine2 = cfg.two_line_title ? renderSample(cfg.second_line_template) : '';

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4">
      <div className="w-full max-w-xl rounded-2xl border border-slate-700 bg-slate-900 p-5 space-y-4">
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2">
            <Settings className="w-5 h-5 text-amber-400" />
            <h3 className="text-base font-bold text-white">Layout &amp; Two-Line EPG Settings</h3>
          </div>
          <button type="button" onClick={onClose} className="text-slate-400 hover:text-white">
            <X className="w-5 h-5" />
          </button>
        </div>

        <div className="space-y-3 text-xs">
          <div>
            <label className="block text-slate-300 mb-1">Layout Name</label>
            <input
              type="text"
              value={name}
              onChange={(e) => setName(e.target.value)}
              className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
            />
          </div>

          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="block text-slate-300 mb-1">EPG Days Past</label>
              <input
                type="number"
                min={0}
                max={14}
                value={daysPast}
                onChange={(e) => setDaysPast(Number(e.target.value))}
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
              />
            </div>
            <div>
              <label className="block text-slate-300 mb-1">EPG Days Future</label>
              <input
                type="number"
                min={1}
                max={14}
                value={daysFuture}
                onChange={(e) => setDaysFuture(Number(e.target.value))}
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
              />
            </div>
          </div>

          <div className="rounded-lg border border-slate-800 bg-slate-950 p-3 space-y-3">
            <div className="flex flex-wrap gap-4">
              <label className="flex items-center gap-2 text-white font-medium">
                <input
                  type="checkbox"
                  checked={cfg.two_line_title}
                  onChange={(e) => setCfg({ ...cfg, two_line_title: e.target.checked })}
                />
                Enable Two-Line Program Titles
              </label>
              <label className="flex items-center gap-2 text-slate-300">
                <input
                  type="checkbox"
                  checked={cfg.prepend_live_tag}
                  onChange={(e) => setCfg({ ...cfg, prepend_live_tag: e.target.checked })}
                />
                Prepend [LIVE]
              </label>
              <label className="flex items-center gap-2 text-slate-300">
                <input
                  type="checkbox"
                  checked={cfg.prepend_new_tag}
                  onChange={(e) => setCfg({ ...cfg, prepend_new_tag: e.target.checked })}
                />
                Prepend [NEW]
              </label>
            </div>

            <div>
              <label className="block text-slate-400 mb-1">Line 1 Template</label>
              <input
                type="text"
                value={cfg.title_template}
                onChange={(e) => setCfg({ ...cfg, title_template: e.target.value })}
                className="w-full rounded border border-slate-700 bg-slate-900 px-2.5 py-1.5 font-mono text-white"
              />
            </div>

            {cfg.two_line_title && (
              <div>
                <label className="block text-slate-400 mb-1">Line 2 Template</label>
                <input
                  type="text"
                  value={cfg.second_line_template}
                  onChange={(e) => setCfg({ ...cfg, second_line_template: e.target.value })}
                  className="w-full rounded border border-slate-700 bg-slate-900 px-2.5 py-1.5 font-mono text-white"
                />
              </div>
            )}

            <p className="text-[11px] text-slate-500">
              Variables: {'{{title}}'}, {'{{sub_title}}'}, {'{{episode_num}}'}, {'{{category}}'}, {'{{rating}}'}, {'{{live_tag}}'}, {'{{new_tag}}'}
            </p>

            <div className="rounded border border-indigo-500/30 bg-indigo-950/30 p-2.5">
              <div className="text-[10px] uppercase tracking-wider text-indigo-400 mb-1">
                Live Guide Title Preview
              </div>
              <div className="font-medium text-white whitespace-pre-line">
                {previewLine1}
                {previewLine2 ? `\n${previewLine2}` : ''}
              </div>
            </div>
          </div>

          <div className="rounded-lg border border-slate-800 bg-slate-950 p-3 space-y-2.5">
            <label className="flex items-center gap-2 text-white font-medium cursor-pointer">
              <input
                type="checkbox"
                checked={fillGaps}
                onChange={(e) => setFillGaps(e.target.checked)}
              />
              Smart EPG Gap-Filling (eliminate blank &quot;No Information&quot; holes)
            </label>
            <p className="text-[11px] text-slate-500">
              Automatically fills uncovered guide gaps (15m+) with clean 2-hour blocks after merging each channel&apos;s primary and optional secondary fallback EPG.
            </p>
            {fillGaps && (
              <div>
                <label className="block text-slate-400 mb-1">Gap Filler Block Title</label>
                <input
                  type="text"
                  value={gapFillerTitle}
                  onChange={(e) => setGapFillerTitle(e.target.value)}
                  className="w-full rounded border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-white"
                />
              </div>
            )}
          </div>
        </div>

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
            {saveMutation.isPending ? 'Saving...' : 'Save Settings'}
          </button>
        </div>
      </div>
    </div>
  );
}
