import { useEffect, useMemo, useRef, useState } from 'react';
import { useVirtualizer } from '@tanstack/react-virtual';
import { ChevronRight, FolderOpen } from 'lucide-react';
import { useDriveStore } from '../../stores/useDriveStore';
import { useUiStore } from '../../stores/useUiStore';
import type { NodeDTO } from '../../lib/types';
import { FileCard } from './FileCard';

function computeColumns(width: number, listMode: boolean): number {
  if (listMode) return 1;
  if (width >= 1600) return 5;
  if (width >= 1200) return 4;
  if (width >= 720) return 3;
  return 2;
}

export function VirtualFileGrid() {
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const [containerWidth, setContainerWidth] = useState(1024);

  const drive = useDriveStore((s) => s.drive);
  const items = useDriveStore((s) => s.items);
  const loading = useDriveStore((s) => s.loading);
  const error = useDriveStore((s) => s.error);
  const viewMode = useDriveStore((s) => s.viewMode);
  const breadcrumbs = useDriveStore((s) => s.breadcrumbs);
  const openFolder = useDriveStore((s) => s.openFolder);
  const navigateBreadcrumb = useDriveStore((s) => s.navigateBreadcrumb);
  const fetchNodes = useDriveStore((s) => s.fetchNodes);
  const openPlayer = useUiStore((s) => s.openPlayer);

  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    const ro = new ResizeObserver((entries) => {
      const w = entries[0]?.contentRect.width;
      if (w) setContainerWidth(w);
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const listMode = viewMode === 'list';
  const cols = computeColumns(containerWidth, listMode);
  const rowCount = Math.ceil(items.length / cols);

  const virtualizer = useVirtualizer({
    count: rowCount,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => (listMode ? 60 : 196),
    overscan: 4,
  });

  const handleOpenNode = (node: NodeDTO) => {
    if (node.node_type === 'folder' || node.node_type === 'zip_folder') {
      openFolder(node.id, node.name);
      void fetchNodes();
      return;
    }
    openPlayer(node);
  };

  const gridStyle = useMemo<React.CSSProperties>(
    () => ({ gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` }),
    [cols]
  );

  return (
    <div className="flex flex-col flex-1 min-h-0">
      <div className="flex items-center gap-1 px-3 md:px-5 py-2.5 text-xs text-ink-2 overflow-x-auto">
        {breadcrumbs.map((bc, idx) => (
          <div key={bc.id} className="inline-flex items-center gap-1 shrink-0">
            {idx > 0 && <ChevronRight className="w-3.5 h-3.5 text-ink-muted" />}
            <button
              type="button"
              onClick={() => {
                navigateBreadcrumb(idx);
                void fetchNodes();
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

      <div ref={scrollRef} className="flex-1 overflow-y-auto px-3 md:px-5 pb-20 md:pb-6">
        {error ? (
          <div className="rounded-xl p-6 bg-[var(--status-danger-soft)] text-danger text-sm text-center">
            {error}
          </div>
        ) : loading && items.length === 0 ? (
          <div className="py-16 text-center text-sm text-ink-muted">Loading files...</div>
        ) : items.length === 0 ? (
          <div className="py-20 flex flex-col items-center gap-2 text-ink-muted">
            <FolderOpen className="w-10 h-10 opacity-60" />
            <p className="text-sm">This folder is empty</p>
          </div>
        ) : (
          <div
            style={{
              height: `${virtualizer.getTotalSize()}px`,
              position: 'relative',
              width: '100%',
            }}
          >
            {virtualizer.getVirtualItems().map((vRow) => {
              const start = vRow.index * cols;
              const slice = items.slice(start, start + cols);
              return (
                <div
                  key={vRow.key}
                  style={{
                    position: 'absolute',
                    top: 0,
                    left: 0,
                    width: '100%',
                    transform: `translate3d(0, ${vRow.start}px, 0)`,
                  }}
                  className="pb-3"
                >
                  <div style={gridStyle} className="grid gap-3">
                    {slice.map((node) => (
                      <FileCard
                        key={node.id}
                        node={node}
                        drive={drive}
                        listMode={listMode}
                        onOpen={handleOpenNode}
                      />
                    ))}
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}
