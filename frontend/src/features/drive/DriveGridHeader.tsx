import { useEffect, useRef } from 'react';
import { ArrowLeft, ChevronRight } from 'lucide-react';
import type { NodeDTO } from '../../lib/types';
import { CategoryFilterDropdown } from './CategoryFilterDropdown';

export interface DriveBreadcrumb {
  id: string;
  name: string;
}

export interface DriveClipboard {
  mode: 'cut' | 'copy';
  ids: string[];
  drive: 'normal' | 'vault';
}

interface DriveGridHeaderProps {
  drive: 'normal' | 'vault';
  breadcrumbs: DriveBreadcrumb[];
  clipboard: DriveClipboard | null;
  onNavigateBreadcrumb: (idx: number) => void;
  onDropOnBreadcrumb: (target: NodeDTO, ids: string[]) => void;
  onPaste: () => void;
  onCancelClipboard: () => void;
}

export function DriveGridHeader({
  drive,
  breadcrumbs,
  clipboard,
  onNavigateBreadcrumb,
  onDropOnBreadcrumb,
  onPaste,
  onCancelClipboard,
}: DriveGridHeaderProps) {
  const scrollRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const el = scrollRef.current;
    if (el) {
      el.scrollLeft = el.scrollWidth;
    }
  }, [breadcrumbs.length]);

  const handleDrop = (bc: DriveBreadcrumb, e: React.DragEvent) => {
    e.preventDefault();
    try {
      const ids = JSON.parse(e.dataTransfer.getData('application/x-aerodrive-nodes')) as string[];
      if (Array.isArray(ids) && ids.length) {
        onDropOnBreadcrumb({ id: bc.id, name: bc.name } as NodeDTO, ids);
      }
    } catch {
      /* ignore */
    }
  };

  const collapseMobile = breadcrumbs.length > 3;

  return (
    <>
      <div className="flex items-center justify-between gap-2 px-3 md:px-5 py-2.5 text-xs text-ink-2">
        <div className="flex items-center gap-1 min-w-0 flex-1">
          {breadcrumbs.length > 1 && (
            <button
              type="button"
              onClick={() => onNavigateBreadcrumb(breadcrumbs.length - 2)}
              aria-label="Go up one folder"
              className="min-h-[32px] min-w-[32px] rounded-md hover:bg-hover inline-flex items-center justify-center shrink-0 text-ink-2 hover:text-ink"
            >
              <ArrowLeft className="w-3.5 h-3.5" />
            </button>
          )}
          <div ref={scrollRef} className="flex items-center gap-1 min-w-0 overflow-x-auto no-scrollbar">
            {breadcrumbs.map((bc, idx) => {
              const hideOnMobile = collapseMobile && idx > 0 && idx < breadcrumbs.length - 2;
              const showEllipsisBefore = collapseMobile && idx === breadcrumbs.length - 2;
              return (
                <div
                  key={bc.id}
                  className={`${hideOnMobile ? 'hidden sm:inline-flex' : 'inline-flex'} items-center gap-1 shrink-0`}
                >
                  {showEllipsisBefore && (
                    <span className="inline-flex sm:hidden items-center gap-1 text-ink-muted">
                      <ChevronRight className="w-3.5 h-3.5" />
                      <span className="px-1">…</span>
                    </span>
                  )}
                  {idx > 0 && <ChevronRight className="w-3.5 h-3.5 text-ink-muted" />}
                  <button
                    type="button"
                    onClick={() => onNavigateBreadcrumb(idx)}
                    onDragOver={(e) => {
                      e.preventDefault();
                      e.dataTransfer.dropEffect = 'move';
                    }}
                    onDrop={(e) => handleDrop(bc, e)}
                    className={`px-2 py-1 rounded-md hover:bg-hover ${
                      idx === breadcrumbs.length - 1 ? 'text-ink font-medium' : 'text-ink-2'
                    }`}
                  >
                    {bc.name}
                  </button>
                </div>
              );
            })}
          </div>
        </div>
        <CategoryFilterDropdown />
      </div>

      {clipboard && clipboard.drive === drive && (
        <div className="px-3 md:px-5 py-2 bg-[var(--accent-drive-soft)] border-b border-[var(--accent-drive-border)] flex items-center justify-between gap-2 text-xs">
          <span className="font-medium text-drive">
            {clipboard.ids.length} {clipboard.ids.length === 1 ? 'item' : 'items'} ready to{' '}
            {clipboard.mode === 'cut' ? 'move' : 'copy'} here
          </span>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={onPaste}
              className="min-h-[32px] px-3 rounded-lg bg-drive text-canvas font-semibold"
            >
              Paste Here
            </button>
            <button
              type="button"
              onClick={onCancelClipboard}
              className="min-h-[32px] px-2.5 rounded-lg bg-surface border border-[var(--border-subtle)] text-ink-2 hover:bg-hover"
            >
              Cancel
            </button>
          </div>
        </div>
      )}
    </>
  );
}
