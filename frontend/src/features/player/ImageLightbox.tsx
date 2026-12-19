import { useState } from 'react';
import { RotateCw, ZoomIn, ZoomOut } from 'lucide-react';
import { buildStreamUrl } from '../../lib/api';
import type { DriveType, NodeDTO } from '../../lib/types';

interface ImageLightboxProps {
  node: NodeDTO;
  drive: DriveType;
}

export function ImageLightbox({ node, drive }: ImageLightboxProps) {
  const [zoom, setZoom] = useState(1);
  const [rotation, setRotation] = useState(0);
  const url = buildStreamUrl(drive, node.id);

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

      <div className="overflow-auto max-h-[70vh] min-h-[300px] flex items-center justify-center bg-black p-4">
        <img
          src={url}
          alt={node.name}
          style={{ transform: `scale(${zoom}) rotate(${rotation}deg)` }}
          className="max-w-full max-h-[64vh] object-contain transition-transform duration-150"
        />
      </div>
    </div>
  );
}
