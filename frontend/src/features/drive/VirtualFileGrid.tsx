import { useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useVirtualizer } from '@tanstack/react-virtual';
import { apiRequest } from '../../lib/api';
import { useDriveKeyboardNav } from '../../hooks/useDriveKeyboardNav';
import { useLinuxWheelAccel } from '../../hooks/useLinuxWheelAccel';
import { useMarqueeSelect } from '../../hooks/useMarqueeSelect';
import { useTouchDrag } from '../../hooks/useTouchDrag';
import { useDriveStore } from '../../stores/useDriveStore';
import { useUiStore } from '../../stores/useUiStore';
import type { NodeDTO } from '../../lib/types';
import { pasteClipboardNodes, type DriveClipboard } from './drivePaste';
import { FileActionMenu } from './FileActionMenu';
import { DriveGridHeader } from './DriveGridHeader';
import { EmptyFolderState } from './EmptyFolderState';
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

export function VirtualFileGrid({ onUploadFiles, onNewFolder }: { onUploadFiles?: () => void; onNewFolder?: () => void }) {
  const scrollRef = useRef<HTMLDivElement | null>(null);
  useLinuxWheelAccel(scrollRef);
  const filesContainerRef = useRef<HTMLDivElement | null>(null);
  const [filesOffsetTop, setFilesOffsetTop] = useState(0);
  const [containerWidth, setContainerWidth] = useState(1024);
  const [menuState, setMenuState] = useState<{ node: NodeDTO; x: number; y: number } | null>(null);
  const [renameTarget, setRenameTarget] = useState<NodeDTO | null>(null);
  const [moveTargets, setMoveTargets] = useState<string[] | null>(null);
  const [focusedId, setFocusedId] = useState<string | null>(null);
  const [clipboard, setClipboard] = useState<DriveClipboard | null>(null);
  const clipboardRef = useRef<DriveClipboard | null>(null);
  clipboardRef.current = clipboard;
  const lastClickedIdxRef = useRef<number | null>(null);

  const selectedIds = useDriveStore((s) => s.selectedIds);
  const setSelectedIds = useDriveStore((s) => s.setSelectedIds);
  const clearSelection = useDriveStore((s) => s.clearSelection);
  const drive = useDriveStore((s) => s.drive);
  const items = useDriveStore((s) => s.items);
  const totalCount = useDriveStore((s) => s.totalCount);
  const hasMore = useDriveStore((s) => s.hasMore);
  const loadingMore = useDriveStore((s) => s.loadingMore);
  const loadMore = useDriveStore((s) => s.loadMore);
  const loading = useDriveStore((s) => s.loading);
  const error = useDriveStore((s) => s.error);
  const viewMode = useDriveStore((s) => s.viewMode);
  const breadcrumbs = useDriveStore((s) => s.breadcrumbs);
  const currentParentId = useDriveStore((s) => s.parentId);
  const searchQuery = useDriveStore((s) => s.searchQuery);
  const category = useDriveStore((s) => s.category);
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
  const marquee = useMarqueeSelect(setSelectedIds, scrollRef, () => useDriveStore.getState().selectedIds);

  useEffect(() => {
    setSelectedIds([]);
    setFocusedId(null);
    lastClickedIdxRef.current = null;
  }, [drive, currentParentId, searchQuery, category, setSelectedIds]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') setSelectedIds([]); };
    const onClose = (e: Event) => {
      if (menuState) { e.preventDefault(); setMenuState(null); } else if (renameTarget) { e.preventDefault(); setRenameTarget(null); } else if (moveTargets) { e.preventDefault(); setMoveTargets(null); }
    };
    const onTrash = () => { const ids = useDriveStore.getState().selectedIds; if (ids.length > 0) void handleTrash(ids); };
    const onRename = () => { const { selectedIds: ids, items: list } = useDriveStore.getState(); const t = ids.length === 1 ? list.find((n) => n.id === ids[0]) : undefined; if (t) setRenameTarget(t); };
    const onCopyEv = () => { const ids = useDriveStore.getState().selectedIds; if (ids.length > 0) handleCopy(ids); };
    const onCutEv = () => { const ids = useDriveStore.getState().selectedIds; if (ids.length > 0) handleCut(ids); };
    const onPasteEv = () => { void handlePaste(); };
    window.addEventListener('aerodrive:close-local-overlays', onClose); window.addEventListener('keydown', onKey); window.addEventListener('aerodrive:shortcut-trash', onTrash); window.addEventListener('aerodrive:shortcut-rename', onRename); window.addEventListener('aerodrive:shortcut-copy', onCopyEv); window.addEventListener('aerodrive:shortcut-cut', onCutEv); window.addEventListener('aerodrive:shortcut-paste', onPasteEv);
    return () => { window.removeEventListener('aerodrive:close-local-overlays', onClose); window.removeEventListener('keydown', onKey); window.removeEventListener('aerodrive:shortcut-trash', onTrash); window.removeEventListener('aerodrive:shortcut-rename', onRename); window.removeEventListener('aerodrive:shortcut-copy', onCopyEv); window.removeEventListener('aerodrive:shortcut-cut', onCutEv); window.removeEventListener('aerodrive:shortcut-paste', onPasteEv); };
  }, [setSelectedIds, menuState, renameTarget, moveTargets, clipboard]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    const el = scrollRef.current; if (!el) return;
    const ro = new ResizeObserver((entries) => { const w = entries[0]?.contentRect.width; if (w) setContainerWidth(w); });
    ro.observe(el); return () => ro.disconnect();
  }, []);

  const listMode = viewMode === 'list';
  const folders = useMemo(() => items.filter((n) => n.node_type === 'folder' || n.node_type === 'zip_folder'), [items]);
  const files = useMemo(() => items.filter((n) => n.node_type !== 'folder' && n.node_type !== 'zip_folder'), [items]);
  const orderedNodes = useMemo(() => [...folders, ...files], [folders, files]);
  const folderCols = listMode ? 1 : containerWidth >= 1100 ? 4 : containerWidth >= 720 ? 3 : containerWidth >= 440 ? 2 : 1;
  const virtualizeFolders = folders.length > 50;
  const folderVirtualizer = useVirtualizer({
    count: virtualizeFolders ? Math.ceil(folders.length / folderCols) : 0,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => (listMode ? 60 : 76),
    overscan: 4,
  });
  const cols = computeColumns(containerWidth, listMode);
  const rowCount = Math.ceil(files.length / cols);
  const estimatedRowH = listMode ? 60 : Math.ceil(((containerWidth - (cols - 1) * 12) / cols) * 0.625 + 60 + 12);
  const hasSelection = selectedIds.length > 0;
  useEffect(() => { setFilesOffsetTop(filesContainerRef.current?.offsetTop ?? 0); }, [folders.length, files.length, cols, listMode, containerWidth, hasSelection]);
  const virtualizer = useVirtualizer({ count: rowCount, getScrollElement: () => scrollRef.current, estimateSize: () => estimatedRowH, scrollMargin: filesOffsetTop, overscan: 4 });
  useEffect(() => { virtualizer.measure(); }, [cols, listMode, containerWidth, filesOffsetTop, virtualizer]);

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
      showToast(`Moved ${ids.length} item${ids.length === 1 ? '' : 's'} to Trash`, {
        actionLabel: 'Undo',
        onAction: () => { void apiRequest('/api/v1/nodes/restore', { method: 'POST', body: JSON.stringify({ drive, node_ids: ids }) }).then(() => Promise.all([fetchNodes(), fetchStats()])).then(() => showToast('Restored from Trash')); },
      });
      await Promise.all([fetchNodes(), fetchStats()]);
    } catch (err) { showToast(err instanceof Error ? err.message : 'Failed to trash item'); }
  };

  const handleCut = (ids: string[]) => { setClipboard({ mode: 'cut', ids, drive: useDriveStore.getState().drive, sourceParentId: useDriveStore.getState().parentId }); showToast(`Cut ${ids.length} item${ids.length === 1 ? '' : 's'} — open target folder to Paste`); };
  const handleCopy = (ids: string[]) => { setClipboard({ mode: 'copy', ids, drive: useDriveStore.getState().drive, sourceParentId: useDriveStore.getState().parentId }); showToast(`Copied ${ids.length} item${ids.length === 1 ? '' : 's'} — open target folder to Paste`); };
  const handlePaste = async () => {
    const active = clipboardRef.current;
    if (!active) return;
    await pasteClipboardNodes({ clipboard: active, clearClipboard: () => setClipboard(null), clearSelection, showToast, refresh: async () => { await Promise.all([fetchNodes(), fetchStats()]); } });
  };
  useDriveKeyboardNav({ nodes: orderedNodes, focusedId, setFocusedId, selectedIds, setSelectedIds, onOpenNode: handleOpenNode, onGoUp: () => { navigateBreadcrumb(breadcrumbs.length - 2); void fetchNodes(); }, canGoUp: breadcrumbs.length > 1, containerRef: scrollRef, isListView: listMode });

  const handleDropSelectedHere = async (target: NodeDTO, overrideIds?: string[]) => {
    const ids = (overrideIds ?? selectedIds).filter((id) => id !== target.id);
    if (!ids.length) return;
    try {
      await Promise.all(ids.map((id) => apiRequest(`/api/v1/nodes/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify({ drive, parent_id: target.id }) })));
      clearSelection(); showToast(`Moved ${ids.length} item(s) to "${target.name}"`); await Promise.all([fetchNodes(), fetchStats()]);
    } catch (err) { showToast(err instanceof Error ? err.message : 'Move failed'); }
  };

  const touchDrag = useTouchDrag((folderId, ids) => {
    const target = items.find((n) => n.id === folderId);
    if (target) void handleDropSelectedHere(target, ids);
  }, scrollRef);
  const cardTouch = (node: NodeDTO) => ({
    onCardTouchStart: (e: React.TouchEvent) => { if (e.touches.length === 1 && selectedIds.includes(node.id)) touchDrag.startPending(e.touches[0].clientX, e.touches[0].clientY, selectedIds, node.name); },
    onCardTouchMove: (e: React.TouchEvent) => { if (e.touches.length === 1) touchDrag.move(e.touches[0].clientX, e.touches[0].clientY); },
    onCardTouchEnd: touchDrag.end,
    onCardTouchCancel: touchDrag.cancel,
  });
  const renderCard = (node: NodeDTO) => (
    <FileCard key={node.id} node={node} drive={drive} listMode={listMode} selected={selectedIds.includes(node.id)} focused={focusedId === node.id} selectedCount={selectedIds.length} selectedIds={selectedIds} isCut={clipboard?.mode === 'cut' && clipboard.ids.includes(node.id)} isDropTarget={touchDrag.drag.hoveredFolderId === node.id} isBeingDragged={touchDrag.drag.active && touchDrag.drag.ids.includes(node.id)} {...cardTouch(node)} onOpen={handleOpenNode} onToggleSelect={(id, shift) => toggleSelect(id, shift)} onLongPress={(n) => { try { navigator.vibrate?.(15); } catch { /* ignore */ } toggleSelect(n.id); }} onDropSelectedHere={(t) => void handleDropSelectedHere(t)} onDropIdsOnFolder={(t, ids) => void handleDropSelectedHere(t, ids)} onOpenMenu={(n, e) => setMenuState({ node: n, x: e.clientX, y: e.clientY })} />
  );
  const gridStyle = useMemo<React.CSSProperties>(() => ({ gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` }), [cols]);

  return (
    <div className="flex flex-col flex-1 min-h-0">
      <DriveGridHeader
        drive={drive}
        breadcrumbs={breadcrumbs}
        clipboard={clipboard}
        onNavigateBreadcrumb={(idx) => {
          navigateBreadcrumb(idx);
          void fetchNodes();
        }}
        onDropOnBreadcrumb={(target, ids) => void handleDropSelectedHere(target, ids)}
        onPaste={() => void handlePaste()}
        onCancelClipboard={() => setClipboard(null)}
      />
      <SelectionActionBar
        selectedCount={selectedIds.length} drive={drive} selectedIds={selectedIds} hidden={touchDrag.drag.active}
        onRename={() => { const t = items.find((n) => n.id === selectedIds[0]); if (t) setRenameTarget(t); }}
        onMove={() => setMoveTargets(selectedIds)} onCopy={() => handleCopy(selectedIds)} onCut={() => handleCut(selectedIds)}
        onTrash={() => void handleTrash(selectedIds)} onSelectAll={selectAll} onClear={clearSelection}
      />

      <div
        ref={scrollRef}
        onMouseDown={marquee.onMouseDown}
        onClick={(e) => { if (marquee.consumeJustDragged()) return; if ((e.target as HTMLElement).closest('[data-file-card]') === null && selectedIds.length > 0) clearSelection(); }}
        className={`flex-1 overflow-y-auto overscroll-y-contain [-webkit-overflow-scrolling:touch] px-3 md:px-5 pb-36 md:pb-8 ${touchDrag.drag.active ? 'touch-none select-none' : ''}`}
      >
        {marquee.rect && createPortal(
          <div style={marquee.rect} className="pointer-events-none fixed z-30 border border-drive bg-drive/15 rounded-sm" />,
          document.body
        )}
        {error ? (
          <div className="rounded-xl p-6 bg-[var(--status-danger-soft)] text-danger text-sm text-center">
            {error}
          </div>
        ) : loading && items.length === 0 ? (
          <div className="py-16 text-center text-sm text-ink-muted">Loading files...</div>
        ) : items.length === 0 ? (
          <EmptyFolderState searchQuery={searchQuery} onUploadFiles={onUploadFiles} onNewFolder={onNewFolder} />
        ) : (
          <div className="space-y-4">
            {folders.length > 0 && (
              <section>
                <h2 className="text-[11px] font-semibold uppercase tracking-wider text-ink-muted mb-2">Folders</h2>
                {virtualizeFolders ? (
                  <div style={{ height: `${folderVirtualizer.getTotalSize()}px`, position: 'relative', width: '100%' }}>
                    {folderVirtualizer.getVirtualItems().map((vRow) => (
                      <div key={vRow.key} style={{ position: 'absolute', top: 0, left: 0, width: '100%', transform: `translate3d(0, ${vRow.start}px, 0)` }} className="pb-2">
                        <div style={listMode ? undefined : { gridTemplateColumns: `repeat(${folderCols}, minmax(0, 1fr))` }} className={listMode ? 'grid grid-cols-1 gap-2' : 'grid gap-3'}>
                          {folders.slice(vRow.index * folderCols, vRow.index * folderCols + folderCols).map(renderCard)}
                        </div>
                      </div>
                    ))}
                  </div>
                ) : (
                  <div style={listMode ? undefined : { gridTemplateColumns: `repeat(${folderCols}, minmax(0, 1fr))` }} className={listMode ? 'grid grid-cols-1 gap-2' : 'grid gap-3'}>{folders.map(renderCard)}</div>
                )}
              </section>
            )}
            {files.length > 0 && (
              <section>
                {folders.length > 0 && <h2 className="text-[11px] font-semibold uppercase tracking-wider text-ink-muted mb-2">Files</h2>}
                <div ref={filesContainerRef} style={{ height: `${virtualizer.getTotalSize()}px`, position: 'relative', width: '100%' }}>
                  {virtualizer.getVirtualItems().map((vRow) => (
                    <div key={vRow.key} data-index={vRow.index} ref={virtualizer.measureElement} style={{ position: 'absolute', top: 0, left: 0, width: '100%', transform: `translate3d(0, ${vRow.start - virtualizer.options.scrollMargin}px, 0)` }} className="pb-3">
                      <div style={gridStyle} className="grid gap-3">{files.slice(vRow.index * cols, vRow.index * cols + cols).map(renderCard)}</div>
                    </div>
                  ))}
                </div>
              </section>
            )}
            {hasMore && (
              <div className="pt-2 flex justify-center">
                <button type="button" disabled={loadingMore} onClick={() => void loadMore()} className="min-h-[40px] px-4 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-medium text-ink hover:bg-hover disabled:opacity-50">
                  {loadingMore ? 'Loading more...' : `Load more files (${items.length} of ${totalCount})`}
                </button>
              </div>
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
