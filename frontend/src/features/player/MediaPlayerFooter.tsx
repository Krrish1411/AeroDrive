import { Check, Copy, Download, ExternalLink, RotateCw, Trash2 } from 'lucide-react';
import { getCachedMediaSupport } from './videoSupport';

interface MediaPlayerFooterProps {
  isVideo: boolean;
  isAudio: boolean;
  isImage: boolean;
  hudVisible: boolean;
  copied: boolean;
  onDownload: () => void;
  onCopyLink: () => void;
  onRotate: () => void;
  onOpenExternal: () => void;
  onTrash: () => void;
}

export function MediaPlayerFooter({
  isVideo,
  isAudio,
  isImage,
  hudVisible,
  copied,
  onDownload,
  onCopyLink,
  onRotate,
  onOpenExternal,
  onTrash,
}: MediaPlayerFooterProps) {
  const playerLabel = getCachedMediaSupport()?.external_player || 'External Player';
  const btnCls = isVideo
    ? 'min-h-[44px] px-3 rounded-full bg-elevated hover:bg-hover text-ink border border-[var(--border-subtle)] text-xs font-medium inline-flex items-center gap-1.5'
    : 'min-h-[44px] px-3 rounded-full bg-white/15 hover:bg-white/25 text-white text-xs font-medium inline-flex items-center gap-1.5';
  const delCls = isVideo
    ? 'min-h-[44px] px-3 rounded-full bg-elevated hover:bg-danger/15 hover:text-danger text-ink border border-[var(--border-subtle)] text-xs font-medium inline-flex items-center gap-1.5'
    : 'min-h-[44px] px-3 rounded-full bg-white/15 hover:bg-danger-bg hover:text-white text-white text-xs font-medium inline-flex items-center gap-1.5';

  const hidden = !isVideo && !hudVisible;
  const tabIdx = hidden ? -1 : undefined;

  return (
    <div
      aria-hidden={hidden || undefined}
      inert={hidden || undefined}
      className={`${
        isVideo
          ? 'shrink-0 bg-surface/95 border-t border-[var(--border-subtle)] pt-2 pb-[calc(0.65rem+env(safe-area-inset-bottom,0px))]'
          : `absolute bottom-0 inset-x-0 z-20 pt-6 pb-[calc(0.75rem+env(safe-area-inset-bottom,0px))] bg-gradient-to-t from-black/80 to-transparent transition-opacity duration-200 ${
              hudVisible ? 'opacity-100' : 'opacity-0 pointer-events-none'
            }`
      } flex items-center justify-center gap-2 sm:gap-4 pl-[max(1rem,env(safe-area-inset-left,0px))] pr-[max(1rem,env(safe-area-inset-right,0px))]`}
    >
      <button type="button" tabIndex={tabIdx} aria-label="Download" onClick={onDownload} className={btnCls}>
        <Download className="w-4 h-4" /> <span className="hidden sm:inline">Download</span>
      </button>
      <button type="button" tabIndex={tabIdx} aria-label={copied ? 'Copied link' : 'Copy link'} onClick={onCopyLink} className={btnCls}>
        {copied ? <Check className="w-4 h-4 text-vault" /> : <Copy className="w-4 h-4" />}
        <span className="hidden sm:inline">{copied ? 'Copied' : 'Copy Link'}</span>
      </button>
      {isImage && (
        <button type="button" tabIndex={tabIdx} aria-label="Rotate image" onClick={onRotate} className={btnCls}>
          <RotateCw className="w-4 h-4" /> <span className="hidden sm:inline">Rotate</span>
        </button>
      )}
      {(isVideo || isAudio) && (
        <button
          type="button"
          tabIndex={tabIdx}
          aria-label={`Play in ${playerLabel}`}
          onClick={onOpenExternal}
          className="min-h-[44px] px-3 rounded-full bg-drive text-canvas text-xs font-semibold inline-flex items-center gap-1.5"
        >
          <ExternalLink className="w-4 h-4" /> Play in {playerLabel}
        </button>
      )}
      <button type="button" tabIndex={tabIdx} aria-label="Delete" onClick={onTrash} className={delCls}>
        <Trash2 className="w-4 h-4" /> <span className="hidden sm:inline">Delete</span>
      </button>
    </div>
  );
}
