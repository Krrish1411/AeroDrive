import { useEffect, useRef, useState } from 'react';
import { ArrowLeft, ChevronRight, RefreshCw } from 'lucide-react';
import { useDriveStore } from '../../stores/useDriveStore';
import type { NodeDTO } from '../../lib/types';
import { CategoryFilterDropdown } from './CategoryFilterDropdown';

const CATEGORY_LABELS: Record<string, string> = {
  photo: 'Photos',
  video: 'Videos',
  doc: 'Documents',
  audio: 'Audio',
  archive: 'Archives',
  other: 'Others',
};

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
  onRefresh?: () => void;
  onPaste: () => void;
  onCancelClipboard: () => void;
}

export function DriveGridHeader({
  drive,
  breadcrumbs,
  clipboard,
  onNavigateBreadcrumb,
  onDropOnBreadcrumb,
  onRefresh,
  onPaste,
  onCancelClipboard,
}: DriveGridHeaderProps) {
  const scrollRef = useRef<HTMLDivElement>(null);
  const [dragOverCrumbId, setDragOverCrumbId] = useState<string | null>(null);
  const category = useDriveStore((s) => s.category);
  const setCategory = useDriveStore((s) => s.setCategory);
  const isFiltered = category !== 'all';
  const visibleCrumbs: DriveBreadcrumb[] = isFiltered
    ? [breadcrumbs[0], { id: '__category__', name: CATEGORY_LABELS[category] ?? category }]
    : breadcrumbs;

  useEffect(() => {
    const el = scrollRef.current;
    if (el) {
      el.scrollLeft = el.scrollWidth;
    }
  }, [visibleCrumbs.length]);

  const handleDrop = (bc: DriveBreadcrumb, idx: number, e: React.DragEvent) => {
    setDragOverCrumbId(null);
    if (bc.id === '__category__' || idx === visibleCrumbs.length - 1) return;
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

  const handleCrumbClick = (idx: number) => {
    if (isFiltered) {
      if (idx === 0) {
        setCategory('all');
        onNavigateBreadcrumb(0);
      }
      return;
    }
    onNavigateBreadcrumb(idx);
  };

  const collapseMobile = visibleCrumbs.length > 3;

  return (
    <>
      <div className="flex items-center justify-between gap-2 px-3 md:px-5 py-2.5 text-xs text-ink-2">
        <div className="flex items-center gap-1 min-w-0 flex-1">
          {visibleCrumbs.length > 1 && (
            <button
              type="button"
              onClick={() => handleCrumbClick(visibleCrumbs.length - 2)}
              aria-label="Go up one folder"
              className="min-h-[44px] min-w-[44px] sm:min-h-[32px] sm:min-w-[32px] rounded-md hover:bg-hover inline-flex items-center justify-center shrink-0 text-ink-2 hover:text-ink"
            >
              <ArrowLeft className="w-3.5 h-3.5" />
            </button>
          )}
          <nav aria-label="Folder path" ref={scrollRef} className="flex items-center gap-1 min-w-0 overflow-x-auto no-scrollbar">
            {visibleCrumbs.map((bc, idx) => {
              const isLast = idx === visibleCrumbs.length - 1;
              const hideOnMobile = collapseMobile && idx > 0 && idx < visibleCrumbs.length - 2;
              const showEllipsisBefore = collapseMobile && idx === visibleCrumbs.length - 2;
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
                    aria-current={isLast ? 'page' : undefined}
                    onClick={() => handleCrumbClick(idx)}
                    onDragOver={(e) => {
                      if (bc.id === '__category__' || isLast || !e.dataTransfer.types.includes('application/x-aerodrive-nodes')) return;
                      e.preventDefault();
                      e.dataTransfer.dropEffect = 'move';
                      setDragOverCrumbId(bc.id);
                    }}
                    onDragLeave={() => setDragOverCrumbId((cur) => (cur === bc.id ? null : cur))}
                    onDrop={(e) => handleDrop(bc, idx, e)}
                    title={bc.name}
                    className={`min-h-[44px] md:min-h-[28px] px-2 py-1 rounded-md hover:bg-hover max-w-[200px] truncate ${
                      dragOverCrumbId === bc.id ? 'ring-2 ring-drive bg-[var(--accent-drive-soft)]' : ''
                    } ${isLast ? 'text-ink font-medium' : 'text-ink-2'}`}
                  >
                    {bc.name}
                  </button>
                </div>
              );
            })}
          </nav>
        </div>
        {onRefresh && (
          <button type="button" onClick={onRefresh} aria-label="Refresh files" className="md:hidden min-h-[44px] min-w-[44px] rounded-lg hover:bg-hover inline-flex items-center justify-center text-ink-2 shrink-0">
            <RefreshCw className="w-4 h-4" />
          </button>
        )}
        <CategoryFilterDropdown />
      </div>

      {clipboard && clipboard.drive === drive && (
        <div role="status" aria-live="polite" className="px-3 md:px-5 py-2 bg-[var(--accent-drive-soft)] border-b border-[var(--accent-drive-border)] flex flex-wrap items-center justify-between gap-2 text-xs">
          <span className="font-medium text-drive">
            {clipboard.ids.length} {clipboard.ids.length === 1 ? 'item' : 'items'} ready to{' '}
            {clipboard.mode === 'cut' ? 'move' : 'copy'} here
          </span>
          <div className="flex items-center gap-2 shrink-0">
            <button
              type="button"
              onClick={onPaste}
              className="min-h-[44px] sm:min-h-[32px] px-3 rounded-lg bg-drive text-canvas font-semibold shrink-0 whitespace-nowrap"
            >
              Paste Here
            </button>
            <button
              type="button"
              onClick={onCancelClipboard}
              className="min-h-[44px] sm:min-h-[32px] px-2.5 rounded-lg bg-surface border border-[var(--border-subtle)] text-ink-2 hover:bg-hover shrink-0 whitespace-nowrap"
            >
              Cancel
            </button>
          </div>
        </div>
      )}
    </>
  );
}
