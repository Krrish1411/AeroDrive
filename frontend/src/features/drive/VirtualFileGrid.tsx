import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useVirtualizer } from '@tanstack/react-virtual';
import { apiRequest } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';
import { useDriveKeyboardNav } from '../../hooks/useDriveKeyboardNav';
import { useLinuxWheelAccel } from '../../hooks/useLinuxWheelAccel';
import { useMarqueeSelect } from '../../hooks/useMarqueeSelect';
import { useTouchDrag } from '../../hooks/useTouchDrag';
import { getDriveScrollOffset, setDriveScrollOffset, useDriveStore } from '../../stores/useDriveStore';
import { useUiStore } from '../../stores/useUiStore';
import type { NodeDTO } from '../../lib/types';
import { computeFileColumns, computeFolderColumns } from './driveGridLayout';
import { moveDroppedNodes, pasteClipboardNodes } from './drivePaste';
import { useDriveGridShortcuts } from './useDriveGridShortcuts';
import { FileActionMenu } from './FileActionMenu';
import { DriveGridHeader } from './DriveGridHeader';
import { EmptyFolderState } from './EmptyFolderState';
import { FileCard } from './FileCard';
import { TouchDragGhost } from './TouchDragGhost';
import { MoveFolderModal } from './MoveFolderModal';
import { RenameModal } from './RenameModal';
import { SelectionActionBar } from './SelectionActionBar';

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
  const lastClickedIdxRef = useRef<number | null>(null);
  const clipboard = useDriveStore((s) => s.clipboard);
  const setClipboard = useDriveStore((s) => s.setClipboard);
  const selectAllLoaded = useDriveStore((s) => s.selectAllLoaded);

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

  const listMode = viewMode === 'list';
  const folders = useMemo(() => items.filter((n) => n.node_type === 'folder' || n.node_type === 'zip_folder'), [items]);
  const files = useMemo(() => items.filter((n) => n.node_type !== 'folder' && n.node_type !== 'zip_folder'), [items]);
  const orderedNodes = useMemo(() => [...folders, ...files], [folders, files]);
  const orderedNodesRef = useRef<NodeDTO[]>(orderedNodes); orderedNodesRef.current = orderedNodes;
  const toggleSelect = useCallback((id: string, shiftKey?: boolean, additive?: boolean) => {
    const list = orderedNodesRef.current; const idx = list.findIndex((n) => n.id === id);
    if (shiftKey && lastClickedIdxRef.current !== null && idx >= 0) {
      const [lo, hi] = [Math.min(lastClickedIdxRef.current, idx), Math.max(lastClickedIdxRef.current, idx)];
      const rangeIds = list.slice(lo, hi + 1).map((n) => n.id);
      setSelectedIds((p) => (additive ? Array.from(new Set([...p, ...rangeIds])) : rangeIds));
      setFocusedId(id);
    } else {
      setSelectedIds((p) => (p.includes(id) ? p.filter((x) => x !== id) : [...p, id]));
      if (idx >= 0) { lastClickedIdxRef.current = idx; setFocusedId(id); }
    }
  }, [setSelectedIds]);
  const handleSelectSingle = useCallback((id: string) => {
    setSelectedIds([id]); setFocusedId(id);
    const idx = orderedNodesRef.current.findIndex((n) => n.id === id);
    if (idx >= 0) lastClickedIdxRef.current = idx;
  }, [setSelectedIds]);
  const selectedSet = useMemo(() => new Set(selectedIds), [selectedIds]);
  const selectAll = () => selectAllLoaded();
  const marquee = useMarqueeSelect(setSelectedIds, scrollRef, () => useDriveStore.getState().selectedIds);

  useEffect(() => { setSelectedIds([]); setFocusedId(null); lastClickedIdxRef.current = null; }, [drive, currentParentId, searchQuery, category, setSelectedIds]);
  const scrollKey = `${drive}:${currentParentId}:${category}:${searchQuery}`;
  useEffect(() => {
    if (items.length === 0) return;
    const saved = getDriveScrollOffset(scrollKey);
    const raf = requestAnimationFrame(() => { if (scrollRef.current) scrollRef.current.scrollTop = saved; });
    return () => cancelAnimationFrame(raf);
  }, [scrollKey, items.length > 0]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    const el = scrollRef.current; if (!el) return;
    const ro = new ResizeObserver((entries) => { const w = entries[0]?.contentRect.width; if (w) setContainerWidth(w); });
    ro.observe(el); return () => ro.disconnect();
  }, []);
  const folderCols = computeFolderColumns(containerWidth, listMode);
  const virtualizeFolders = folders.length > 50;
  const folderVirtualizer = useVirtualizer({
    count: virtualizeFolders ? Math.ceil(folders.length / folderCols) : 0,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => (listMode ? 60 : 76),
    overscan: 4,
  });
  const cols = computeFileColumns(containerWidth, listMode);
  const rowCount = Math.ceil(files.length / cols);
  const estimatedRowH = listMode ? 60 : Math.ceil(((containerWidth - (cols - 1) * 12) / cols) * 0.625 + 60 + 12);
  useLayoutEffect(() => { setFilesOffsetTop(filesContainerRef.current?.offsetTop ?? 0); }, [folders.length, files.length, cols, listMode, containerWidth]);
  const virtualizer = useVirtualizer({ count: rowCount, getScrollElement: () => scrollRef.current, estimateSize: () => estimatedRowH, scrollMargin: filesOffsetTop, overscan: 4 });
  useEffect(() => { virtualizer.measure(); }, [cols, listMode, containerWidth, filesOffsetTop, virtualizer]);

  const handleOpenNode = useCallback((node: NodeDTO) => {
    if (node.node_type === 'folder' || node.node_type === 'zip_folder') { openFolder(node.id, node.name); void fetchNodes(); return; }
    openPlayer(node);
  }, [openFolder, fetchNodes, openPlayer]);

  const handleTrash = async (ids: string[]) => {
    try {
      await apiRequest('/api/v1/nodes/trash', { method: 'POST', body: JSON.stringify({ drive, node_ids: ids }) });
      clearSelection();
      showToast(`Moved ${ids.length} item${ids.length === 1 ? '' : 's'} to Trash`, {
        actionLabel: 'Undo',
        onAction: () => { void apiRequest('/api/v1/nodes/restore', { method: 'POST', body: JSON.stringify({ drive, node_ids: ids }) }).then(() => Promise.all([fetchNodes(), fetchStats()])).then(() => showToast('Restored from Trash')).catch((err) => showToast(formatUserError(err, 'Failed to restore from Trash'))); },
      });
      await Promise.all([fetchNodes(), fetchStats()]);
    } catch (err) { showToast(formatUserError(err, 'Failed to trash item')); }
  };

  const handleCut = (ids: string[]) => { setClipboard({ mode: 'cut', ids, drive: useDriveStore.getState().drive, sourceParentId: useDriveStore.getState().parentId }); showToast(`Cut ${ids.length} item${ids.length === 1 ? '' : 's'} — open target folder to Paste`); };
  const handleCopy = (ids: string[]) => { setClipboard({ mode: 'copy', ids, drive: useDriveStore.getState().drive, sourceParentId: useDriveStore.getState().parentId }); showToast(`Copied ${ids.length} item${ids.length === 1 ? '' : 's'} — open target folder to Paste`); };
  const handlePaste = async () => {
    const active = useDriveStore.getState().clipboard;
    if (!active) return;
    await pasteClipboardNodes({ clipboard: active, clearClipboard: () => setClipboard(null), updateClipboard: setClipboard, clearSelection, showToast, refresh: async () => { await Promise.all([fetchNodes(), fetchStats()]); } });
  };
  useDriveGridShortcuts({ menuState, renameTarget, moveTargets, setMenuState, setRenameTarget, setMoveTargets, setSelectedIds, onTrash: (ids) => void handleTrash(ids), onCopy: handleCopy, onCut: handleCut, onPaste: () => void handlePaste() });
  useDriveKeyboardNav({
    nodes: orderedNodes, scopeKey: scrollKey, cols, folderCount: folders.length, folderCols,
    scrollToNodeIndex: (nodeIdx) => {
      if (nodeIdx < folders.length) {
        if (virtualizeFolders) folderVirtualizer.scrollToIndex(Math.floor(nodeIdx / folderCols), { align: 'auto' });
      } else {
        virtualizer.scrollToIndex(Math.floor((nodeIdx - folders.length) / cols), { align: 'auto' });
      }
    },
    focusedId, setFocusedId, selectedIds, setSelectedIds, onOpenNode: handleOpenNode,
    onGoUp: () => { navigateBreadcrumb(breadcrumbs.length - 2); void fetchNodes(); },
    canGoUp: breadcrumbs.length > 1, containerRef: scrollRef, isListView: listMode,
  });

  const handleDropSelectedHere = useCallback(async (target: NodeDTO, overrideIds?: string[]) => {
    const st = useDriveStore.getState();
    await moveDroppedNodes(st.drive, target, overrideIds ?? st.selectedIds, clearSelection, async () => { await Promise.all([fetchNodes(), fetchStats()]); }, showToast);
  }, [clearSelection, fetchNodes, fetchStats, showToast]);
  const handleDropIdsOnFolder = useCallback((t: NodeDTO, ids: string[]) => { void handleDropSelectedHere(t, ids); }, [handleDropSelectedHere]);
  const handleLongPress = useCallback((n: NodeDTO) => { try { navigator.vibrate?.(15); } catch { /* ignore */ } toggleSelect(n.id); }, [toggleSelect]);
  const handleOpenMenu = useCallback((n: NodeDTO, e: React.MouseEvent<HTMLElement>) => setMenuState({ node: n, x: e.clientX, y: e.clientY }), []);
  const itemsRef = useRef(items); itemsRef.current = items;
  const handleTouchDrop = useCallback((folderId: string, ids: string[]) => { const target = itemsRef.current.find((n) => n.id === folderId); if (target) void handleDropSelectedHere(target, ids); }, [handleDropSelectedHere]);
  const touchDrag = useTouchDrag(handleTouchDrop, scrollRef);
  const { startPending, move, end, cancel } = touchDrag;
  const selectedSetRef = useRef(selectedSet); selectedSetRef.current = selectedSet;
  const selectedIdsRef = useRef(selectedIds); selectedIdsRef.current = selectedIds;
  const handleCardTouchStart = useCallback((node: NodeDTO, e: React.TouchEvent) => { if (e.touches.length === 1 && selectedSetRef.current.has(node.id)) startPending(e.touches[0].clientX, e.touches[0].clientY, selectedIdsRef.current, node.name); }, [startPending]);
  const handleCardTouchMove = useCallback((_node: NodeDTO, e: React.TouchEvent) => { if (e.touches.length === 1) move(e.touches[0].clientX, e.touches[0].clientY); }, [move]);
  const hasSelection = selectedIds.length > 0;
  const renderCard = (node: NodeDTO) => (
    <FileCard key={node.id} node={node} drive={drive} listMode={listMode} selected={selectedSet.has(node.id)} focused={focusedId === node.id} hasSelection={hasSelection} isCut={clipboard?.mode === 'cut' && clipboard.ids.includes(node.id)} isDropTarget={touchDrag.drag.hoveredFolderId === node.id} isBeingDragged={touchDrag.drag.active && touchDrag.drag.ids.includes(node.id)} onCardTouchStart={handleCardTouchStart} onCardTouchMove={handleCardTouchMove} onCardTouchEnd={end} onCardTouchCancel={cancel} onOpen={handleOpenNode} onSelectSingle={handleSelectSingle} onToggleSelect={toggleSelect} onLongPress={handleLongPress} onDropIdsOnFolder={handleDropIdsOnFolder} onOpenMenu={handleOpenMenu} />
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
        onScroll={(e) => setDriveScrollOffset(scrollKey, e.currentTarget.scrollTop)}
        onMouseDown={marquee.onMouseDown}
        onClick={(e) => { if (marquee.consumeJustDragged()) return; if ((e.target as HTMLElement).closest('[data-file-card]') === null && selectedIds.length > 0) clearSelection(); }}
        className={`flex-1 overflow-y-auto overscroll-y-contain [-webkit-overflow-scrolling:touch] px-3 md:px-5 pb-36 md:pb-8 ${touchDrag.drag.active ? 'touch-none select-none' : ''}`}
      >
        {marquee.rect && createPortal(
          <div style={marquee.rect} className="pointer-events-none fixed z-30 border border-drive bg-drive/15 rounded-sm" />,
          document.body
        )}
        {error ? (
          <div className="rounded-xl p-6 bg-[var(--status-danger-soft)] text-danger text-sm text-center space-y-2.5">
            <p>{error}</p>
            <button type="button" onClick={() => void fetchNodes()} className="min-h-[44px] md:min-h-[34px] px-4 rounded-lg bg-surface border border-[var(--border-subtle)] text-xs font-medium text-ink hover:bg-hover">Retry</button>
          </div>
        ) : loading && items.length === 0 ? (
          <div aria-busy="true" className="grid grid-cols-2 md:grid-cols-3 lg:grid-cols-4 gap-3 py-2">
            <span className="sr-only">Loading files...</span>
            {Array.from({ length: 8 }, (_, i) => (<div key={i} className="rounded-xl border border-[var(--border-subtle)] bg-surface overflow-hidden"><div className="aspect-[16/10] aero-skeleton aero-skeleton-delayed" /><div className="p-2.5 space-y-2"><div className="h-3 w-3/4 rounded aero-skeleton aero-skeleton-delayed" /><div className="h-2.5 w-1/3 rounded aero-skeleton aero-skeleton-delayed" /></div></div>))}
          </div>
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
              .catch((err) => showToast(formatUserError(err, 'Color update failed')));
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
      <TouchDragGhost active={touchDrag.drag.active} ghostRef={touchDrag.ghostRef} label={touchDrag.drag.label} count={touchDrag.drag.ids.length} isFolder={items.find((n) => n.id === touchDrag.drag.ids[0])?.node_type === 'folder'} />
    </div>
  );
}
