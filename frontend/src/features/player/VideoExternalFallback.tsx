import { useEffect, useRef, useState } from 'react';
import { Check, Copy, ExternalLink, Play } from 'lucide-react';
import { formatBytes } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';
import { useUiStore } from '../../stores/useUiStore';

interface MediaSupportInfo {
  os: string;
  has_external_player: boolean;
  external_player: string;
  has_inline_h264: boolean;
  hint: string;
}

interface VideoExternalFallbackProps {
  nodeId?: string;
  name: string;
  sizeBytes: number;
  extUrl: string;
  thumbUrl?: string;
  mediaSupport: MediaSupportInfo | null;
  preferExternal: boolean;
  autoLaunchExt: boolean;
  onTogglePreferExternal: (val: boolean) => void;
  onToggleAutoLaunchExt: (val: boolean) => void;
  onOpenExternal?: () => void;
  onForceInline: () => void;
}

export function VideoExternalFallback({
  nodeId,
  name,
  sizeBytes,
  extUrl,
  thumbUrl,
  mediaSupport,
  preferExternal,
  autoLaunchExt,
  onTogglePreferExternal,
  onToggleAutoLaunchExt,
  onOpenExternal,
  onForceInline,
}: VideoExternalFallbackProps) {
  const [posterFailed, setPosterFailed] = useState(false);
  const [copiedUrl, setCopiedUrl] = useState(false);
  const launchedRef = useRef<string | null>(null);
  const playerName = mediaSupport?.external_player || 'External Player';
  const isLinux = mediaSupport?.os === 'linux';
  const launchKey = nodeId || name;

  useEffect(() => {
    if (!autoLaunchExt || !onOpenExternal || !mediaSupport?.has_external_player || !extUrl) return;
    if (launchedRef.current === launchKey) return;
    launchedRef.current = launchKey;
    onOpenExternal();
  }, [autoLaunchExt, extUrl, launchKey, mediaSupport?.has_external_player, onOpenExternal]);

  return (
    <div className="w-full max-w-lg mx-auto px-4 aero-enter">
      <div className="rounded-2xl overflow-hidden bg-surface border border-[var(--border-subtle)] shadow-2xl">
        <div className="relative aspect-video w-full bg-gradient-to-br from-slate-900 to-black flex items-center justify-center overflow-hidden">
          {thumbUrl && !posterFailed ? (
            <img
              src={thumbUrl}
              alt={name}
              onError={() => setPosterFailed(true)}
              className="w-full h-full object-cover opacity-80"
            />
          ) : null}
          {onOpenExternal && (
            <button
              type="button"
              onClick={onOpenExternal}
              aria-label={`Play in ${playerName}`}
              className="absolute w-16 h-16 rounded-full bg-drive text-canvas shadow-xl flex items-center justify-center hover:scale-105 active:scale-95 transition-transform"
            >
              <Play className="w-7 h-7 fill-current ml-1" />
            </button>
          )}
        </div>

        <div className="p-5 space-y-3 text-center">
          <div className="space-y-0.5">
            <p className="text-sm font-semibold text-ink truncate">{name}</p>
            <p className="text-xs font-mono text-ink-2 tabular-nums">{formatBytes(sizeBytes)}</p>
          </div>

          <p className="text-xs text-ink-2 leading-relaxed">
            {isLinux
              ? 'Linux WebKitGTK disables inline video to prevent app freezes. Playing in mpv/VLC gives full hardware-accelerated 4K playback.'
              : mediaSupport?.hint || 'Open in your external media player for best codec support.'}
          </p>

          <div className="flex flex-wrap items-center justify-center gap-2 pt-1">
            {onOpenExternal ? (
              <button
                type="button"
                onClick={onOpenExternal}
                className="inline-flex items-center gap-2 min-h-[42px] px-5 rounded-xl bg-drive text-canvas font-semibold text-xs active:scale-95 transition-transform"
              >
                <ExternalLink className="w-4 h-4" /> Play in {playerName}
              </button>
            ) : (
              <button
                type="button"
                onClick={() => {
                  void navigator.clipboard?.writeText(extUrl).then(() => {
                    setCopiedUrl(true);
                    window.setTimeout(() => setCopiedUrl(false), 1800);
                  }).catch((err) => {
                    setCopiedUrl(false);
                    useUiStore.getState().showToast(formatUserError(err, 'Could not copy stream URL'));
                  });
                }}
                className="inline-flex items-center gap-2 min-h-[44px] md:min-h-[42px] px-5 rounded-xl bg-drive text-canvas font-semibold text-xs"
              >
                {copiedUrl ? <Check className="w-4 h-4" /> : <Copy className="w-4 h-4" />}
                {copiedUrl ? 'Copied Stream URL' : 'Copy Stream URL'}
              </button>
            )}
            {!isLinux && (
              <button
                type="button"
                onClick={onForceInline}
                className="min-h-[42px] px-4 rounded-xl bg-elevated border border-[var(--border-subtle)] text-[11px] font-medium text-ink hover:bg-hover"
              >
                Built-in Web Player
              </button>
            )}
          </div>

          <div className="flex flex-wrap items-center justify-center gap-4 pt-1 text-[11px] text-ink-2">
            <label className="inline-flex items-center gap-1.5 cursor-pointer">
              <input
                type="checkbox"
                checked={autoLaunchExt}
                onChange={(e) => onToggleAutoLaunchExt(e.target.checked)}
              />
              Auto-open in {playerName} on click
            </label>
            {!isLinux && (
              <label className="inline-flex items-center gap-1.5 cursor-pointer">
                <input
                  type="checkbox"
                  checked={preferExternal}
                  onChange={(e) => onTogglePreferExternal(e.target.checked)}
                />
                Always prefer external player
              </label>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
