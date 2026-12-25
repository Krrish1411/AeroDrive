import { useCallback, useEffect, useRef, useState } from 'react';
import { ExternalLink, Loader2 } from 'lucide-react';
import { apiRequest, buildStreamUrl, buildThumbUrl, formatDuration } from '../../lib/api';
import { createVttBlobUrl } from '../../lib/srtToVtt';
import { useVaultStore } from '../../stores/useVaultStore';
import type { DriveType, NodeDTO } from '../../lib/types';
import { VideoControlsBar } from './VideoControlsBar';
import { VideoExternalFallback } from './VideoExternalFallback';

interface MediaSupportInfo {
  os: string;
  has_external_player: boolean;
  external_player: string;
  has_inline_h264: boolean;
  hint: string;
}

const SPEEDS = [0.75, 1, 1.25, 1.5, 2];
const EXT_PREF_KEY = 'aerodrive_desktop_external_video';
const AUTO_EXT_KEY = 'aerodrive_desktop_auto_launch_video';
let cachedMediaSupport: MediaSupportInfo | null = null;
const hasDesktopBridge = () =>
  typeof (window as unknown as {
    go?: { main?: { DesktopBridge?: { ProbeMediaSupport?: () => Promise<MediaSupportInfo> } } };
  }).go?.main?.DesktopBridge?.ProbeMediaSupport === 'function';

interface VideoPlayerProps {
  node: NodeDTO; drive: DriveType; streamUrl?: string; externalStreamUrl?: string;
  onOpenExternal?: () => void; onToggleHud?: () => void;
}
export function VideoPlayer({ node, drive, streamUrl: propStreamUrl, externalStreamUrl, onOpenExternal, onToggleHud }: VideoPlayerProps) {
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const [playing, setPlaying] = useState(false);
  const [speed, setSpeed] = useState(1);
  const [currentTime, setCurrentTime] = useState(0);
  const [duration, setDuration] = useState(0);
  const [bufferedEnd, setBufferedEnd] = useState(0);
  const [muted, setMuted] = useState(false);
  const [volume, setVolume] = useState(1);
  const [subUrl, setSubUrl] = useState<string | null>(null);
  const [unsupported, setUnsupported] = useState(false);
  const [buffering, setBuffering] = useState(true);
  const [stalled, setStalled] = useState(false);
  const [retryNonce, setRetryNonce] = useState(0);
  const [resumedBanner, setResumedBanner] = useState(node.playback_pos_sec > 5);
  const [mediaSupport, setMediaSupport] = useState<MediaSupportInfo | null>(cachedMediaSupport);
  const [probeDone, setProbeDone] = useState(() => cachedMediaSupport !== null || !hasDesktopBridge());
  const [preferExternal, setPreferExternal] = useState(() => typeof window !== 'undefined' && window.localStorage.getItem(EXT_PREF_KEY) === '1');
  const [autoLaunchExt, setAutoLaunchExt] = useState(() => typeof window !== 'undefined' && window.localStorage.getItem(AUTO_EXT_KEY) === '1');
  const [forceInline, setForceInline] = useState(false);
  const markFilePickerOpened = useVaultStore((s) => s.markFilePickerOpened);
  const markFilePickerClosed = useVaultStore((s) => s.markFilePickerClosed);

  useEffect(() => {
    if (cachedMediaSupport) { setProbeDone(true); return; }
    const probe = (window as unknown as {
      go?: { main?: { DesktopBridge?: { ProbeMediaSupport?: () => Promise<MediaSupportInfo> } } };
    }).go?.main?.DesktopBridge?.ProbeMediaSupport;
    if (typeof probe !== 'function') { setProbeDone(true); return; }
    let active = true;
    void probe()
      .then((info) => { cachedMediaSupport = info; if (active) setMediaSupport(info); })
      .catch(() => undefined)
      .finally(() => { if (active) setProbeDone(true); });
    return () => { active = false; };
  }, []);

  // On Linux Desktop (WebKitGTK), NEVER auto-mount <video> (prevents Wayland/GStreamer GTK freeze).
  const isLinuxDesktop = mediaSupport?.os === 'linux';
  const blockInline = !forceInline && (isLinuxDesktop || preferExternal);

  const streamUrl = propStreamUrl || buildStreamUrl(drive, node.id);
  const effectiveStreamUrl = retryNonce > 0 ? `${streamUrl}${streamUrl.includes('?') ? '&' : '?'}r=${retryNonce}` : streamUrl;
  const extUrl = externalStreamUrl || streamUrl;

  useEffect(() => {
    setUnsupported(false); setBuffering(true); setStalled(false); setRetryNonce(0);
    setCurrentTime(0); setDuration(0); setBufferedEnd(0); setResumedBanner(node.playback_pos_sec > 5);
  }, [node.id, node.playback_pos_sec]);

  useEffect(() => {
    if (!buffering || unsupported) { setStalled(false); return; }
    const timer = window.setTimeout(() => setStalled(true), 5000);
    return () => window.clearTimeout(timer);
  }, [buffering, unsupported]);

  useEffect(() => () => { if (subUrl) URL.revokeObjectURL(subUrl); }, [subUrl]);

  useEffect(() => {
    const id = window.setInterval(() => {
      const v = videoRef.current;
      if (!v || v.paused || !Number.isFinite(v.currentTime)) return;
      void apiRequest(`/api/v1/nodes/${encodeURIComponent(node.id)}/playback`, {
        method: 'PATCH',
        body: JSON.stringify({ drive, playback_pos_sec: Math.floor(v.currentTime) }),
      }).catch(() => undefined);
    }, 5000);
    return () => window.clearInterval(id);
  }, [drive, node.id]);

  const togglePlay = useCallback(() => {
    const v = videoRef.current; if (!v) return;
    if (v.paused) { void v.play().catch(() => setPlaying(false)); setPlaying(true); }
    else { v.pause(); setPlaying(false); }
  }, []);
  const seekBy = useCallback((delta: number) => {
    const v = videoRef.current; if (!v) return;
    const next = Math.max(0, Math.min(v.duration || Infinity, v.currentTime + delta));
    v.currentTime = next; setCurrentTime(next);
  }, []);
  const seekTo = (time: number) => { if (videoRef.current) { videoRef.current.currentTime = time; setCurrentTime(time); } };
  const toggleMute = useCallback(() => {
    const v = videoRef.current; if (!v) return;
    const next = !v.muted; v.muted = next; setMuted(next);
  }, []);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const tag = (e.target as HTMLElement | null)?.tagName;
      if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return;
      const k = e.key.toLowerCase();
      if (e.code === 'Space' || k === 'k') { e.preventDefault(); togglePlay(); }
      else if (e.key === 'ArrowLeft' || k === 'j') { e.preventDefault(); seekBy(-10); }
      else if (e.key === 'ArrowRight' || k === 'l') { e.preventDefault(); seekBy(10); }
      else if (k === 'm') { e.preventDefault(); toggleMute(); }
      else if (k === 'f') { e.preventDefault(); void videoRef.current?.requestFullscreen?.(); }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [togglePlay, seekBy, toggleMute]);

  const handleVolumeChange = (val: number) => {
    const v = videoRef.current; if (!v) return;
    v.volume = val; v.muted = val === 0; setVolume(val); setMuted(val === 0);
  };
  const cycleSpeed = () => {
    const next = SPEEDS[(SPEEDS.indexOf(speed) + 1) % SPEEDS.length] ?? 1;
    setSpeed(next); if (videoRef.current) videoRef.current.playbackRate = next;
  };
  const loadSubtitle = async (e: React.ChangeEvent<HTMLInputElement>) => {
    markFilePickerClosed();
    const file = e.target.files?.[0]; if (!file) return;
    const text = await file.text();
    if (subUrl) URL.revokeObjectURL(subUrl);
    setSubUrl(createVttBlobUrl(text));
  };

  if (!probeDone) {
    return (
      <div className="flex flex-col items-center justify-center gap-2 p-8 text-xs text-white/75">
        <Loader2 className="w-6 h-6 animate-spin text-drive" />
        <span>Checking desktop video player...</span>
      </div>
    );
  }

  if (blockInline) {
    return (
      <VideoExternalFallback
        name={node.name} sizeBytes={node.size_bytes} extUrl={extUrl} thumbUrl={buildThumbUrl(drive, node.id)}
        mediaSupport={mediaSupport} preferExternal={preferExternal} autoLaunchExt={autoLaunchExt}
        onTogglePreferExternal={(val) => { setPreferExternal(val); try { window.localStorage.setItem(EXT_PREF_KEY, val ? '1' : '0'); } catch { /* ignore */ } }}
        onToggleAutoLaunchExt={(val) => { setAutoLaunchExt(val); try { window.localStorage.setItem(AUTO_EXT_KEY, val ? '1' : '0'); } catch { /* ignore */ } }}
        onOpenExternal={onOpenExternal} onForceInline={() => setForceInline(true)}
      />
    );
  }
  if (unsupported) {
    return (
      <div className="p-8 text-center space-y-4">
        <p className="text-sm font-medium text-ink">This codec (e.g. MKV / HEVC / AC3) is not supported by the built-in web player.</p>
        {onOpenExternal ? (
          <button type="button" onClick={onOpenExternal} className="inline-flex items-center gap-2 min-h-[46px] px-5 rounded-xl bg-drive text-canvas font-semibold text-sm">
            <ExternalLink className="w-4 h-4" /> Open in VLC / External Player
          </button>
        ) : (
          <a href={`vlc://${extUrl}`} className="inline-flex items-center gap-2 min-h-[46px] px-5 rounded-xl bg-drive text-canvas font-semibold text-sm">
            <ExternalLink className="w-4 h-4" /> Open in VLC / External Player
          </a>
        )}
      </div>
    );
  }

  return (
    <div className="w-full h-full flex flex-col justify-center bg-black min-h-0">
      <div className="relative flex-1 min-h-0 w-full bg-black flex items-center justify-center">
        {buffering && (
          <div className="absolute inset-0 z-10 flex flex-col items-center justify-center gap-2 text-xs text-slate-300 pointer-events-none">
            <Loader2 className="w-6 h-6 animate-spin text-drive" />
            <span>Buffering video...</span>
            {stalled && (
              <div className="pointer-events-auto mt-1 flex flex-wrap items-center justify-center gap-2">
                <button
                  type="button"
                  onClick={() => { setStalled(false); setBuffering(true); setRetryNonce((n) => n + 1); }}
                  className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-full bg-elevated border border-[var(--border-strong)] text-ink text-xs font-semibold"
                >
                  Retry
                </button>
                {onOpenExternal && (
                  <button
                    type="button"
                    onClick={onOpenExternal}
                    className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-full bg-drive text-canvas text-xs font-semibold"
                  >
                    <ExternalLink className="w-3.5 h-3.5" /> Open in External Player
                  </button>
                )}
              </div>
            )}
          </div>
        )}
        <video
          ref={videoRef}
          src={effectiveStreamUrl}
          preload="auto"
          autoPlay
          playsInline
          onClick={onToggleHud}
          onLoadStart={() => setBuffering(true)}
          onWaiting={() => setBuffering(true)}
          onLoadedData={() => { setBuffering(false); setStalled(false); }}
          onCanPlay={() => { setBuffering(false); setStalled(false); }}
          onPlaying={() => { setBuffering(false); setStalled(false); }}
          onTimeUpdate={(e) => setCurrentTime(e.currentTarget.currentTime)}
          onProgress={(e) => {
            const b = e.currentTarget.buffered;
            if (b.length > 0) setBufferedEnd(b.end(b.length - 1));
          }}
          onLoadedMetadata={(e) => {
            const v = e.currentTarget;
            setDuration(Number.isFinite(v.duration) ? v.duration : 0);
            if (node.playback_pos_sec > 5 && v.currentTime < 1) {
              v.currentTime = node.playback_pos_sec;
              setCurrentTime(node.playback_pos_sec);
            }
            if (v.readyState >= 2) {
              setBuffering(false);
              setStalled(false);
            }
            if (v.paused) {
              void v.play().catch(() => {
                // Autoplay blocked by WebView policy: stop spinner so user can tap Play.
                setBuffering(false);
              });
            }
          }}
          onPlay={() => setPlaying(true)}
          onPause={(e) => { setPlaying(false); if (e.currentTarget.readyState >= 2) setBuffering(false); }}
          onError={() => {
            setBuffering(false);
            setUnsupported(true);
          }}
          className="w-full h-full max-h-[calc(100dvh-11rem)] object-contain"
        >
          {subUrl && <track kind="subtitles" src={subUrl} srcLang="en" label="Loaded SRT" default />}
        </video>

        {resumedBanner && (
          <button
            type="button"
            onClick={() => setResumedBanner(false)}
            className="absolute top-3 left-3 px-2.5 py-1 rounded-full bg-black/75 border border-[var(--accent-drive-border)] text-[11px] font-mono text-drive tabular-nums"
          >
            Resume at {formatDuration(node.playback_pos_sec)}
          </button>
        )}
      </div>

      <VideoControlsBar
        playing={playing} currentTime={currentTime} duration={duration} bufferedEnd={bufferedEnd}
        speed={speed} muted={muted} volume={volume} onTogglePlay={togglePlay} onSeekBy={seekBy}
        onSeekTo={seekTo} onToggleMute={toggleMute} onVolumeChange={handleVolumeChange} onCycleSpeed={cycleSpeed}
        onOpenSubtitlePicker={() => { markFilePickerOpened(); window.addEventListener('focus', () => markFilePickerClosed(), { once: true }); }}
        onLoadSubtitle={loadSubtitle} onFullscreen={() => void videoRef.current?.requestFullscreen?.()}
      />
    </div>
  );
}
