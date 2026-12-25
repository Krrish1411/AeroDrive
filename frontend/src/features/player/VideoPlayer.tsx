import { useEffect, useRef, useState } from 'react';
import { Capacitor } from '@capacitor/core';
import {
  ExternalLink,
  Loader2,
  Maximize2,
  Pause,
  Play,
  RotateCcw,
  RotateCw,
  Subtitles,
} from 'lucide-react';
import { apiRequest, buildStreamUrl, formatDuration } from '../../lib/api';
import { useAuthedMediaUrl } from '../../hooks/useAuthedMediaUrl';
import { createVttBlobUrl } from '../../lib/srtToVtt';
import { useVaultStore } from '../../stores/useVaultStore';
import type { DriveType, NodeDTO } from '../../lib/types';

const SPEEDS = [0.75, 1, 1.25, 1.5, 2];
const MAX_NATIVE_BLOB_VIDEO_BYTES = 80 * 1024 * 1024;

interface VideoPlayerProps {
  node: NodeDTO;
  drive: DriveType;
  streamUrl?: string;
}

export function VideoPlayer({ node, drive, streamUrl: propStreamUrl }: VideoPlayerProps) {
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const [playing, setPlaying] = useState(false);
  const [speed, setSpeed] = useState(1);
  const [subUrl, setSubUrl] = useState<string | null>(null);
  const [unsupported, setUnsupported] = useState(false);
  const [buffering, setBuffering] = useState(true);
  const [resumedBanner, setResumedBanner] = useState(node.playback_pos_sec > 5);
  const markFilePickerOpened = useVaultStore((s) => s.markFilePickerOpened);
  const markFilePickerClosed = useVaultStore((s) => s.markFilePickerClosed);

  const streamUrl = propStreamUrl || buildStreamUrl(drive, node.id);
  const isNative = Capacitor.isNativePlatform();
  const isTooLargeNative = isNative && node.size_bytes > MAX_NATIVE_BLOB_VIDEO_BYTES;
  const { src: blobSrc, failed: blobFailed } = useAuthedMediaUrl(
    isNative && !isTooLargeNative ? streamUrl : null,
    node.id,
  );
  const videoSrc = isNative ? blobSrc : streamUrl;

  useEffect(() => {
    setUnsupported(false);
    setBuffering(true);
  }, [node.id]);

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
    v.currentTime = Math.max(0, v.currentTime + delta);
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

  if (isTooLargeNative) {
    return (
      <div className="p-8 text-center space-y-4">
        <p className="text-sm font-medium text-ink">
          Large video ({`> 80 MB`}) — stream directly in VLC / External Player.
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

  if (unsupported || (isNative && blobFailed)) {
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
    <div className="flex flex-col bg-black">
      <div className="relative w-full aspect-video bg-black flex items-center justify-center">
        {((isNative && !videoSrc) || buffering) && (
          <div className="absolute inset-0 z-10 flex flex-col items-center justify-center gap-2 text-xs text-slate-300 pointer-events-none">
            <Loader2 className="w-6 h-6 animate-spin text-drive" />
            <span>Buffering video...</span>
          </div>
        )}
        <video
          ref={videoRef}
          src={videoSrc ?? undefined}
          preload="metadata"
          playsInline
          onLoadStart={() => setBuffering(true)}
          onWaiting={() => setBuffering(true)}
          onCanPlay={() => setBuffering(false)}
          onPlaying={() => setBuffering(false)}
          onLoadedMetadata={() => {
            if (videoRef.current && node.playback_pos_sec > 5) {
              videoRef.current.currentTime = node.playback_pos_sec;
            }
          }}
          onPlay={() => setPlaying(true)}
          onPause={() => setPlaying(false)}
          onError={() => {
            setBuffering(false);
            if (videoSrc) setUnsupported(true);
          }}
          className="w-full h-full object-contain"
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

      <div className="flex flex-wrap items-center justify-between gap-2 px-3 py-2.5 bg-surface border-t border-[var(--border-subtle)]">
        <div className="flex items-center gap-1.5">
          <button
            type="button"
            onClick={togglePlay}
            className="min-h-[38px] min-w-[38px] rounded-lg bg-drive text-canvas inline-flex items-center justify-center"
          >
            {playing ? <Pause className="w-4 h-4" /> : <Play className="w-4 h-4" />}
          </button>
          <button
            type="button"
            onClick={() => seekBy(-10)}
            className="min-h-[38px] px-2 rounded-lg bg-elevated text-xs text-ink inline-flex items-center gap-1"
          >
            <RotateCcw className="w-3.5 h-3.5" /> 10s
          </button>
          <button
            type="button"
            onClick={() => seekBy(10)}
            className="min-h-[38px] px-2 rounded-lg bg-elevated text-xs text-ink inline-flex items-center gap-1"
          >
            <RotateCw className="w-3.5 h-3.5" /> 10s
          </button>
        </div>

        <div className="flex items-center gap-1.5">
          <button
            type="button"
            onClick={cycleSpeed}
            className="min-h-[38px] px-2.5 rounded-lg bg-elevated text-xs font-mono text-drive tabular-nums"
          >
            {speed}x
          </button>
          <label
            onClick={() => {
              markFilePickerOpened();
              window.addEventListener('focus', () => markFilePickerClosed(), { once: true });
            }}
            className="min-h-[38px] px-2.5 rounded-lg bg-elevated text-xs text-ink inline-flex items-center gap-1.5 cursor-pointer hover:bg-hover"
          >
            <Subtitles className="w-3.5 h-3.5" /> .SRT
            <input type="file" accept=".srt,.vtt,*/*" className="hidden" onChange={loadSubtitle} />
          </label>
          <button
            type="button"
            onClick={() => void videoRef.current?.requestFullscreen?.()}
            className="min-h-[38px] min-w-[38px] rounded-lg bg-elevated text-ink inline-flex items-center justify-center"
            aria-label="Fullscreen"
          >
            <Maximize2 className="w-4 h-4" />
          </button>
        </div>
      </div>
    </div>
  );
}
