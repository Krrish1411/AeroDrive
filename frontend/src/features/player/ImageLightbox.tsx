import { useEffect, useState } from 'react';
import { ExternalLink, Loader2, RefreshCw } from 'lucide-react';
import { buildStreamUrl, buildThumbUrl } from '../../lib/api';
import { useAuthedMediaUrl } from '../../hooks/useAuthedMediaUrl';
import { usePhotoGestures } from '../../hooks/usePhotoGestures';
import type { DriveType, NodeDTO } from '../../lib/types';

interface ImageLightboxProps {
  node: NodeDTO;
  drive: DriveType;
  streamUrl?: string;
  rotation?: number;
  onPrev?: () => void;
  onNext?: () => void;
  onClose?: () => void;
  onToggleHud?: () => void;
}

export function ImageLightbox({ node, drive, streamUrl, rotation = 0, onPrev, onNext, onClose, onToggleHud }: ImageLightboxProps) {
  const [status, setStatus] = useState<'loading' | 'loaded' | 'error'>('loading');
  const [retryKey, setRetryKey] = useState(0);
  const baseUrl = streamUrl || buildStreamUrl(drive, node.id);
  const { src: thumbSrc } = useAuthedMediaUrl(buildThumbUrl(drive, node.id), 0);
  const { src: imgSrc, failed: fetchFailed } = useAuthedMediaUrl(baseUrl, retryKey);
  const g = usePhotoGestures({ onPrev, onNext, onClose, onToggleHud });

  useEffect(() => {
    setStatus('loading');
    g.reset();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [node.id, baseUrl, retryKey]);

  return (
    <div
      {...g.handlers}
      style={{ opacity: g.backdropOpacity }}
      className="relative w-full h-full flex items-center justify-center bg-black overflow-hidden touch-none select-none"
    >
      {thumbSrc && status !== 'loaded' && !fetchFailed && (
        <img
          src={thumbSrc}
          alt=""
          aria-hidden="true"
          style={g.transformStyle}
          className="absolute max-w-full max-h-full object-contain blur-md scale-105 opacity-70 pointer-events-none"
        />
      )}
      {status === 'loading' && !fetchFailed && (
        <div className="absolute inset-0 z-20 flex items-center justify-center pointer-events-none">
          <div className="flex items-center gap-2 rounded-full bg-black/60 px-3.5 py-2 text-xs font-medium text-white shadow-lg backdrop-blur-md border border-white/15">
            <Loader2 className="h-4 w-4 animate-spin text-drive" />
            <span>{thumbSrc ? 'Loading full photo...' : 'Loading preview from Telegram...'}</span>
          </div>
        </div>
      )}
      {status === 'error' || fetchFailed ? (
        <div className="relative z-10 flex flex-col items-center gap-3 text-center p-6 rounded-2xl bg-surface/90 border border-[var(--border-subtle)]">
          <p className="text-sm font-medium text-ink">Preview could not be loaded</p>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => setRetryKey((k) => k + 1)}
              className="min-h-[36px] px-3.5 rounded-lg bg-drive text-canvas text-xs font-semibold inline-flex items-center gap-1.5"
            >
              <RefreshCw className="w-3.5 h-3.5" /> Retry
            </button>
            <a
              href={baseUrl}
              target="_blank"
              rel="noreferrer"
              className="min-h-[36px] px-3.5 rounded-lg bg-elevated border border-[var(--border-subtle)] text-xs font-medium text-ink inline-flex items-center gap-1.5"
            >
              <ExternalLink className="w-3.5 h-3.5" /> Open Stream URL
            </a>
          </div>
        </div>
      ) : imgSrc ? (
        <img
          src={imgSrc}
          alt={node.name}
          onLoad={() => setStatus('loaded')}
          onError={() => setStatus('error')}
          draggable={false}
          style={{
            ...g.transformStyle,
            rotate: `${rotation}deg`,
          }}
          className={`max-w-full max-h-full object-contain transition-opacity duration-200 ${
            status === 'loaded' ? 'opacity-100' : 'opacity-0'
          }`}
        />
      ) : null}
    </div>
  );
}
