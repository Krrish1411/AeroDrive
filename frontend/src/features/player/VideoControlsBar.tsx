import { useEffect, useRef, useState } from 'react';
import {
  Maximize2,
  MoreVertical,
  PictureInPicture2,
  Subtitles,
  Volume2,
  VolumeX,
} from 'lucide-react';
import { formatDuration } from '../../lib/api';

interface VideoControlsBarProps {
  visible: boolean;
  currentTime: number;
  duration: number;
  bufferedEnd: number;
  speed: number;
  muted: boolean;
  volume: number;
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
  visible,
  currentTime,
  duration,
  bufferedEnd,
  speed,
  muted,
  volume,
  onSeekTo,
  onToggleMute,
  onVolumeChange,
  onCycleSpeed,
  onOpenSubtitlePicker,
  onLoadSubtitle,
  onPip,
  onFullscreen,
}: VideoControlsBarProps) {
  const [moreOpen, setMoreOpen] = useState(false);
  const moreRef = useRef<HTMLDivElement | null>(null);
  const moreBtnRef = useRef<HTMLButtonElement | null>(null);
  const subInputRef = useRef<HTMLInputElement | null>(null);
  const safeDuration = duration > 0 ? duration : 0;
  const bufferedPct = safeDuration > 0 ? Math.min(100, (bufferedEnd / safeDuration) * 100) : 0;
  const playedPct = safeDuration > 0 ? Math.min(100, (currentTime / safeDuration) * 100) : 0;

  useEffect(() => {
    if (!visible) setMoreOpen(false);
  }, [visible]);

  useEffect(() => {
    if (!moreOpen) return;
    const onDown = (e: MouseEvent) => {
      if (moreRef.current && !moreRef.current.contains(e.target as Node)) setMoreOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); setMoreOpen(false); moreBtnRef.current?.focus(); }
    };
    document.addEventListener('mousedown', onDown);
    window.addEventListener('keydown', onKey);
    return () => { document.removeEventListener('mousedown', onDown); window.removeEventListener('keydown', onKey); };
  }, [moreOpen]);

  return (
    <div
      inert={!visible || undefined}
      aria-hidden={!visible}
      onClick={(e) => e.stopPropagation()}
      className={`absolute inset-x-0 bottom-0 z-20 bg-gradient-to-t from-black/85 via-black/45 to-transparent pl-[max(0.875rem,env(safe-area-inset-left,0px))] pr-[max(0.875rem,env(safe-area-inset-right,0px))] pt-8 pb-[max(0.75rem,env(safe-area-inset-bottom,0px))] space-y-1.5 transition-opacity duration-200 ${
        visible ? 'opacity-100 pointer-events-auto' : 'opacity-0 pointer-events-none'
      }`}
    >
      <div className="relative h-11 md:h-5 flex items-center group">
        <div className="absolute inset-x-0 h-1 group-hover:scale-y-150 transition-transform rounded-full bg-white/25 overflow-hidden pointer-events-none">
          <div className="h-full w-full origin-left bg-white/40 transition-transform duration-150" style={{ transform: `scaleX(${bufferedPct / 100})` }} />
        </div>
        <div
          className="absolute inset-x-0 h-1 origin-left group-hover:scale-y-150 transition-transform rounded-full bg-drive pointer-events-none"
          style={{ transform: `scaleX(${playedPct / 100})` }}
        />
        <div
          className="absolute inset-x-0 flex items-center pointer-events-none"
          style={{ transform: `translateX(${playedPct}%)` }}
        >
          <div className="w-3.5 h-3.5 -ml-[7px] rounded-full bg-drive shadow-md transition-transform group-hover:scale-110" />
        </div>
        <input
          type="range"
          min={0}
          max={safeDuration}
          step={0.1}
          value={Math.min(currentTime, safeDuration)}
          onChange={(e) => onSeekTo(Number(e.target.value))}
          aria-label="Seek video"
          className="relative w-full h-11 md:h-5 opacity-0 cursor-pointer z-10"
        />
      </div>

      <div className="flex items-center justify-between gap-2 text-white">
        <div className="flex items-center gap-2 min-w-0">
          <span className="text-xs font-mono tabular-nums text-white/90 shrink-0">
            {formatDuration(currentTime)} <span className="text-white/50">/</span> {formatDuration(safeDuration)}
          </span>
          <button
            type="button"
            onClick={onToggleMute}
            aria-label={muted || volume === 0 ? 'Unmute' : 'Mute'}
            className="min-h-[44px] min-w-[44px] sm:min-h-[34px] sm:min-w-[34px] rounded-full hover:bg-white/15 inline-flex items-center justify-center"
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
            className="hidden sm:block w-16 accent-drive cursor-pointer"
          />
        </div>

        <input ref={subInputRef} type="file" accept=".srt,.vtt,*/*" aria-label="Load subtitle file" className="sr-only" onChange={onLoadSubtitle} />
        <div className="flex items-center gap-2 sm:gap-1 shrink-0 relative" ref={moreRef}>
          {onPip && (
            <button
              type="button"
              onClick={onPip}
              aria-label="Picture in Picture"
              className="min-h-[44px] min-w-[44px] sm:min-h-[34px] sm:min-w-[34px] rounded-full hover:bg-white/15 inline-flex items-center justify-center"
            >
              <PictureInPicture2 className="w-4 h-4" />
            </button>
          )}
          <button
            ref={moreBtnRef}
            type="button"
            aria-haspopup="menu"
            aria-expanded={moreOpen}
            onClick={() => setMoreOpen((v) => !v)}
            aria-label="More options"
            className="min-h-[44px] min-w-[44px] sm:min-h-[34px] sm:min-w-[34px] rounded-full hover:bg-white/15 inline-flex items-center justify-center"
          >
            <MoreVertical className="w-4 h-4" />
          </button>
          {moreOpen && (
            <div
              role="menu"
              aria-label="Video options"
              onKeyDown={(e) => {
                const items = Array.from(e.currentTarget.querySelectorAll<HTMLButtonElement>('[role="menuitem"]'));
                const i = items.indexOf(document.activeElement as HTMLButtonElement);
                if (e.key === 'ArrowDown') { e.preventDefault(); items[(i + 1) % items.length]?.focus(); }
                else if (e.key === 'ArrowUp') { e.preventDefault(); items[(i - 1 + items.length) % items.length]?.focus(); }
                else if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); setMoreOpen(false); moreBtnRef.current?.focus(); }
              }}
              className="absolute right-0 bottom-[calc(100%+8px)] w-48 rounded-xl bg-surface/95 border border-[var(--border-strong)] shadow-2xl p-1 text-xs text-ink z-30"
            >
              <button
                type="button"
                role="menuitem"
                autoFocus
                onClick={() => onCycleSpeed()}
                className="w-full min-h-[44px] sm:min-h-[36px] px-3 py-2 rounded-lg hover:bg-hover flex items-center justify-between"
              >
                <span>Playback speed</span>
                <span className="font-mono tabular-nums text-drive font-semibold">{speed}x</span>
              </button>
              <button
                type="button"
                role="menuitem"
                onClick={() => { onOpenSubtitlePicker(); setMoreOpen(false); subInputRef.current?.click(); }}
                className="w-full min-h-[44px] sm:min-h-[36px] px-3 py-2 rounded-lg hover:bg-hover flex items-center justify-between"
              >
                <span className="inline-flex items-center gap-2"><Subtitles className="w-3.5 h-3.5" /> Subtitles</span>
                <span className="text-[11px] text-ink-muted">Load</span>
              </button>
            </div>
          )}
          <button
            type="button"
            onClick={onFullscreen}
            aria-label="Fullscreen"
            className="min-h-[44px] min-w-[44px] sm:min-h-[34px] sm:min-w-[34px] rounded-full hover:bg-white/15 inline-flex items-center justify-center"
          >
            <Maximize2 className="w-4 h-4" />
          </button>
        </div>
      </div>
    </div>
  );
}
