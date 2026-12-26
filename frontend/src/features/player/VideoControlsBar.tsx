import {
  Maximize2,
  Pause,
  PictureInPicture2,
  Play,
  RotateCcw,
  RotateCw,
  Subtitles,
  Volume2,
  VolumeX,
} from 'lucide-react';
import { formatDuration } from '../../lib/api';

interface VideoControlsBarProps {
  playing: boolean;
  currentTime: number;
  duration: number;
  bufferedEnd: number;
  speed: number;
  muted: boolean;
  volume: number;
  onTogglePlay: () => void;
  onSeekBy: (delta: number) => void;
  onSeekTo: (time: number) => void;
  onToggleMute: () => void;
  onVolumeChange: (val: number) => void;
  onCycleSpeed: () => void;
  onOpenSubtitlePicker: () => void;
  onLoadSubtitle: (e: React.ChangeEvent<HTMLInputElement>) => void;
  onPip?: () => void;
  onFullscreen: () => void;
}

export function VideoControlsBar({
  playing,
  currentTime,
  duration,
  bufferedEnd,
  speed,
  muted,
  volume,
  onTogglePlay,
  onSeekBy,
  onSeekTo,
  onToggleMute,
  onVolumeChange,
  onCycleSpeed,
  onOpenSubtitlePicker,
  onLoadSubtitle,
  onPip,
  onFullscreen,
}: VideoControlsBarProps) {
  const safeDuration = duration > 0 ? duration : 0;
  const bufferedPct = safeDuration > 0 ? Math.min(100, (bufferedEnd / safeDuration) * 100) : 0;
  const playedPct = safeDuration > 0 ? Math.min(100, (currentTime / safeDuration) * 100) : 0;

  return (
    <div className="shrink-0 bg-gradient-to-t from-black/90 via-black/70 to-transparent backdrop-blur-md border-t border-white/10 px-3 py-2.5 space-y-2">
      <div className="flex items-center gap-2 group">
        <span className="text-[11px] font-mono text-white/75 tabular-nums w-10 text-right shrink-0">
          {formatDuration(currentTime)}
        </span>
        <div className="relative flex-1 h-5 flex items-center">
          <div className="absolute inset-x-0 h-1 group-hover:h-1.5 transition-all rounded-full bg-white/15 overflow-hidden pointer-events-none">
            <div
              className="h-full bg-white/35"
              style={{ width: `${bufferedPct}%` }}
            />
          </div>
          <div
            className="absolute left-0 h-1 group-hover:h-1.5 transition-all rounded-full bg-drive pointer-events-none"
            style={{ width: `${playedPct}%` }}
          />
          <div
            className="absolute w-3 h-3 -ml-1.5 rounded-full bg-drive shadow-md scale-0 group-hover:scale-100 transition-transform pointer-events-none"
            style={{ left: `${playedPct}%` }}
          />
          <input
            type="range"
            min={0}
            max={safeDuration}
            step={0.1}
            value={Math.min(currentTime, safeDuration)}
            onChange={(e) => onSeekTo(Number(e.target.value))}
            aria-label="Seek video"
            className="relative w-full h-5 opacity-0 cursor-pointer z-10"
          />
        </div>
        <span className="text-[11px] font-mono text-white/75 tabular-nums w-10 shrink-0">
          {formatDuration(safeDuration)}
        </span>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-1.5">
          <button
            type="button"
            onClick={onTogglePlay}
            aria-label={playing ? 'Pause' : 'Play'}
            className="min-h-[38px] min-w-[38px] rounded-lg bg-drive text-canvas inline-flex items-center justify-center active:scale-95 transition-transform"
          >
            {playing ? <Pause className="w-4 h-4" /> : <Play className="w-4 h-4" />}
          </button>
          <button
            type="button"
            onClick={() => onSeekBy(-10)}
            className="min-h-[38px] px-2 rounded-lg bg-elevated text-xs text-ink inline-flex items-center gap-1"
          >
            <RotateCcw className="w-3.5 h-3.5" /> 10s
          </button>
          <button
            type="button"
            onClick={() => onSeekBy(10)}
            className="min-h-[38px] px-2 rounded-lg bg-elevated text-xs text-ink inline-flex items-center gap-1"
          >
            <RotateCw className="w-3.5 h-3.5" /> 10s
          </button>
          <button
            type="button"
            onClick={onToggleMute}
            aria-label={muted || volume === 0 ? 'Unmute' : 'Mute'}
            className="min-h-[38px] min-w-[38px] rounded-lg bg-elevated text-ink inline-flex items-center justify-center"
          >
            {muted || volume === 0 ? <VolumeX className="w-4 h-4" /> : <Volume2 className="w-4 h-4" />}
          </button>
          <input
            type="range"
            min={0}
            max={1}
            step={0.05}
            value={muted ? 0 : volume}
            onChange={(e) => onVolumeChange(Number(e.target.value))}
            aria-label="Volume"
            className="hidden sm:block w-20 accent-drive cursor-pointer"
          />
        </div>

        <div className="flex items-center gap-1.5">
          <button
            type="button"
            onClick={onCycleSpeed}
            className="min-h-[38px] px-2.5 rounded-lg bg-elevated text-xs font-mono text-drive tabular-nums"
          >
            {speed}x
          </button>
          <label
            onClick={onOpenSubtitlePicker}
            className="min-h-[38px] px-2.5 rounded-lg bg-elevated text-xs text-ink inline-flex items-center gap-1.5 cursor-pointer hover:bg-hover"
          >
            <Subtitles className="w-3.5 h-3.5" /> .SRT
            <input type="file" accept=".srt,.vtt,*/*" className="hidden" onChange={onLoadSubtitle} />
          </label>
          {onPip && (
            <button
              type="button"
              onClick={onPip}
              className="min-h-[38px] min-w-[38px] rounded-lg bg-elevated text-ink inline-flex items-center justify-center"
              aria-label="Picture in Picture"
            >
              <PictureInPicture2 className="w-4 h-4" />
            </button>
          )}
          <button
            type="button"
            onClick={onFullscreen}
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
