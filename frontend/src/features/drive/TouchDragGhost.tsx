import { createPortal } from 'react-dom';
import { File, Folder } from 'lucide-react';
import type { RefObject } from 'react';

interface TouchDragGhostProps {
  active: boolean;
  ghostRef: RefObject<HTMLDivElement | null>;
  label: string;
  count: number;
  isFolder: boolean;
}

export function TouchDragGhost({ active, ghostRef, label, count, isFolder }: TouchDragGhostProps) {
  if (!active || typeof document === 'undefined') return null;
  return createPortal(
    <div
      ref={ghostRef}
      aria-hidden="true"
      className="fixed top-0 left-0 z-[var(--z-drag)] pointer-events-none flex items-center gap-2 max-w-[220px] rounded-xl border border-[var(--accent-drive-border)] bg-surface px-3 py-2 text-xs font-medium text-ink shadow-lg will-change-transform motion-reduce:transition-none"
      style={{ transform: 'translate3d(-9999px, -9999px, 0)' }}
    >
      {isFolder ? (
        <Folder className="h-4 w-4 shrink-0 text-drive" />
      ) : (
        <File className="h-4 w-4 shrink-0 text-drive" />
      )}
      <span className="truncate">{label}</span>
      {count > 1 && (
        <span className="shrink-0 rounded-full bg-drive px-1.5 py-0.5 text-[10px] font-semibold text-canvas">
          {count}
        </span>
      )}
    </div>,
    document.body
  );
}
