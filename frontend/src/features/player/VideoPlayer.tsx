import { useEffect, useRef, useState } from 'react';
import { ExternalLink, Loader2 } from 'lucide-react';
import { apiRequest, buildStreamUrl, formatDuration } from '../../lib/api';
import { createVttBlobUrl } from '../../lib/srtToVtt';
import { useVaultStore } from '../../stores/useVaultStore';
import type { DriveType, NodeDTO } from '../../lib/types';
import { VideoControlsBar } from './VideoControlsBar';

const SPEEDS = [0.75, 1, 1.25, 1.5, 2];

interface VideoPlayerProps {
  node: NodeDTO;
  drive: DriveType;
  streamUrl?: string;
  onToggleHud?: () => void;
}

export function VideoPlayer({ node, drive, streamUrl: propStreamUrl, onToggleHud }: VideoPlayerProps) {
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
  const [resumedBanner, setResumedBanner] = useState(node.playback_pos_sec > 5);
  const markFilePickerOpened = useVaultStore((s) => s.markFilePickerOpened);
  const markFilePickerClosed = useVaultStore((s) => s.markFilePickerClosed);

  const streamUrl = propStreamUrl || buildStreamUrl(drive, node.id);

  useEffect(() => {
    setUnsupported(false);
    setBuffering(true);
    setCurrentTime(0);
    setDuration(0);
    setBufferedEnd(0);
    setResumedBanner(node.playback_pos_sec > 5);
  }, [node.id, node.playback_pos_sec]);

  useEffect(() => {
    return () => {
      if (subUrl) URL.revokeObjectURL(subUrl);
    };
  }, [subUrl]);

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

  const togglePlay = () => {
    const v = videoRef.current;
    if (!v) return;
    if (v.paused) {
      void v.play();
      setPlaying(true);
    } else {
      v.pause();
      setPlaying(false);
    }
  };

  const seekBy = (delta: number) => {
    const v = videoRef.current;
    if (!v) return;
    const next = Math.max(0, Math.min(v.duration || Infinity, v.currentTime + delta));
    v.currentTime = next;
    setCurrentTime(next);
  };

  const seekTo = (time: number) => {
    const v = videoRef.current;
    if (!v) return;
    v.currentTime = time;
    setCurrentTime(time);
  };

  const toggleMute = () => {
    const v = videoRef.current;
    if (!v) return;
    const next = !muted;
    v.muted = next;
    setMuted(next);
  };

  const handleVolumeChange = (val: number) => {
    const v = videoRef.current;
    if (!v) return;
    v.volume = val;
    v.muted = val === 0;
    setVolume(val);
    setMuted(val === 0);
  };

  const cycleSpeed = () => {
    const next = SPEEDS[(SPEEDS.indexOf(speed) + 1) % SPEEDS.length] ?? 1;
    setSpeed(next);
    if (videoRef.current) videoRef.current.playbackRate = next;
  };

  const loadSubtitle = async (e: React.ChangeEvent<HTMLInputElement>) => {
    markFilePickerClosed();
    const file = e.target.files?.[0];
    if (!file) return;
    const text = await file.text();
    if (subUrl) URL.revokeObjectURL(subUrl);
    setSubUrl(createVttBlobUrl(text));
  };

  if (unsupported) {
    return (
      <div className="p-8 text-center space-y-4">
        <p className="text-sm font-medium text-ink">
          This codec (e.g. MKV / HEVC / AC3) is not supported by the built-in web player.
        </p>
        <a
          href={`vlc://${streamUrl}`}
          className="inline-flex items-center gap-2 min-h-[46px] px-5 rounded-xl bg-drive text-canvas font-semibold text-sm"
        >
          <ExternalLink className="w-4 h-4" /> Open in VLC / External Player
        </a>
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
          </div>
        )}
        <video
          ref={videoRef}
          src={streamUrl}
          preload="metadata"
          playsInline
          onClick={onToggleHud}
          onLoadStart={() => setBuffering(true)}
          onWaiting={() => setBuffering(true)}
          onCanPlay={() => setBuffering(false)}
          onPlaying={() => setBuffering(false)}
          onTimeUpdate={(e) => setCurrentTime(e.currentTarget.currentTime)}
          onProgress={(e) => {
            const b = e.currentTarget.buffered;
            if (b.length > 0) setBufferedEnd(b.end(b.length - 1));
          }}
          onLoadedMetadata={(e) => {
            setDuration(Number.isFinite(e.currentTarget.duration) ? e.currentTarget.duration : 0);
            if (node.playback_pos_sec > 5) {
              e.currentTarget.currentTime = node.playback_pos_sec;
              setCurrentTime(node.playback_pos_sec);
            }
          }}
          onPlay={() => setPlaying(true)}
          onPause={() => setPlaying(false)}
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
        playing={playing}
        currentTime={currentTime}
        duration={duration}
        bufferedEnd={bufferedEnd}
        speed={speed}
        muted={muted}
        volume={volume}
        onTogglePlay={togglePlay}
        onSeekBy={seekBy}
        onSeekTo={seekTo}
        onToggleMute={toggleMute}
        onVolumeChange={handleVolumeChange}
        onCycleSpeed={cycleSpeed}
        onOpenSubtitlePicker={() => {
          markFilePickerOpened();
          window.addEventListener('focus', () => markFilePickerClosed(), { once: true });
        }}
        onLoadSubtitle={loadSubtitle}
        onFullscreen={() => void videoRef.current?.requestFullscreen?.()}
      />
    </div>
  );
}
