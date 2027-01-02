import { useCallback, useEffect, useRef, useState } from 'react';
import { ExternalLink, Loader2, Pause, Play, RotateCcw, RotateCw } from 'lucide-react';
import { apiRequest, formatDuration } from '../../lib/api';
import { createVttBlobUrl } from '../../lib/srtToVtt';
import { useVaultStore } from '../../stores/useVaultStore';
import type { DriveType, NodeDTO } from '../../lib/types';
import { VideoControlsBar } from './VideoControlsBar';
import { VideoExternalFallback } from './VideoExternalFallback';
import { VideoStreamErrorView, VideoUnsupportedView } from './VideoPlayerStates';
import { probeStreamError } from './probeStreamError';
import { shouldIgnoreVideoKey, toggleVideoFullscreen } from './videoKeyHandler';
import {
  AUTO_EXT_KEY, EXT_PREF_KEY, SPEEDS, getCachedMediaSupport, hasDesktopBridge, probeMediaSupportOnce, type MediaSupportInfo,
} from './videoSupport';

interface VideoPlayerProps {
  node: NodeDTO; drive: DriveType; streamUrl?: string; externalStreamUrl?: string;
  onOpenExternal?: () => void; onRefreshTicket?: () => Promise<void> | void; onToggleHud?: () => void;
}
export function VideoPlayer({ node, drive, streamUrl: propStreamUrl, externalStreamUrl, onOpenExternal, onRefreshTicket, onToggleHud }: VideoPlayerProps) {
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const probeCtrlRef = useRef<AbortController | null>(null);
  const resumeTimeRef = useRef(0);
  const initialResumeAppliedRef = useRef(false);
  const ticketRefreshedRef = useRef(false);
  const [streamErrorMsg, setStreamErrorMsg] = useState<string | null>(null);
  const hudTimerRef = useRef<number | null>(null);
  const skipBadgeTimerRef = useRef<number | null>(null);
  const subSeqRef = useRef(0);
  const subFocusCloseRef = useRef<(() => void) | null>(null);
  const [hudOpen, setHudOpen] = useState(true);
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
  const [mediaSupport, setMediaSupport] = useState<MediaSupportInfo | null>(() => getCachedMediaSupport());
  const [probeDone, setProbeDone] = useState(() => getCachedMediaSupport() !== null || !hasDesktopBridge());
  const [preferExternal, setPreferExternal] = useState(() => typeof window !== 'undefined' && window.localStorage.getItem(EXT_PREF_KEY) === '1');
  const [autoLaunchExt, setAutoLaunchExt] = useState(() => typeof window !== 'undefined' && window.localStorage.getItem(AUTO_EXT_KEY) === '1');
  const [forceInline, setForceInline] = useState(false);
  const [skipBadge, setSkipBadge] = useState<'-10s' | '+10s' | null>(null);
  const lastVideoTapRef = useRef<{ time: number; side: 'left' | 'right' }>({ time: 0, side: 'right' });
  const markFilePickerOpened = useVaultStore((s) => s.markFilePickerOpened);
  const markFilePickerClosed = useVaultStore((s) => s.markFilePickerClosed);

  const scheduleHideHud = useCallback((isPlaying: boolean) => {
    if (hudTimerRef.current !== null) { window.clearTimeout(hudTimerRef.current); hudTimerRef.current = null; }
    if (isPlaying) { hudTimerRef.current = window.setTimeout(() => setHudOpen(false), 3000); }
  }, []);
  useEffect(() => () => {
    subSeqRef.current++;
    if (hudTimerRef.current !== null) window.clearTimeout(hudTimerRef.current);
    if (skipBadgeTimerRef.current !== null) window.clearTimeout(skipBadgeTimerRef.current);
    if (subFocusCloseRef.current) { window.removeEventListener('focus', subFocusCloseRef.current); subFocusCloseRef.current = null; }
    probeCtrlRef.current?.abort();
  }, []);
  useEffect(() => {
    const v = videoRef.current;
    return () => {
      probeCtrlRef.current?.abort();
      if (v) { v.pause(); v.removeAttribute('src'); v.load(); }
    };
  }, []);

  useEffect(() => {
    if (getCachedMediaSupport() || !hasDesktopBridge()) { setProbeDone(true); return; }
    let active = true;
    void probeMediaSupportOnce().then((info) => { if (active && info) setMediaSupport(info); }).finally(() => { if (active) setProbeDone(true); });
    return () => { active = false; };
  }, []);

  const isLinuxDesktop = mediaSupport?.os === 'linux';
  const blockInline = !forceInline && (isLinuxDesktop || preferExternal);
  const streamUrl = propStreamUrl ?? '';
  const effectiveStreamUrl = streamUrl && retryNonce > 0 ? `${streamUrl}${streamUrl.includes('?') ? '&' : '?'}r=${retryNonce}` : streamUrl;
  const extUrl = externalStreamUrl || streamUrl;

  useEffect(() => {
    setForceInline(false); setUnsupported(false); setStreamErrorMsg(null); setBuffering(true); setStalled(false); setRetryNonce(0); setHudOpen(true);
    initialResumeAppliedRef.current = false;
    resumeTimeRef.current = node.playback_pos_sec > 5 ? node.playback_pos_sec : 0; ticketRefreshedRef.current = false;
    setCurrentTime(0); setDuration(0); setBufferedEnd(0); setResumedBanner(node.playback_pos_sec > 5);
  }, [node.id]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (!buffering || unsupported) { setStalled(false); return; }
    const timer = window.setTimeout(() => setStalled(true), 5000);
    return () => window.clearTimeout(timer);
  }, [buffering, unsupported]);

  useEffect(() => () => { if (subUrl) URL.revokeObjectURL(subUrl); if (skipBadgeTimerRef.current !== null) window.clearTimeout(skipBadgeTimerRef.current); }, [subUrl]);

  useEffect(() => {
    if (!playing || blockInline) return;
    const id = window.setInterval(() => {
      const v = videoRef.current;
      if (!v || v.paused || !Number.isFinite(v.currentTime)) return;
      void apiRequest(`/api/v1/nodes/${encodeURIComponent(node.id)}/playback`, {
        method: 'PATCH', body: JSON.stringify({ drive, playback_pos_sec: Math.floor(v.currentTime) }),
      }).catch(() => undefined);
    }, 5000);
    return () => window.clearInterval(id);
  }, [drive, node.id, playing, blockInline]);

  const togglePlay = useCallback(() => { const v = videoRef.current; if (!v) return;
    if (v.paused) {
      void v.play().then(() => { setPlaying(true); scheduleHideHud(true); }).catch(() => setPlaying(false));
    } else { v.pause(); setPlaying(false); setHudOpen(true); scheduleHideHud(false); }
  }, [scheduleHideHud]);

  const seekBy = useCallback((delta: number) => {
    const v = videoRef.current;
    if (!v || !Number.isFinite(v.duration) || v.duration <= 0) return;
    const next = Math.max(0, Math.min(v.duration, v.currentTime + delta));
    v.currentTime = next; setCurrentTime(next);
    if (playing) scheduleHideHud(true);
  }, [playing, scheduleHideHud]);

  const seekTo = (time: number) => {
    const v = videoRef.current;
    if (!v || !Number.isFinite(time) || !Number.isFinite(v.duration) || v.duration <= 0) return;
    const clamped = Math.max(0, Math.min(v.duration, time));
    v.currentTime = clamped; setCurrentTime(clamped);
  };
  const toggleMute = useCallback(() => { const v = videoRef.current; if (!v) return; const next = !v.muted; v.muted = next; setMuted(next); }, []);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (shouldIgnoreVideoKey(e, blockInline)) return;
      const k = e.key.toLowerCase();
      if (e.code === 'Space' || k === 'k') { e.preventDefault(); togglePlay(); }
      else if (e.key === 'ArrowLeft' || k === 'j') { e.preventDefault(); seekBy(-10); }
      else if (e.key === 'ArrowRight' || k === 'l') { e.preventDefault(); seekBy(10); }
      else if (k === 'm') { e.preventDefault(); toggleMute(); }
      else if (k === 'f') { e.preventDefault(); toggleVideoFullscreen(videoRef.current); }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [blockInline, togglePlay, seekBy, toggleMute]);

  const handleVideoTap = (e: React.MouseEvent<HTMLVideoElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    const side: 'left' | 'right' = (e.clientX - rect.left) / Math.max(1, rect.width) < 0.45 ? 'left' : 'right';
    const now = Date.now();
    if (now - lastVideoTapRef.current.time < 280 && lastVideoTapRef.current.side === side) {
      const delta = side === 'left' ? -10 : 10;
      seekBy(delta);
      setSkipBadge(delta < 0 ? '-10s' : '+10s');
      if (skipBadgeTimerRef.current !== null) window.clearTimeout(skipBadgeTimerRef.current);
      skipBadgeTimerRef.current = window.setTimeout(() => { skipBadgeTimerRef.current = null; setSkipBadge(null); }, 550);
      lastVideoTapRef.current = { time: 0, side };
      return;
    }
    lastVideoTapRef.current = { time: now, side };
    setHudOpen((prev) => {
      const next = !prev;
      if (next && playing) scheduleHideHud(true);
      return next;
    });
    onToggleHud?.();
  };

  const handlePip = () => {
    const v = videoRef.current as (HTMLVideoElement & { requestPictureInPicture?: () => Promise<void> }) | null;
    if (!v || typeof v.requestPictureInPicture !== 'function') return;
    if (document.pictureInPictureElement) void document.exitPictureInPicture?.().catch(() => undefined);
    else void v.requestPictureInPicture().catch(() => undefined);
  };
  const canPip = typeof document !== 'undefined' && Boolean(document.pictureInPictureEnabled);
  const cycleSpeed = () => {
    const next = SPEEDS[(SPEEDS.indexOf(speed) + 1) % SPEEDS.length] ?? 1;
    setSpeed(next); if (videoRef.current) videoRef.current.playbackRate = next;
  };
  const loadSubtitle = async (e: React.ChangeEvent<HTMLInputElement>) => {
    markFilePickerClosed();
    const file = e.target.files?.[0]; if (!file) return;
    const seq = ++subSeqRef.current;
    try {
      const text = await file.text(); const nextUrl = createVttBlobUrl(text);
      if (seq !== subSeqRef.current) { URL.revokeObjectURL(nextUrl); return; }
      setSubUrl((prev) => { if (prev) URL.revokeObjectURL(prev); return nextUrl; });
    } catch { setStreamErrorMsg('Could not read subtitle file.'); }
  };

  if (!probeDone) return <div className="flex flex-col items-center justify-center gap-2 p-8 text-xs text-white/75"><Loader2 className="w-6 h-6 animate-spin motion-reduce:animate-none text-drive" /><span>Checking desktop video player...</span></div>;
  if (blockInline) {
    return (
      <VideoExternalFallback
        nodeId={node.id} name={node.name} sizeBytes={node.size_bytes} extUrl={extUrl} thumbUrl=""
        mediaSupport={mediaSupport} preferExternal={preferExternal} autoLaunchExt={autoLaunchExt}
        onTogglePreferExternal={(val) => { setPreferExternal(val); try { window.localStorage.setItem(EXT_PREF_KEY, val ? '1' : '0'); } catch { /* ignore */ } }}
        onToggleAutoLaunchExt={(val) => { setAutoLaunchExt(val); try { window.localStorage.setItem(AUTO_EXT_KEY, val ? '1' : '0'); } catch { /* ignore */ } }}
        onOpenExternal={onOpenExternal} onForceInline={() => setForceInline(true)}
      />
    );
  }
  if (!effectiveStreamUrl) return <div className="flex flex-col items-center justify-center gap-2 p-8 text-xs text-white/75"><Loader2 className="w-6 h-6 animate-spin motion-reduce:animate-none text-drive" /><span>Loading video stream...</span></div>;
  if (streamErrorMsg) return <VideoStreamErrorView message={streamErrorMsg} onRetry={() => { setStreamErrorMsg(null); setBuffering(true); setRetryNonce((n) => n + 1); }} />;
  if (unsupported) return <VideoUnsupportedView extUrl={extUrl} onOpenExternal={onOpenExternal} />;

  return (
    <div className="relative w-full h-full flex items-center justify-center bg-black min-h-0 overflow-hidden">
      {buffering && (
        <div className="absolute inset-0 z-10 flex flex-col items-center justify-center gap-2 text-xs text-white/80 pointer-events-none">
          <Loader2 className="w-7 h-7 animate-spin motion-reduce:animate-none text-drive" />
          <span>Buffering video...</span>
          {stalled && (
            <div className="pointer-events-auto mt-1 flex flex-wrap items-center justify-center gap-2">
              <button type="button" onClick={() => { setStalled(false); setBuffering(true); setRetryNonce((n) => n + 1); }} className="inline-flex items-center gap-1.5 min-h-[44px] sm:min-h-[36px] px-4 py-1.5 rounded-full bg-elevated border border-[var(--border-strong)] text-ink text-xs font-semibold">Retry</button>
              {onOpenExternal && <button type="button" onClick={onOpenExternal} className="inline-flex items-center gap-1.5 min-h-[44px] sm:min-h-[36px] px-4 py-1.5 rounded-full bg-drive text-canvas text-xs font-semibold"><ExternalLink className="w-3.5 h-3.5" /> Open in External Player</button>}
            </div>
          )}
        </div>
      )}
      <video
        ref={videoRef} src={effectiveStreamUrl} preload="metadata" autoPlay playsInline onClick={handleVideoTap}
        onLoadStart={() => setBuffering(true)} onWaiting={() => setBuffering(true)}
        onLoadedData={() => { setBuffering(false); setStalled(false); }}
        onCanPlay={() => { setBuffering(false); setStalled(false); }}
        onPlaying={() => { setBuffering(false); setStalled(false); setPlaying(true); scheduleHideHud(true); }}
        onTimeUpdate={(e) => { resumeTimeRef.current = e.currentTarget.currentTime; setCurrentTime(e.currentTarget.currentTime); }}
        onProgress={(e) => { const v = e.currentTarget; const b = v.buffered; for (let i = 0; i < b.length; i++) { if (b.start(i) <= v.currentTime + 0.5 && v.currentTime <= b.end(i)) { setBufferedEnd(b.end(i)); return; } } setBufferedEnd(v.currentTime); }}
        onLoadedMetadata={(e) => { const v = e.currentTarget; ticketRefreshedRef.current = false; setDuration(Number.isFinite(v.duration) ? v.duration : 0); const initialTarget = !initialResumeAppliedRef.current ? node.playback_pos_sec : 0; initialResumeAppliedRef.current = true; const target = resumeTimeRef.current > 5 ? resumeTimeRef.current : initialTarget; if (target > 5 && v.currentTime < 1) { v.currentTime = target; setCurrentTime(target); } if (v.readyState >= 2) { setBuffering(false); setStalled(false); } if (v.paused) void v.play().catch(() => setBuffering(false)); }}
        onPlay={() => { setPlaying(true); scheduleHideHud(true); }}
        onPause={(e) => { setPlaying(false); setHudOpen(true); scheduleHideHud(false); if (e.currentTarget.readyState >= 2) setBuffering(false); }}
        onError={() => {
          setBuffering(false); probeCtrlRef.current?.abort(); const ctrl = new AbortController(); probeCtrlRef.current = ctrl;
          void probeStreamError(effectiveStreamUrl, ctrl.signal, Boolean(onRefreshTicket && !ticketRefreshedRef.current)).then((kind) => {
            if (ctrl.signal.aborted) return;
            if (kind === 'refresh_ticket' && onRefreshTicket) {
              ticketRefreshedRef.current = true;
              void Promise.resolve(onRefreshTicket())
                .then(() => { if (!ctrl.signal.aborted) { setBuffering(true); setRetryNonce((n) => n + 1); } })
                .catch(() => { if (!ctrl.signal.aborted) setStreamErrorMsg('Failed to refresh stream ticket — Retry'); });
            }
            else if (kind === 'auth_locked') setStreamErrorMsg('Vault locked');
            else if (kind === 'not_found') setStreamErrorMsg('File not found on server');
            else if (kind === 'rate_limited') setStreamErrorMsg('Rate limited — please wait and retry');
            else if (kind === 'server_error') setStreamErrorMsg('Stream temporarily unavailable — Retry');
            else setUnsupported(true);
          });
        }}
        className="w-full h-full object-contain"
      >
        {subUrl && <track kind="subtitles" src={subUrl} srcLang="en" label="Loaded SRT" default />}
      </video>

      {!buffering && (
        <div className={`absolute inset-0 z-10 flex items-center justify-center gap-6 sm:gap-10 pointer-events-none transition-opacity duration-200 ${hudOpen ? 'opacity-100' : 'opacity-0'}`}>
          <button type="button" onClick={(e) => { e.stopPropagation(); seekBy(-10); }} aria-label="Back 10 seconds" className={`aero-media-pill w-12 h-12 rounded-full border border-white/15 text-white inline-flex flex-col items-center justify-center active:scale-95 ${hudOpen ? 'pointer-events-auto' : 'pointer-events-none'}`}>
            <RotateCcw className="w-5 h-5" />
          </button>
          <button type="button" onClick={(e) => { e.stopPropagation(); togglePlay(); }} aria-label={playing ? 'Pause' : 'Play'} className={`aero-media-pill w-16 h-16 rounded-full border border-white/25 text-white inline-flex items-center justify-center shadow-2xl active:scale-95 ${hudOpen ? 'pointer-events-auto' : 'pointer-events-none'}`}>
            {playing ? <Pause className="w-7 h-7 fill-current" /> : <Play className="w-7 h-7 fill-current ml-0.5" />}
          </button>
          <button type="button" onClick={(e) => { e.stopPropagation(); seekBy(10); }} aria-label="Forward 10 seconds" className={`aero-media-pill w-12 h-12 rounded-full border border-white/15 text-white inline-flex flex-col items-center justify-center active:scale-95 ${hudOpen ? 'pointer-events-auto' : 'pointer-events-none'}`}>
            <RotateCw className="w-5 h-5" />
          </button>
        </div>
      )}

      {skipBadge && (
        <span className={`absolute top-1/2 -translate-y-1/2 ${skipBadge === '-10s' ? 'left-8' : 'right-8'} z-20 px-3.5 py-2 rounded-full bg-black/75 border border-white/20 text-white text-sm font-mono font-semibold pointer-events-none`}>
          {skipBadge}
        </span>
      )}
      {resumedBanner && (
        <button type="button" onClick={() => setResumedBanner(false)} className="absolute top-16 left-3 z-20 px-2.5 py-1 rounded-full bg-black/75 border border-[var(--accent-drive-border)] text-[11px] font-mono text-drive tabular-nums">
          Resume at {formatDuration(node.playback_pos_sec)}
        </button>
      )}

      <VideoControlsBar
        visible={hudOpen} currentTime={currentTime} duration={duration} bufferedEnd={bufferedEnd}
        speed={speed} muted={muted} volume={volume} onSeekTo={seekTo} onToggleMute={toggleMute}
        onVolumeChange={(val) => { const v = videoRef.current; if (!v) return; v.volume = val; v.muted = val === 0; setVolume(val); setMuted(val === 0); }}
        onCycleSpeed={cycleSpeed}
        onOpenSubtitlePicker={() => {
          markFilePickerOpened();
          if (subFocusCloseRef.current) window.removeEventListener('focus', subFocusCloseRef.current);
          const onFocus = () => { subFocusCloseRef.current = null; markFilePickerClosed(); };
          subFocusCloseRef.current = onFocus;
          window.addEventListener('focus', onFocus, { once: true });
        }}
        onLoadSubtitle={loadSubtitle} onPip={canPip ? handlePip : undefined}
        onFullscreen={() => toggleVideoFullscreen(videoRef.current)}
      />
    </div>
  );
}
