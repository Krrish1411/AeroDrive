import { useEffect, useRef, useState } from 'react';
import { ExternalLink, Loader2, Maximize2, RefreshCw, ZoomIn, ZoomOut } from 'lucide-react';
import { buildAuthedThumbPath } from '../../lib/api';
import { buildTicketedStreamUrl, fetchStreamTicket } from '../../lib/streamTickets';
import { openExternalMedia } from './openExternalMedia';
import { useAuthedMediaUrl } from '../../hooks/useAuthedMediaUrl';
import { usePhotoGestures } from '../../hooks/usePhotoGestures';
import { formatUserError } from '../../lib/formatUserError';
import { useUiStore } from '../../stores/useUiStore';
import type { DriveType, NodeDTO } from '../../lib/types';

interface ImageLightboxProps {
  node: NodeDTO;
  drive: DriveType;
  streamUrl?: string;
  rotation?: number;
  isTicketReady?: boolean;
  hudVisible?: boolean;
  onPrev?: () => void;
  onNext?: () => void;
  onClose?: () => void;
  onToggleHud?: () => void;
}

export function ImageLightbox({
  node,
  drive,
  streamUrl,
  rotation = 0,
  isTicketReady = true,
  hudVisible = true,
  onPrev,
  onNext,
  onClose,
  onToggleHud,
}: ImageLightboxProps) {
  const [status, setStatus] = useState<'loading' | 'loaded' | 'error'>('loading');
  const [retryKey, setRetryKey] = useState(0);
  const imgRef = useRef<HTMLImageElement | null>(null);
  const baseUrl = streamUrl || null;
  const thumbCacheVersion = useUiStore((s) => s.thumbCacheVersion);
  const { src: thumbSrc } = useAuthedMediaUrl(
    `${buildAuthedThumbPath(drive, node.id)}?v=${thumbCacheVersion}&u=${node.updated_at || 0}`,
    retryKey,
    { ephemeral: drive === 'vault' }
  );
  const { src: imgSrc, failed: fetchFailed } = useAuthedMediaUrl(isTicketReady && baseUrl ? baseUrl : null, retryKey, { ephemeral: drive === 'vault' });
  const g = usePhotoGestures({ rotation, onPrev, onNext, onClose, onToggleHud });

  useEffect(() => {
    setStatus('loading');
    g.reset();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [node.id, retryKey]);

  useEffect(() => {
    if (!imgSrc) return;
    const el = imgRef.current;
    if (el && el.complete && el.naturalWidth > 0) {
      setStatus('loaded');
      return;
    }
    const timeoutId = window.setTimeout(() => {
      setStatus((cur) => (cur === 'loading' ? 'error' : cur));
    }, 15_000);
    return () => window.clearTimeout(timeoutId);
  }, [imgSrc, retryKey]);

  useEffect(() => () => {
    if (imgRef.current) {
      imgRef.current.src = '';
    }
  }, []);

  const showError = isTicketReady && (status === 'error' || fetchFailed);

  return (
    <div
      {...g.handlers}
      style={{ opacity: g.backdropOpacity }}
      className={`relative w-full h-full flex items-center justify-center bg-black overflow-hidden touch-none select-none ${
        g.zoom > 1.02 ? 'cursor-grab active:cursor-grabbing' : ''
      }`}
    >
      {thumbSrc && status !== 'loaded' && !showError && (
        <img
          src={thumbSrc}
          alt=""
          aria-hidden="true"
          style={{ ...g.transformStyle, rotate: `${rotation}deg` }}
          className="absolute max-w-full max-h-full object-contain blur-md scale-105 opacity-70 pointer-events-none"
        />
      )}
      {!showError && status === 'loading' && (
        <div className="absolute inset-0 z-20 flex items-center justify-center pointer-events-none">
          <div className="aero-media-pill flex items-center gap-2 rounded-full px-3.5 py-2 text-xs font-medium text-white shadow-lg border border-[var(--border-subtle)]">
            <Loader2 className="h-4 w-4 animate-spin motion-reduce:animate-none text-drive" />
            <span>{thumbSrc ? 'Loading full photo...' : 'Loading preview from Telegram...'}</span>
          </div>
        </div>
      )}
      {showError ? (
        <div className="relative z-10 flex flex-col items-center gap-3 text-center p-6 rounded-2xl bg-surface/90 border border-[var(--border-subtle)]">
          <p role="alert" className="text-sm font-medium text-ink">Preview could not be loaded</p>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => setRetryKey((k) => k + 1)}
              className="min-h-[44px] md:min-h-[36px] px-3.5 rounded-lg bg-drive text-canvas text-xs font-semibold inline-flex items-center gap-1.5"
            >
              <RefreshCw className="w-3.5 h-3.5" /> Retry
            </button>
            <button
              type="button"
              onClick={() => {
                void fetchStreamTicket(drive, node.id, 'external')
                  .then((t) => openExternalMedia({ drive, url: buildTicketedStreamUrl(drive, node.id, t), mime: node.mime_type, showToast: (m) => useUiStore.getState().showToast(m) }))
                  .catch((err) => useUiStore.getState().showToast(formatUserError(err, 'Failed to open stream URL')));
              }}
              className="min-h-[44px] md:min-h-[36px] px-3.5 rounded-lg bg-elevated border border-[var(--border-subtle)] text-xs font-medium text-ink inline-flex items-center gap-1.5"
            >
              <ExternalLink className="w-3.5 h-3.5" /> Open Stream URL
            </button>
          </div>
        </div>
      ) : imgSrc ? (
        <img
          ref={imgRef}
          src={imgSrc}
          alt={node.name}
          onLoad={() => setStatus('loaded')}
          onError={() => setStatus('error')}
          draggable={false}
          style={{ ...g.transformStyle, rotate: `${rotation}deg` }}
          className={`max-w-full max-h-full object-contain transition-opacity duration-200 ${
            status === 'loaded' ? 'opacity-100' : 'opacity-0'
          }`}
        />
      ) : null}

      <div
        inert={!hudVisible || undefined}
        aria-hidden={!hudVisible}
        onClick={(e) => e.stopPropagation()}
        onDoubleClick={(e) => e.stopPropagation()}
        onMouseDown={(e) => e.stopPropagation()}
        onTouchStart={(e) => e.stopPropagation()}
        className={`aero-media-pill absolute bottom-[calc(4.75rem+env(safe-area-inset-bottom,0px))] left-1/2 -translate-x-1/2 [@media(max-height:480px)]:bottom-[max(0.75rem,env(safe-area-inset-bottom,0px))] [@media(max-height:480px)]:right-4 [@media(max-height:480px)]:left-auto [@media(max-height:480px)]:translate-x-0 z-20 flex items-center gap-2 sm:gap-1 px-2 py-1 rounded-full border border-white/15 text-white text-[11px] font-mono tabular-nums transition-opacity duration-200 ${
          hudVisible ? 'opacity-100 pointer-events-auto' : 'opacity-0 pointer-events-none'
        }`}
      >
        <button
          type="button"
          onClick={g.zoomOut}
          aria-label="Zoom out"
          className="min-h-[44px] min-w-[44px] md:min-h-[30px] md:min-w-[30px] rounded-full hover:bg-white/15 inline-flex items-center justify-center"
        >
          <ZoomOut className="w-3.5 h-3.5" />
        </button>
        <button
          type="button"
          onClick={g.fitZoom}
          className="px-2 min-h-[44px] md:min-h-[30px] rounded-full hover:bg-white/15 inline-flex items-center gap-1"
        >
          <Maximize2 className="w-3 h-3" /> Fit
        </button>
        <button
          type="button"
          onClick={g.zoom200}
          className="px-2 min-h-[44px] md:min-h-[30px] rounded-full hover:bg-white/15"
        >
          {Math.round(g.zoom * 100)}%
        </button>
        <button
          type="button"
          onClick={g.zoomIn}
          aria-label="Zoom in"
          className="min-h-[44px] min-w-[44px] md:min-h-[30px] md:min-w-[30px] rounded-full hover:bg-white/15 inline-flex items-center justify-center"
        >
          <ZoomIn className="w-3.5 h-3.5" />
        </button>
      </div>
    </div>
  );
}
