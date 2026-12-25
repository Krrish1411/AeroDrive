import { ExternalLink } from 'lucide-react';
import { formatBytes } from '../../lib/api';

interface MediaSupportInfo {
  os: string;
  has_external_player: boolean;
  external_player: string;
  has_inline_h264: boolean;
  hint: string;
}

interface VideoExternalFallbackProps {
  name: string;
  sizeBytes: number;
  extUrl: string;
  mediaSupport: MediaSupportInfo | null;
  preferExternal: boolean;
  onTogglePreferExternal: (val: boolean) => void;
  onOpenExternal?: () => void;
  onForceInline: () => void;
}

export function VideoExternalFallback({
  name,
  sizeBytes,
  extUrl,
  mediaSupport,
  preferExternal,
  onTogglePreferExternal,
  onOpenExternal,
  onForceInline,
}: VideoExternalFallbackProps) {
  return (
    <div className="p-8 text-center space-y-4 max-w-md mx-auto aero-enter">
      <div className="space-y-1">
        <p className="text-base font-semibold text-ink truncate">{name}</p>
        <p className="text-xs font-mono text-ink-2">{formatBytes(sizeBytes)}</p>
      </div>
      {mediaSupport?.hint && <p className="text-xs text-warn leading-relaxed">{mediaSupport.hint}</p>}
      <div className="flex flex-wrap items-center justify-center gap-2">
        {onOpenExternal ? (
          <button
            type="button"
            onClick={onOpenExternal}
            className="inline-flex items-center gap-2 min-h-[44px] px-5 rounded-xl bg-drive text-canvas font-semibold text-sm active:scale-95 transition-transform"
          >
            <ExternalLink className="w-4 h-4" /> Play in {mediaSupport?.external_player || 'VLC / mpv'}
          </button>
        ) : (
          <a
            href={`vlc://${extUrl}`}
            className="inline-flex items-center gap-2 min-h-[44px] px-5 rounded-xl bg-drive text-canvas font-semibold text-sm"
          >
            <ExternalLink className="w-4 h-4" /> Play in VLC
          </a>
        )}
        <button
          type="button"
          onClick={onForceInline}
          className="min-h-[44px] px-4 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-medium text-ink hover:bg-hover"
        >
          Try Built-in Player Anyway
        </button>
      </div>
      <label className="inline-flex items-center gap-2 text-xs text-ink-2 cursor-pointer">
        <input
          type="checkbox"
          checked={preferExternal}
          onChange={(e) => onTogglePreferExternal(e.target.checked)}
        />
        Always open desktop videos in VLC/mpv
      </label>
    </div>
  );
}
