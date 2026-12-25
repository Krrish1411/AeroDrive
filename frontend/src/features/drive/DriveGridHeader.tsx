import { ChevronRight } from 'lucide-react';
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
  return (
    <>
      <div className="flex items-center justify-between gap-2 px-3 md:px-5 py-2.5 text-xs text-ink-2">
        <div className="flex items-center gap-1 min-w-0 overflow-x-auto">
          {breadcrumbs.map((bc, idx) => (
            <div key={bc.id} className="inline-flex items-center gap-1 shrink-0">
              {idx > 0 && <ChevronRight className="w-3.5 h-3.5 text-ink-muted" />}
              <button
                type="button"
                onClick={() => onNavigateBreadcrumb(idx)}
                onDragOver={(e) => {
                  e.preventDefault();
                  e.dataTransfer.dropEffect = 'move';
                }}
                onDrop={(e) => {
                  e.preventDefault();
                  try {
                    const ids = JSON.parse(
                      e.dataTransfer.getData('application/x-aerodrive-nodes')
                    ) as string[];
                    if (Array.isArray(ids) && ids.length) {
                      onDropOnBreadcrumb({ id: bc.id, name: bc.name } as NodeDTO, ids);
                    }
                  } catch {
                    /* ignore */
                  }
                }}
                className={`px-2 py-1 rounded-md hover:bg-hover ${
                  idx === breadcrumbs.length - 1 ? 'text-ink font-medium' : 'text-ink-2'
                }`}
              >
                {bc.name}
              </button>
            </div>
          ))}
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
