import { useEffect, useRef, useState } from 'react';
import { AlertCircle, History, Loader2, Radio, Subtitles, Volume2, VolumeX, X } from 'lucide-react';
import { api } from '../../api/client';
import { loadHls, type HlsInstance } from '../../lib/hls';
import type { SubtitleTrack } from '../../types/api';

interface ChannelPlayerModalProps {
  layoutId?: string;
  channelId?: string;
  channelName: string;
  healthResolution?: string | null;
  catchup?: {
    startTime: string;
    durationMin: number;
    programmeTitle: string;
  };
  directStream?: {
    streamUrl: string;
    isHls: boolean;
    subtitles?: SubtitleTrack[];
  };
  onClose: () => void;
}

export function ChannelPlayerModal({
  layoutId,
  channelId,
  channelName,
  healthResolution,
  catchup,
  directStream,
  onClose,
}: ChannelPlayerModalProps) {
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [muted, setMuted] = useState(false);
  const [streamInfo, setStreamInfo] = useState<{ isHls: boolean; levelRes?: string }>({
    isHls: false,
  });

  useEffect(() => {
    let cancelled = false;
    let hls: HlsInstance | null = null;

    async function boot() {
      setLoading(true);
      setError(null);
      try {
        const res = directStream
          ? { stream_url: directStream.streamUrl, is_hls: directStream.isHls }
          : catchup
            ? await api.catchupChannel(layoutId!, channelId!, catchup.startTime, catchup.durationMin)
            : await api.previewChannel(layoutId!, channelId!);
        if (cancelled) return;
        setStreamInfo({ isHls: res.is_hls });

        const video = videoRef.current;
        if (!video) return;

        const Hls = res.is_hls ? (await loadHls()).default : null;
        if (Hls?.isSupported()) {
          hls = new Hls({
            enableWorker: true,
            lowLatencyMode: true,
            backBufferLength: 30,
          });
          hls.loadSource(res.stream_url);
          hls.attachMedia(video);

          hls.on(Hls.Events.MANIFEST_PARSED, (_evt, data) => {
            if (cancelled) return;
            const topLevel = data.levels?.[data.levels.length - 1];
            if (topLevel && topLevel.height) {
              setStreamInfo({ isHls: true, levelRes: `${topLevel.height}p` });
            }
            setLoading(false);
            video.play().catch(() => {
              // Autoplay blocked by browser; mute and retry
              video.muted = true;
              setMuted(true);
              video.play().catch(() => {});
            });
          });

          hls.on(Hls.Events.ERROR, (_evt, data) => {
            if (cancelled) return;
            if (data.fatal) {
              setLoading(false);
              setError(
                data.type === Hls.ErrorTypes.NETWORK_ERROR
                  ? 'Upstream stream unreachable or returned a network error.'
                  : 'Unable to decode this stream in browser (may require an IPTV player like TiviMate/VLC).',
              );
              hls?.destroy();
              hls = null;
            }
          });
        } else {
          // Native HLS (Safari) or direct MP4/MPEG-TS stream
          video.src = res.stream_url;
          video.onloadedmetadata = () => {
            if (cancelled) return;
            setLoading(false);
            video.play().catch(() => {
              video.muted = true;
              setMuted(true);
              video.play().catch(() => {});
            });
          };
          video.onerror = () => {
            if (cancelled) return;
            setLoading(false);
            setError(
              'Browser cannot play this raw stream format directly. Most HLS (.m3u8) streams work here; raw MPEG-TS feeds play best in TiviMate or VLC.',
            );
          };
        }
      } catch (err) {
        if (!cancelled) {
          setLoading(false);
          setError(err instanceof Error ? err.message : 'Failed to initialize stream preview');
        }
      }
    }

    boot();

    return () => {
      cancelled = true;
      if (hls) {
        hls.destroy();
        hls = null;
      }
      if (videoRef.current) {
        videoRef.current.pause();
        videoRef.current.removeAttribute('src');
        videoRef.current.load();
      }
    };
  }, [layoutId, channelId, catchup?.startTime, catchup?.durationMin, directStream?.streamUrl, directStream?.isHls]);

  const toggleMute = () => {
    if (!videoRef.current) return;
    const next = !muted;
    videoRef.current.muted = next;
    setMuted(next);
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 backdrop-blur-sm p-4"
      onClick={onClose}
    >
      <div
        className="w-full max-w-4xl rounded-xl border border-slate-800 bg-slate-950 shadow-2xl overflow-hidden"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between px-4 py-3 border-b border-slate-800 bg-slate-900/80">
          <div className="flex items-center gap-2.5 min-w-0">
            {catchup ? (
              <span className="inline-flex items-center gap-1 rounded-full bg-amber-500/15 border border-amber-500/30 px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wider text-amber-300">
                <History className="w-3 h-3" />
                Catch-Up Archive
              </span>
            ) : (
              <span className="inline-flex items-center gap-1 rounded-full bg-rose-500/15 border border-rose-500/30 px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wider text-rose-300">
                <Radio className="w-3 h-3 animate-pulse" />
                Live Preview
              </span>
            )}
            <h3 className="text-sm font-semibold text-white truncate">
              {catchup ? `${channelName} — ${catchup.programmeTitle}` : channelName}
            </h3>
            {(streamInfo.levelRes || healthResolution) && (
              <span className="rounded bg-indigo-500/20 border border-indigo-500/30 px-1.5 py-0.5 text-[10px] font-mono text-indigo-300">
                {streamInfo.levelRes || healthResolution}
              </span>
            )}
            {(directStream?.subtitles?.length ?? 0) > 0 && (
              <span className="inline-flex items-center gap-1 rounded bg-emerald-500/20 border border-emerald-500/30 px-1.5 py-0.5 text-[10px] font-semibold text-emerald-300">
                <Subtitles className="w-3 h-3" />
                {directStream?.subtitles?.length} CC Track{(directStream?.subtitles?.length ?? 0) > 1 ? 's' : ''}
              </span>
            )}
          </div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={toggleMute}
              className="p-1.5 rounded-lg text-slate-400 hover:text-white hover:bg-slate-800"
              title={muted ? 'Unmute' : 'Mute'}
            >
              {muted ? <VolumeX className="w-4 h-4" /> : <Volume2 className="w-4 h-4" />}
            </button>
            <button
              type="button"
              onClick={onClose}
              className="p-1.5 rounded-lg text-slate-400 hover:text-white hover:bg-slate-800"
              title="Close player"
            >
              <X className="w-4 h-4" />
            </button>
          </div>
        </div>

        <div className="relative aspect-video bg-black flex items-center justify-center">
          <video
            ref={videoRef}
            controls
            playsInline
            crossOrigin="anonymous"
            className="w-full h-full object-contain"
          >
            {(directStream?.subtitles ?? []).map((sub, idx) => (
              <track
                key={sub.id}
                kind="subtitles"
                src={sub.vtt_url}
                srcLang={sub.language}
                label={sub.language_name}
                default={idx === 0}
              />
            ))}
          </video>

          {loading && !error && (
            <div className="absolute inset-0 flex flex-col items-center justify-center bg-black/70 text-slate-300 gap-2">
              <Loader2 className="w-7 h-7 animate-spin text-indigo-400" />
              <span className="text-xs">Connecting via encrypted StreamForge proxy...</span>
            </div>
          )}

          {error && (
            <div className="absolute inset-0 flex flex-col items-center justify-center bg-slate-950/90 p-6 text-center max-w-md mx-auto">
              <AlertCircle className="w-8 h-8 text-rose-400 mb-2" />
              <p className="text-sm font-medium text-white mb-1">Stream Preview Unavailable</p>
              <p className="text-xs text-slate-400 leading-relaxed">{error}</p>
            </div>
          )}
        </div>

        <div className="px-4 py-2.5 bg-slate-900/50 border-t border-slate-800 flex items-center justify-between text-[11px] text-slate-400">
          <span>Proxied through AES-256-GCM signed URL — upstream provider credentials never leave the server.</span>
          <span className="font-mono text-slate-500">{streamInfo.isHls ? 'HLS (.m3u8)' : 'Direct Stream'}</span>
        </div>
      </div>
    </div>
  );
}
