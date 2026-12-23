import { useEffect, useState } from 'react';
import { ExternalLink, Loader2, RefreshCw, RotateCw, ZoomIn, ZoomOut } from 'lucide-react';
import { buildStreamUrl } from '../../lib/api';
import { useAuthedMediaUrl } from '../../hooks/useAuthedMediaUrl';
import type { DriveType, NodeDTO } from '../../lib/types';

interface ImageLightboxProps {
  node: NodeDTO;
  drive: DriveType;
}

export function ImageLightbox({ node, drive }: ImageLightboxProps) {
  const [zoom, setZoom] = useState(1);
  const [rotation, setRotation] = useState(0);
  const [status, setStatus] = useState<'loading' | 'loaded' | 'error'>('loading');
  const [retryKey, setRetryKey] = useState(0);
  const baseUrl = buildStreamUrl(drive, node.id);
  const { src: imgSrc, failed: fetchFailed } = useAuthedMediaUrl(baseUrl, retryKey);

  useEffect(() => {
    setStatus('loading');
    setZoom(1);
    setRotation(0);
  }, [node.id, retryKey]);

  return (
    <div className="flex flex-col">
      <div className="flex items-center justify-center gap-2 py-2 bg-surface border-b border-[var(--border-subtle)]">
        <button
          type="button"
          onClick={() => setZoom((z) => Math.max(0.5, z - 0.25))}
          className="min-h-[34px] min-w-[34px] rounded-lg bg-elevated inline-flex items-center justify-center"
          aria-label="Zoom out"
        >
          <ZoomOut className="w-4 h-4" />
        </button>
        <span className="text-xs font-mono tabular-nums text-ink-2 w-12 text-center">
          {Math.round(zoom * 100)}%
        </span>
        <button
          type="button"
          onClick={() => setZoom((z) => Math.min(4, z + 0.25))}
          className="min-h-[34px] min-w-[34px] rounded-lg bg-elevated inline-flex items-center justify-center"
          aria-label="Zoom in"
        >
          <ZoomIn className="w-4 h-4" />
        </button>
        <button
          type="button"
          onClick={() => setRotation((r) => (r + 90) % 360)}
          className="min-h-[34px] min-w-[34px] rounded-lg bg-elevated inline-flex items-center justify-center"
          aria-label="Rotate"
        >
          <RotateCw className="w-4 h-4" />
        </button>
      </div>

      <div className="relative overflow-auto max-h-[70vh] min-h-[300px] flex items-center justify-center bg-black p-4">
        {status === 'loading' && !fetchFailed && (
          <div className="absolute inset-0 flex flex-col items-center justify-center gap-2 text-xs text-slate-300 pointer-events-none">
            <Loader2 className="w-6 h-6 animate-spin text-drive" />
            <span>Loading preview from Telegram...</span>
          </div>
        )}
        {status === 'error' || fetchFailed ? (
          <div className="flex flex-col items-center gap-3 text-center p-6 rounded-xl bg-surface/90 border border-[var(--border-subtle)]">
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
        ) : (
          imgSrc ? (
            <img
              src={imgSrc}
              alt={node.name}
              onLoad={() => setStatus('loaded')}
              onError={() => setStatus('error')}
              style={{ transform: `scale(${zoom}) rotate(${rotation}deg)` }}
              className={`max-w-full max-h-[64vh] object-contain transition-transform duration-150 ${
                status === 'loaded' ? 'opacity-100' : 'opacity-0'
              }`}
            />
          ) : null
        )}
      </div>
    </div>
  );
}
