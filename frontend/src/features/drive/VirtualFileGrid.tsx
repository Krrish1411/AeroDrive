import { useEffect, useMemo, useRef, useState } from 'react';
import { useVirtualizer } from '@tanstack/react-virtual';
import { ChevronRight, FolderOpen } from 'lucide-react';
import { apiRequest } from '../../lib/api';
import { useMarqueeSelect } from '../../hooks/useMarqueeSelect';
import { useTouchDrag } from '../../hooks/useTouchDrag';
import { useDriveStore } from '../../stores/useDriveStore';
import { useUiStore } from '../../stores/useUiStore';
import type { NodeDTO } from '../../lib/types';
import { FileActionMenu } from './FileActionMenu';
import { CategoryFilterDropdown } from './CategoryFilterDropdown';
import { FileCard } from './FileCard';
import { TouchDragGhost } from './TouchDragGhost';
import { MoveFolderModal } from './MoveFolderModal';
import { RenameModal } from './RenameModal';
import { SelectionActionBar } from './SelectionActionBar';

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
  const [menuState, setMenuState] = useState<{ node: NodeDTO; x: number; y: number } | null>(null);
  const [renameTarget, setRenameTarget] = useState<NodeDTO | null>(null);
  const [moveTargets, setMoveTargets] = useState<string[] | null>(null);
  const [selectedIds, setSelectedIds] = useState<string[]>([]);
  const [clipboard, setClipboard] = useState<{ mode: 'cut' | 'copy'; ids: string[]; drive: 'normal' | 'vault' } | null>(null);
  const lastClickedIdxRef = useRef<number | null>(null);

  const drive = useDriveStore((s) => s.drive);
  const items = useDriveStore((s) => s.items);
  const loading = useDriveStore((s) => s.loading);
  const error = useDriveStore((s) => s.error);
  const viewMode = useDriveStore((s) => s.viewMode);
  const breadcrumbs = useDriveStore((s) => s.breadcrumbs);
  const currentParentId = useDriveStore((s) => s.parentId);
  const searchQuery = useDriveStore((s) => s.searchQuery);
  const openFolder = useDriveStore((s) => s.openFolder);
  const navigateBreadcrumb = useDriveStore((s) => s.navigateBreadcrumb);
  const fetchNodes = useDriveStore((s) => s.fetchNodes);
  const fetchStats = useDriveStore((s) => s.fetchStats);
  const openPlayer = useUiStore((s) => s.openPlayer);
  const showToast = useUiStore((s) => s.showToast);

  const toggleSelect = (id: string, shiftKey?: boolean) => {
    const idx = items.findIndex((n) => n.id === id);
    if (shiftKey && lastClickedIdxRef.current !== null && idx >= 0) {
      const [lo, hi] = [Math.min(lastClickedIdxRef.current, idx), Math.max(lastClickedIdxRef.current, idx)];
      setSelectedIds((p) => Array.from(new Set([...p, ...items.slice(lo, hi + 1).map((n) => n.id)])));
    } else setSelectedIds((p) => (p.includes(id) ? p.filter((x) => x !== id) : [...p, id]));
    if (idx >= 0) lastClickedIdxRef.current = idx;
  };
  const selectAll = () => setSelectedIds(items.map((n) => n.id));
  const clearSelection = () => setSelectedIds([]);
  const marquee = useMarqueeSelect(setSelectedIds);

  useEffect(() => {
    setSelectedIds([]);
    lastClickedIdxRef.current = null;
  }, [drive, currentParentId, searchQuery]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') setSelectedIds([]); };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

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
  const folders = useMemo(() => items.filter((n) => n.node_type === 'folder' || n.node_type === 'zip_folder'), [items]);
  const files = useMemo(() => items.filter((n) => n.node_type !== 'folder' && n.node_type !== 'zip_folder'), [items]);
  const cols = computeColumns(containerWidth, listMode);
  const rowCount = Math.ceil(files.length / cols);
  const estimatedRowH = listMode ? 60 : Math.ceil(((containerWidth - (cols - 1) * 12) / cols) * 0.625 + 60 + 12);

  const virtualizer = useVirtualizer({
    count: rowCount,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => estimatedRowH,
    overscan: 4,
  });

  useEffect(() => {
    virtualizer.measure();
  }, [cols, listMode, containerWidth, virtualizer]);

  const handleOpenNode = (node: NodeDTO) => {
    if (node.node_type === 'folder' || node.node_type === 'zip_folder') {
      openFolder(node.id, node.name);
      void fetchNodes();
      return;
    }
    openPlayer(node);
  };

  const handleTrash = async (ids: string[]) => {
    try {
      await apiRequest('/api/v1/nodes/trash', { method: 'POST', body: JSON.stringify({ drive, node_ids: ids }) });
      clearSelection();
      showToast(`Moved ${ids.length} item${ids.length === 1 ? '' : 's'} to Trash`);
      await Promise.all([fetchNodes(), fetchStats()]);
    } catch (err) { showToast(err instanceof Error ? err.message : 'Failed to trash item'); }
  };

  const handleCut = (ids: string[]) => { setClipboard({ mode: 'cut', ids, drive }); showToast(`Cut ${ids.length} item${ids.length === 1 ? '' : 's'} — open target folder to Paste`); };
  const handleCopy = (ids: string[]) => { setClipboard({ mode: 'copy', ids, drive }); showToast(`Copied ${ids.length} item${ids.length === 1 ? '' : 's'} — open target folder to Paste`); };

  const handlePaste = async () => {
    if (!clipboard || clipboard.ids.length === 0) return;
    try {
      if (clipboard.mode === 'copy') {
        await apiRequest('/api/v1/nodes/copy', { method: 'POST', body: JSON.stringify({ drive: clipboard.drive, node_ids: clipboard.ids, target_parent_id: currentParentId }) });
      } else {
        for (const id of clipboard.ids) await apiRequest(`/api/v1/nodes/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify({ drive: clipboard.drive, parent_id: currentParentId }) });
        setClipboard(null);
      }
      clearSelection();
      showToast('Pasted successfully');
      await Promise.all([fetchNodes(), fetchStats()]);
    } catch (err) { showToast(err instanceof Error ? err.message : 'Paste failed'); }
  };

  const handleDropSelectedHere = async (target: NodeDTO, overrideIds?: string[]) => {
    const raw = overrideIds ?? selectedIds;
    const ids = raw.filter((id) => id !== target.id);
    if (!ids.length) return;
    try {
      await Promise.all(ids.map((id) => apiRequest(`/api/v1/nodes/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify({ drive, parent_id: target.id }) })));
      clearSelection();
      showToast(`Moved ${ids.length} item(s) to "${target.name}"`);
      await Promise.all([fetchNodes(), fetchStats()]);
    } catch (err) { showToast(err instanceof Error ? err.message : 'Move failed'); }
  };

  const touchDrag = useTouchDrag((folderId, ids) => {
    const target = items.find((n) => n.id === folderId);
    if (target) void handleDropSelectedHere(target, ids);
  });
  const cardTouch = (node: NodeDTO) => ({
    onCardTouchStart: (e: React.TouchEvent) => {
      if (e.touches.length !== 1) return;
      const ids = selectedIds.includes(node.id) ? selectedIds : [node.id];
      touchDrag.startPending(e.touches[0].clientX, e.touches[0].clientY, ids, node.name);
    },
    onCardTouchMove: (e: React.TouchEvent) => { if (e.touches.length === 1) touchDrag.move(e.touches[0].clientX, e.touches[0].clientY); },
    onCardTouchEnd: touchDrag.end,
    onCardTouchCancel: touchDrag.cancel,
  });

  const gridStyle = useMemo<React.CSSProperties>(
    () => ({ gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` }),
    [cols]
  );

  return (
    <div className="flex flex-col flex-1 min-h-0">
      <div className="flex items-center justify-between gap-2 px-3 md:px-5 py-2.5 text-xs text-ink-2">
        <div className="flex items-center gap-1 min-w-0 overflow-x-auto">
          {breadcrumbs.map((bc, idx) => (
            <div key={bc.id} className="inline-flex items-center gap-1 shrink-0">
              {idx > 0 && <ChevronRight className="w-3.5 h-3.5 text-ink-muted" />}
              <button
                type="button"
                onClick={() => { navigateBreadcrumb(idx); void fetchNodes(); }}
                onDragOver={(e) => { e.preventDefault(); e.dataTransfer.dropEffect = 'move'; }}
                onDrop={(e) => {
                  e.preventDefault();
                  try {
                    const ids = JSON.parse(e.dataTransfer.getData('application/x-aerodrive-nodes')) as string[];
                    if (Array.isArray(ids) && ids.length) void handleDropSelectedHere({ id: bc.id, name: bc.name } as NodeDTO, ids);
                  } catch { /* ignore */ }
                }}
                className={`px-2 py-1 rounded-md hover:bg-hover ${idx === breadcrumbs.length - 1 ? 'text-ink font-medium' : 'text-ink-2'}`}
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
            {clipboard.ids.length} {clipboard.ids.length === 1 ? 'item' : 'items'} ready to {clipboard.mode === 'cut' ? 'move' : 'copy'} here
          </span>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => void handlePaste()}
              className="min-h-[32px] px-3 rounded-lg bg-drive text-canvas font-semibold"
            >
              Paste Here
            </button>
            <button
              type="button"
              onClick={() => setClipboard(null)}
              className="min-h-[32px] px-2.5 rounded-lg bg-surface border border-[var(--border-subtle)] text-ink-2 hover:bg-hover"
            >
              Cancel
            </button>
          </div>
        </div>
      )}
      <SelectionActionBar
        selectedCount={selectedIds.length}
        onRename={() => {
          const target = items.find((n) => n.id === selectedIds[0]);
          if (target) setRenameTarget(target);
        }}
        onMove={() => setMoveTargets(selectedIds)}
        onCopy={() => handleCopy(selectedIds)}
        onCut={() => handleCut(selectedIds)}
        onTrash={() => void handleTrash(selectedIds)}
        onSelectAll={selectAll}
        onClear={clearSelection}
      />

      <div ref={scrollRef} onMouseDown={marquee.onMouseDown} className={`flex-1 overflow-y-auto px-3 md:px-5 pb-20 md:pb-6 ${touchDrag.drag.active ? 'touch-none select-none' : ''}`}>
        {marquee.rect && (
          <div
            style={marquee.rect}
            className="pointer-events-none fixed z-30 border border-drive bg-drive/15 rounded-sm"
          />
        )}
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
          <div className="space-y-4">
            {folders.length > 0 && (
              <section>
                <h2 className="text-[11px] font-semibold uppercase tracking-wider text-ink-muted mb-2">Folders</h2>
                <div className={listMode ? 'grid grid-cols-1 gap-2' : 'grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 gap-3'}>
                  {folders.map((node) => (
                    <FileCard key={node.id} node={node} drive={drive} listMode={listMode} selected={selectedIds.includes(node.id)} selectedCount={selectedIds.length} selectedIds={selectedIds} isDropTarget={touchDrag.drag.hoveredFolderId === node.id} {...cardTouch(node)} onOpen={handleOpenNode} onToggleSelect={(id, shift) => toggleSelect(id, shift)} onLongPress={(n) => { try { navigator.vibrate?.(15); } catch { /* ignore */ } if (!selectedIds.includes(n.id)) toggleSelect(n.id); }} onDropSelectedHere={(t) => void handleDropSelectedHere(t)} onDropIdsOnFolder={(t, ids) => void handleDropSelectedHere(t, ids)} onOpenMenu={(n, e) => setMenuState({ node: n, x: e.clientX, y: e.clientY })} />
                  ))}
                </div>
              </section>
            )}
            {files.length > 0 && (
              <section>
                {folders.length > 0 && <h2 className="text-[11px] font-semibold uppercase tracking-wider text-ink-muted mb-2">Files</h2>}
                <div style={{ height: `${virtualizer.getTotalSize()}px`, position: 'relative', width: '100%' }}>
                  {virtualizer.getVirtualItems().map((vRow) => {
                    const start = vRow.index * cols;
                    const slice = files.slice(start, start + cols);
                    return (
                      <div key={vRow.key} data-index={vRow.index} ref={virtualizer.measureElement} style={{ position: 'absolute', top: 0, left: 0, width: '100%', transform: `translate3d(0, ${vRow.start}px, 0)` }} className="pb-3">
                        <div style={gridStyle} className="grid gap-3">
                          {slice.map((node) => (
                            <FileCard key={node.id} node={node} drive={drive} listMode={listMode} selected={selectedIds.includes(node.id)} selectedCount={selectedIds.length} selectedIds={selectedIds} isDropTarget={touchDrag.drag.hoveredFolderId === node.id} {...cardTouch(node)} onOpen={handleOpenNode} onToggleSelect={(id, shift) => toggleSelect(id, shift)} onLongPress={(n) => { try { navigator.vibrate?.(15); } catch { /* ignore */ } if (!selectedIds.includes(n.id)) toggleSelect(n.id); }} onDropSelectedHere={(t) => void handleDropSelectedHere(t)} onDropIdsOnFolder={(t, ids) => void handleDropSelectedHere(t, ids)} onOpenMenu={(n, e) => setMenuState({ node: n, x: e.clientX, y: e.clientY })} />
                          ))}
                        </div>
                      </div>
                    );
                  })}
                </div>
              </section>
            )}
          </div>
        )}
      </div>

      {menuState && (
        <FileActionMenu
          node={menuState.node}
          drive={drive}
          x={menuState.x}
          y={menuState.y}
          hasClipboard={Boolean(clipboard && clipboard.ids.length > 0)}
          onClose={() => setMenuState(null)}
          onOpen={handleOpenNode}
          onRename={(n) => setRenameTarget(n)}
          onMove={(ids) => setMoveTargets(ids)}
          onCut={handleCut}
          onCopy={handleCopy}
          onPaste={() => void handlePaste()}
          onColorChange={(n, color) => {
            void apiRequest(`/api/v1/nodes/${encodeURIComponent(n.id)}`, { method: 'PATCH', body: JSON.stringify({ drive, color }) })
              .then(() => { showToast('Folder color updated'); return fetchNodes(); })
              .catch((err) => showToast(err instanceof Error ? err.message : 'Color update failed'));
          }}
          onTrash={(ids) => void handleTrash(ids)}
        />
      )}

      {renameTarget && (
        <RenameModal node={renameTarget} drive={drive} onClose={() => setRenameTarget(null)} onRenamed={() => { showToast('Renamed successfully'); void fetchNodes(); }} onError={(msg) => showToast(msg)} />
      )}
      {moveTargets && (
        <MoveFolderModal drive={drive} nodeIds={moveTargets} onClose={() => setMoveTargets(null)} onMoved={() => { clearSelection(); showToast('Moved successfully'); void Promise.all([fetchNodes(), fetchStats()]); }} onError={(msg) => showToast(msg)} />
      )}
      <TouchDragGhost active={touchDrag.drag.active} x={touchDrag.drag.x} y={touchDrag.drag.y} label={touchDrag.drag.label} count={touchDrag.drag.ids.length} isFolder={items.find((n) => n.id === touchDrag.drag.ids[0])?.node_type === 'folder'} />
    </div>
  );
}
