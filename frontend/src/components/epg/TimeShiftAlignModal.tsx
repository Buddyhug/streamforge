import { useEffect, useMemo, useRef, useState } from 'react';
import { Check, Clock, Loader2, Radio, X } from 'lucide-react';
import { useMutation } from '@tanstack/react-query';
import { api } from '../../api/client';
import { loadHls, type HlsInstance } from '../../lib/hls';
import type { GuideChannel } from '../../types/api';

interface TimeShiftAlignModalProps {
  layoutId: string;
  channel: GuideChannel;
  onClose: () => void;
  onSaved: () => void;
}

const PRESET_OFFSETS = [-180, -120, -60, -30, 0, 30, 60, 120, 180];

function formatTime(ms: number): string {
  return new Date(ms).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
}

export function TimeShiftAlignModal({
  layoutId,
  channel,
  onClose,
  onSaved,
}: TimeShiftAlignModalProps) {
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const [offsetMin, setOffsetMin] = useState<number>(channel.epg_time_offset_min);
  const [loadingVideo, setLoadingVideo] = useState(true);
  const [videoErr, setVideoErr] = useState<string | null>(null);

  const saveMutation = useMutation({
    mutationFn: () =>
      api.updateLayoutChannel(layoutId, channel.id, {
        epg_time_offset_min: offsetMin,
      }),
    onSuccess: () => {
      onSaved();
      onClose();
    },
  });

  useEffect(() => {
    let cancelled = false;
    let hls: HlsInstance | null = null;

    async function load() {
      setLoadingVideo(true);
      setVideoErr(null);
      try {
        const res = await api.previewChannel(layoutId, channel.id);
        if (cancelled) return;
        const video = videoRef.current;
        if (!video) return;

        const Hls = res.is_hls ? (await loadHls()).default : null;
        if (Hls?.isSupported()) {
          hls = new Hls({ enableWorker: true, lowLatencyMode: true });
          hls.loadSource(res.stream_url);
          hls.attachMedia(video);
          hls.on(Hls.Events.MANIFEST_PARSED, () => {
            if (cancelled) return;
            setLoadingVideo(false);
            video.muted = true;
            video.play().catch(() => {});
          });
          hls.on(Hls.Events.ERROR, (_e, data) => {
            if (data.fatal && !cancelled) {
              setLoadingVideo(false);
              setVideoErr('Live preview unavailable for this stream format (you can still adjust offset below).');
            }
          });
        } else {
          video.src = res.stream_url;
          video.muted = true;
          video.onloadedmetadata = () => {
            if (!cancelled) {
              setLoadingVideo(false);
              video.play().catch(() => {});
            }
          };
          video.onerror = () => {
            if (!cancelled) {
              setLoadingVideo(false);
              setVideoErr('Stream format not playable in browser — adjust offset using your IPTV player clock.');
            }
          };
        }
      } catch {
        if (!cancelled) {
          setLoadingVideo(false);
          setVideoErr('Could not load live stream preview.');
        }
      }
    }

    load();
    return () => {
      cancelled = true;
      hls?.destroy();
    };
  }, [layoutId, channel.id]);

  // Delta relative to the already-shifted programmes returned by /guide
  const deltaMs = (offsetMin - channel.epg_time_offset_min) * 60_000;
  const nowMs = Date.now();

  const shiftedList = useMemo(() => {
    return channel.programmes
      .map((p) => {
        const startMs = new Date(p.start_time).getTime() + deltaMs;
        const stopMs = new Date(p.stop_time).getTime() + deltaMs;
        return {
          ...p,
          startMs,
          stopMs,
          onNow: startMs <= nowMs && stopMs > nowMs,
        };
      })
      .filter((p) => p.stopMs > nowMs - 60 * 60_000)
      .slice(0, 6);
  }, [channel.programmes, deltaMs, nowMs]);

  const onNowProg = shiftedList.find((p) => p.onNow);

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 backdrop-blur-sm p-4"
      onClick={onClose}
    >
      <div
        className="w-full max-w-4xl rounded-2xl border border-slate-700 bg-slate-900 overflow-hidden shadow-2xl"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between px-5 py-3.5 border-b border-slate-800">
          <div className="flex items-center gap-2">
            <Clock className="w-5 h-5 text-amber-400" />
            <div>
              <h3 className="text-sm font-bold text-white">
                Live Time-Shift Alignment — {channel.custom_name}
              </h3>
              <p className="text-[11px] text-slate-400">
                Compare what is airing on screen with the EPG schedule and click an offset until they match.
              </p>
            </div>
          </div>
          <button type="button" onClick={onClose} className="text-slate-400 hover:text-white">
            <X className="w-5 h-5" />
          </button>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-2 gap-4 p-5">
          {/* Left: Live Video */}
          <div className="space-y-2">
            <div className="flex items-center gap-1.5 text-xs font-semibold text-slate-300">
              <Radio className="w-3.5 h-3.5 text-rose-400 animate-pulse" />
              Live Feed (Muted Preview)
            </div>
            <div className="relative aspect-video rounded-xl overflow-hidden border border-slate-800 bg-black flex items-center justify-center">
              <video ref={videoRef} controls muted playsInline className="w-full h-full object-contain" />
              {loadingVideo && !videoErr && (
                <div className="absolute inset-0 flex items-center justify-center bg-black/70">
                  <Loader2 className="w-6 h-6 animate-spin text-indigo-400" />
                </div>
              )}
              {videoErr && (
                <div className="absolute inset-0 flex items-center justify-center bg-slate-950/90 p-4 text-center text-xs text-slate-400">
                  {videoErr}
                </div>
              )}
            </div>
          </div>

          {/* Right: Offset Picker + Live Schedule Preview */}
          <div className="space-y-3">
            <div className="space-y-1.5">
              <div className="flex items-center justify-between text-xs">
                <span className="font-semibold text-slate-300">Time-Shift Offset (minutes)</span>
                <span className="font-mono text-amber-300 font-bold">
                  {offsetMin > 0 ? `+${offsetMin}m` : `${offsetMin}m`}
                </span>
              </div>
              <div className="flex flex-wrap gap-1.5">
                {PRESET_OFFSETS.map((val) => (
                  <button
                    key={val}
                    type="button"
                    onClick={() => setOffsetMin(val)}
                    className={`rounded-md px-2 py-1 text-[11px] font-mono border transition ${
                      offsetMin === val
                        ? 'border-amber-400 bg-amber-500/20 text-amber-200 font-bold'
                        : 'border-slate-800 bg-slate-950 text-slate-300 hover:border-slate-600'
                    }`}
                  >
                    {val > 0 ? `+${val}` : val}
                  </button>
                ))}
              </div>
            </div>

            {/* Highlighted ON NOW */}
            <div className="rounded-xl border border-indigo-500/40 bg-indigo-950/40 p-3 space-y-1">
              <div className="text-[10px] font-bold uppercase tracking-wider text-indigo-300">
                ON NOW AT {offsetMin > 0 ? `+${offsetMin}m` : `${offsetMin}m`}
              </div>
              {onNowProg ? (
                <>
                  <div className="text-sm font-bold text-white">{onNowProg.display_title}</div>
                  <div className="text-[11px] font-mono text-indigo-200">
                    {formatTime(onNowProg.startMs)} – {formatTime(onNowProg.stopMs)}
                  </div>
                </>
              ) : (
                <div className="text-xs text-slate-400">No programme airing right now at this offset.</div>
              )}
            </div>

            {/* Upcoming Preview List */}
            <div className="space-y-1 max-h-40 overflow-y-auto pr-1">
              {shiftedList.map((p) => (
                <div
                  key={`${p.id}-${p.start_time}`}
                  className={`flex items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-[11px] border ${
                    p.onNow
                      ? 'border-indigo-500/40 bg-indigo-500/15 text-white'
                      : 'border-slate-800/80 bg-slate-950/60 text-slate-400'
                  }`}
                >
                  <span className="truncate font-medium">{p.title}</span>
                  <span className="font-mono shrink-0">
                    {formatTime(p.startMs)}–{formatTime(p.stopMs)}
                  </span>
                </div>
              ))}
            </div>
          </div>
        </div>

        <div className="flex justify-end gap-2 px-5 py-3 border-t border-slate-800 bg-slate-950/50">
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg bg-slate-800 px-3.5 py-1.5 text-xs text-slate-300"
          >
            Cancel
          </button>
          <button
            type="button"
            onClick={() => saveMutation.mutate()}
            disabled={saveMutation.isPending}
            className="inline-flex items-center gap-1.5 rounded-lg bg-amber-600 hover:bg-amber-500 px-4 py-1.5 text-xs font-semibold text-white"
          >
            <Check className="w-3.5 h-3.5" />
            {saveMutation.isPending ? 'Saving...' : `Save Offset (${offsetMin > 0 ? `+${offsetMin}m` : `${offsetMin}m`})`}
          </button>
        </div>
      </div>
    </div>
  );
}
