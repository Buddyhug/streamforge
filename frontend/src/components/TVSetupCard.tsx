import { useEffect, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { QRCodeSVG } from 'qrcode.react';
import {
  Check,
  Copy,
  Globe,
  Loader2,
  QrCode,
  Radio,
  ShieldCheck,
  Smartphone,
  Tv,
  Wifi,
} from 'lucide-react';
import { api } from '../api/client';

interface TVSetupCardProps {
  isAdmin: boolean;
}

export function TVSetupCard({ isAdmin }: TVSetupCardProps) {
  const qc = useQueryClient();
  const [baseUrlInput, setBaseUrlInput] = useState('');
  const [qrMode, setQrMode] = useState<'web' | 'm3u' | 'xc' | 'xmltv'>('web');
  const [copiedKey, setCopiedKey] = useState<string | null>(null);
  const [saveMsg, setSaveMsg] = useState<string | null>(null);
  const [showRemoteGuide, setShowRemoteGuide] = useState(false);

  const setupQuery = useQuery({
    queryKey: ['tv-setup'],
    queryFn: api.getTVSetup,
    refetchInterval: 5000,
  });

  useEffect(() => {
    if (setupQuery.data && !baseUrlInput) {
      setBaseUrlInput(setupQuery.data.public_base_url);
    }
  }, [setupQuery.data, baseUrlInput]);

  const updateBaseUrlMut = useMutation({
    mutationFn: (url: string) => api.updatePublicBaseURL(url),
    onSuccess: (res) => {
      setSaveMsg(res.message);
      setBaseUrlInput(res.public_base_url);
      void qc.invalidateQueries({ queryKey: ['tv-setup'] });
    },
    onError: (err) => setSaveMsg(`Error: ${(err as Error).message}`),
  });

  const copyText = (key: string, val: string) => {
    void navigator.clipboard.writeText(val);
    setCopiedKey(key);
    setTimeout(() => setCopiedKey(null), 1800);
  };

  const data = setupQuery.data;
  if (!data) {
    return null;
  }

  const qrValue =
    qrMode === 'web'
      ? data.public_base_url
      : qrMode === 'm3u'
        ? data.m3u_url
        : qrMode === 'xmltv'
          ? data.xmltv_url
          : `${data.xc_server_url}\nUser: ${data.xc_username}\nPass: ${data.xc_password}`;

  const tuner = data.shared_tuner;

  return (
    <div className="rounded-xl border border-indigo-500/30 bg-slate-900/80 p-5 space-y-5">
      {/* Header + Live Shared-Tuner Multiplexer Telemetry */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h2 className="text-base font-bold text-white flex items-center gap-2">
            <Tv className="w-5 h-5 text-indigo-400" />
            Easy TV Setup, QR Codes &amp; Shared-Tuner Multiplexer
          </h2>
          <p className="text-xs text-slate-400 mt-0.5">
            Connect TiviMate, UHF, IPTV Smarters, Kodi, or VLC in seconds — and share 1 upstream connection across multiple TVs watching the same live channel.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2 text-xs">
          <div className="rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-1.5">
            <div className="text-emerald-300 font-semibold flex items-center gap-1.5">
              <Radio className="w-3.5 h-3.5" />
              Shared Tuners: {tuner.active_tuners} upstream · {tuner.total_viewers} viewers
            </div>
            <div className="text-[11px] text-emerald-200/75">
              {tuner.connections_saved} provider connection{tuner.connections_saved === 1 ? '' : 's'} saved live
              {data.proxy_streams ? ' (Proxy/Shared Mode ON)' : ' (Enable Proxy Streams in Users to share tuners)'}
            </div>
          </div>
        </div>
      </div>

      {/* Live Shared-Tuner Active Channels */}
      {tuner.streams.length > 0 && (
        <div className="flex flex-wrap gap-2">
          {tuner.streams.map((st) => (
            <div
              key={st.stream_key}
              className="rounded-lg border border-emerald-500/30 bg-slate-950/80 px-3 py-1.5 text-xs flex items-center gap-2"
            >
              <span className="h-2 w-2 rounded-full bg-emerald-400 animate-pulse" />
              <span className="text-white font-medium">{st.channel_name}</span>
              <span className="text-emerald-300 font-semibold">{st.viewers} TVs</span>
              <span className="text-slate-500 font-mono text-[10px]">
                {(st.bytes_relayed / (1024 * 1024)).toFixed(1)} MB
              </span>
            </div>
          ))}
        </div>
      )}

      {/* Main 2-Column Grid: LAN/Base URL + Copyable Credentials | Scannable QR Code */}
      <div className="grid grid-cols-1 lg:grid-cols-3 gap-5">
        <div className="lg:col-span-2 space-y-4">
          {/* Live Public / LAN Server Address Editor */}
          {isAdmin && (
            <div className="rounded-lg border border-slate-800 bg-slate-950/70 p-3.5 space-y-2.5">
              <div className="flex items-center justify-between gap-2">
                <label className="text-xs font-semibold text-white flex items-center gap-1.5">
                  <Wifi className="w-3.5 h-3.5 text-sky-400" />
                  TV / Remote Server Address (Live — No Restart Needed)
                </label>
                <button
                  type="button"
                  onClick={() => setShowRemoteGuide((v) => !v)}
                  className="text-[11px] text-indigo-300 hover:underline flex items-center gap-1"
                >
                  <Globe className="w-3 h-3" />
                  {showRemoteGuide ? 'Hide Remote Access Guide' : 'Watch Away From Home (Cloudflare / Tailscale)'}
                </button>
              </div>

              <div className="flex flex-wrap gap-2">
                <input
                  type="text"
                  value={baseUrlInput}
                  onChange={(e) => setBaseUrlInput(e.target.value)}
                  placeholder="http://192.168.1.50:8080  or  https://tv.yourdomain.com"
                  className="flex-1 min-w-[220px] rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs font-mono text-white focus:border-indigo-500 focus:outline-none"
                />
                <button
                  type="button"
                  onClick={() => updateBaseUrlMut.mutate(baseUrlInput)}
                  disabled={updateBaseUrlMut.isPending}
                  className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3.5 py-1.5 text-xs font-semibold text-white disabled:opacity-50"
                >
                  {updateBaseUrlMut.isPending ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Check className="w-3.5 h-3.5" />}
                  Apply Live
                </button>
              </div>

              {data.detected_lan_ips.length > 0 && (
                <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
                  <span className="text-slate-400">Detected IPs:</span>
                  {data.detected_lan_ips.map((ip) => (
                    <button
                      key={ip}
                      type="button"
                      onClick={() => {
                        const candidate = `http://${ip}:8080`;
                        setBaseUrlInput(candidate);
                        updateBaseUrlMut.mutate(candidate);
                      }}
                      className="rounded-md border border-slate-700 bg-slate-900 hover:border-sky-500 px-2 py-0.5 font-mono text-sky-300"
                    >
                      http://{ip}:8080
                    </button>
                  ))}
                </div>
              )}

              {saveMsg && (
                <div className="text-[11px] text-emerald-300 bg-emerald-500/10 border border-emerald-500/30 rounded px-2.5 py-1.5">
                  {saveMsg}
                </div>
              )}

              {showRemoteGuide && (
                <div className="rounded-lg border border-sky-500/30 bg-sky-500/10 p-3 text-[11px] text-sky-100 space-y-1.5">
                  <div className="font-semibold text-sky-300 flex items-center gap-1.5">
                    <ShieldCheck className="w-3.5 h-3.5" />
                    Zero-Port-Forwarding Remote Access Options
                  </div>
                  <p>
                    <strong>1. Cloudflare Tunnel (Built into docker-compose.yml):</strong> Create a free tunnel in Cloudflare Zero Trust pointing to <code className="text-white">http://frontend:80</code>, set <code className="text-white">CLOUDFLARE_TUNNEL_TOKEN=...</code> in <code className="text-white">.env</code>, run <code className="text-white">docker compose --profile tunnel up -d</code>, then paste your <code className="text-white">https://tv.yourdomain.com</code> URL above!
                  </p>
                  <p>
                    <strong>2. Tailscale (Private Mesh VPN):</strong> Install Tailscale on this machine and your Apple TV / Fire TV / phone, then paste your Tailscale IP (e.g. <code className="text-white">http://100.x.y.z:8080</code>) above.
                  </p>
                </div>
              )}
            </div>
          )}

          {/* Ready-to-Copy Credentials & URLs */}
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5 text-xs">
            {[
              { key: 'xc_url', label: 'Xtream Codes Server URL', val: data.xc_server_url },
              { key: 'xc_user', label: 'XC Username', val: data.xc_username },
              { key: 'xc_pass', label: 'XC Password', val: data.xc_password },
              { key: 'layout', label: 'Active TV Layout', val: data.assigned_layout_name || 'No layout assigned' },
              { key: 'm3u', label: 'Trimmed M3U8 Playlist URL', val: data.m3u_url },
              { key: 'xmltv', label: 'Trimmed XMLTV EPG URL', val: data.xmltv_url },
            ].map((row) => (
              <div
                key={row.key}
                className="rounded-lg border border-slate-800 bg-slate-950/60 px-3 py-2 flex items-center justify-between gap-2"
              >
                <div className="min-w-0">
                  <div className="text-[10px] uppercase tracking-wider text-slate-500">{row.label}</div>
                  <div className="font-mono text-[11px] text-slate-200 truncate">{row.val}</div>
                </div>
                <button
                  type="button"
                  onClick={() => copyText(row.key, row.val)}
                  className="shrink-0 rounded-md bg-slate-800 hover:bg-slate-700 p-1.5 text-slate-300"
                  title={`Copy ${row.label}`}
                >
                  {copiedKey === row.key ? <Check className="w-3.5 h-3.5 text-emerald-400" /> : <Copy className="w-3.5 h-3.5" />}
                </button>
              </div>
            ))}
          </div>
        </div>

        {/* QR Code Panel */}
        <div className="rounded-xl border border-slate-800 bg-slate-950/80 p-4 flex flex-col items-center justify-between gap-3">
          <div className="w-full flex items-center justify-between text-xs">
            <span className="font-semibold text-white flex items-center gap-1.5">
              <QrCode className="w-4 h-4 text-indigo-400" />
              Scan on Phone / TV
            </span>
            <Smartphone className="w-3.5 h-3.5 text-slate-500" />
          </div>

          <div className="flex gap-1 w-full bg-slate-900 p-1 rounded-lg text-[10px]">
            {(
              [
                ['web', 'Safari / Web'],
                ['m3u', 'M3U URL'],
                ['xc', 'XC Login'],
                ['xmltv', 'XMLTV'],
              ] as const
            ).map(([k, lbl]) => (
              <button
                key={k}
                type="button"
                onClick={() => setQrMode(k)}
                className={`flex-1 rounded-md py-1 font-medium transition ${
                  qrMode === k ? 'bg-indigo-600 text-white' : 'text-slate-400 hover:text-white'
                }`}
              >
                {lbl}
              </button>
            ))}
          </div>

          <div className="bg-white p-3 rounded-xl shadow-inner">
            <QRCodeSVG value={qrValue} size={156} level="M" />
          </div>

          <p className="text-[11px] text-center text-slate-400">
            {qrMode === 'web' ? (
              <>
                Scan with your phone camera to open the <strong>Watch Portal</strong> right in Safari / Chrome!
              </>
            ) : (
              <>
                Copy or scan inside <strong>UHF</strong>, <strong>TiviMate</strong>, <strong>VLC</strong>, or <strong>IPTV Smarters</strong>.
              </>
            )}
          </p>
        </div>
      </div>
    </div>
  );
}
