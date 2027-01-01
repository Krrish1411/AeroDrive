import { createPortal } from 'react-dom';
import { File, Folder } from 'lucide-react';

interface TouchDragGhostProps {
  active: boolean;
  x: number;
  y: number;
  label: string;
  count: number;
  isFolder: boolean;
}

export function TouchDragGhost({ active, x, y, label, count, isFolder }: TouchDragGhostProps) {
  if (!active || typeof document === 'undefined') return null;
  const clampedX = Math.max(12, Math.min(x - 40, window.innerWidth - 180));
  const clampedY = Math.max(48, Math.min(y - 56, window.innerHeight - 64));
  return createPortal(
    <div
      aria-hidden="true"
      className="fixed top-0 left-0 z-[9999] pointer-events-none flex items-center gap-2 max-w-[220px] rounded-xl border border-[var(--accent-drive-border)] bg-surface/95 px-3 py-2 text-xs font-medium text-ink shadow-2xl shadow-black/60 backdrop-blur-md will-change-transform motion-reduce:transition-none"
      style={{ transform: `translate3d(${Math.round(clampedX)}px, ${Math.round(clampedY)}px, 0)` }}
    >
      {isFolder ? (
        <Folder className="h-4 w-4 shrink-0 text-drive" />
      ) : (
        <File className="h-4 w-4 shrink-0 text-drive" />
      )}
      <span className="truncate">{label}</span>
      {count > 1 && (
        <span className="shrink-0 rounded-full bg-drive px-1.5 py-0.5 text-[10px] font-semibold text-slate-950">
          {count}
        </span>
      )}
    </div>,
    document.body
  );
}
