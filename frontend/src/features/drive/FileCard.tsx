import { memo, useCallback, useEffect, useRef, useState } from 'react';
import { Capacitor } from '@capacitor/core';
import { Archive, Check, File, FileText, Film, Folder, Image as ImageIcon, MoreVertical, Music, Play } from 'lucide-react';
import { buildThumbUrl, formatBytes } from '../../lib/api';
import { createDragGhostCanvas } from '../../lib/dragGhost';
import { folderIconColorClass, folderIconStyle } from '../../lib/folderColors';
import { useAuthedMediaUrl } from '../../hooks/useAuthedMediaUrl';
import { usePdfThumbFallback } from '../../hooks/usePdfThumbFallback';
import { useDriveStore } from '../../stores/useDriveStore';
import { useUiStore } from '../../stores/useUiStore';
import type { DriveType, NodeDTO } from '../../lib/types';
import { FileCardListRow } from './FileCardListRow';

interface FileCardProps {
  node: NodeDTO;
  drive: DriveType;
  listMode?: boolean;
  selected?: boolean;
  hasSelection?: boolean;
  focused?: boolean;
  onOpen: (node: NodeDTO) => void;
  onSelectSingle?: (nodeId: string) => void;
  onToggleSelect?: (nodeId: string, shiftKey?: boolean, additive?: boolean) => void;
  onLongPress?: (node: NodeDTO) => void;
  onOpenMenu?: (node: NodeDTO, e: React.MouseEvent<HTMLElement>) => void;
  onDropSelectedHere?: (targetFolder: NodeDTO) => void;
  onDropIdsOnFolder?: (targetFolder: NodeDTO, ids: string[]) => void;
  isDropTarget?: boolean;
  isBeingDragged?: boolean;
  isCut?: boolean;
  onCardTouchStart?: (node: NodeDTO, e: React.TouchEvent) => void;
  onCardTouchMove?: (node: NodeDTO, e: React.TouchEvent) => void;
  onCardTouchEnd?: () => void;
  onCardTouchCancel?: () => void;
}

const loadedThumbUrls = new Set<string>();
function markThumbLoaded(url: string): void {
  if (loadedThumbUrls.has(url)) return;
  if (loadedThumbUrls.size >= 300) { const o = loadedThumbUrls.values().next().value; if (o) loadedThumbUrls.delete(o); }
  loadedThumbUrls.add(url);
}
if (typeof window !== 'undefined') window.addEventListener('aerodrive:vault-locked', () => { loadedThumbUrls.clear(); });
const activeDraggedIds = new Set<string>();
let lastThumbCacheVersion = 0;

const isTouchDevice =
  Capacitor.isNativePlatform() ||
  (typeof window !== 'undefined' &&
    (window.matchMedia?.('(pointer: coarse)').matches || 'ontouchstart' in window));

function NodeIcon({ node }: { node: NodeDTO }) {
  if (node.node_type === 'folder' || node.node_type === 'zip_folder') {
    return <Folder className={`w-6 h-6 ${folderIconColorClass(node.color)}`} style={folderIconStyle(node.color)} />;
  }
  switch (node.category) {
    case 'photo': return <ImageIcon className="w-6 h-6 text-drive" />;
    case 'video': return <Film className="w-6 h-6 text-drive" />;
    case 'doc': return <FileText className="w-6 h-6 text-ink-2" />;
    case 'audio': return <Music className="w-6 h-6 text-vault" />;
    case 'archive': return <Archive className="w-6 h-6 text-warn" />;
    default: return <File className="w-6 h-6 text-ink-2" />;
  }
}

export const FileCard = memo(function FileCard({
  node,
  drive,
  listMode,
  selected = false,
  hasSelection = false,
  focused = false,
  onOpen, onSelectSingle, onToggleSelect, onLongPress, onOpenMenu, onDropIdsOnFolder,
  isDropTarget = false, isBeingDragged = false, isCut = false,
  onCardTouchStart, onCardTouchMove, onCardTouchEnd, onCardTouchCancel,
}: FileCardProps) {
  const [thumbFailed, setThumbFailed] = useState(false);
  const [thumbLoaded, setThumbLoaded] = useState(false);
  const [dragOver, setDragOver] = useState(false);
  const pressTimerRef = useRef<number | null>(null);
  const startPosRef = useRef<{ x: number; y: number } | null>(null);
  const didLongPressRef = useRef(false);
  const lastOpenedRef = useRef<{ id: string; ts: number }>({ id: '', ts: 0 });
  const thumbCacheVersion = useUiStore((s) => s.thumbCacheVersion);

  useEffect(() => { setThumbFailed(false); setThumbLoaded(false); }, [node.id, drive]);
  useEffect(() => { if (node.thumb_available) setThumbFailed(false); }, [node.thumb_available, thumbCacheVersion]);
  useEffect(() => () => { if (pressTimerRef.current !== null) window.clearTimeout(pressTimerRef.current); }, []);

  const clearPressTimer = useCallback(() => {
    if (pressTimerRef.current !== null) { window.clearTimeout(pressTimerRef.current); pressTimerRef.current = null; }
    startPosRef.current = null;
  }, []);

  const handleTouchStart = useCallback((e: React.TouchEvent) => {
    if (e.touches.length !== 1) return;
    clearPressTimer();
    startPosRef.current = { x: e.touches[0].clientX, y: e.touches[0].clientY };
    didLongPressRef.current = false;
    if (hasSelection && selected) return;
    pressTimerRef.current = window.setTimeout(() => {
      didLongPressRef.current = true;
      pressTimerRef.current = null;
      if (hasSelection && onToggleSelect) onToggleSelect(node.id);
      else onLongPress?.(node);
    }, 420);
  }, [clearPressTimer, hasSelection, node, onLongPress, onToggleSelect, selected]);
  const handleTouchMove = useCallback((e: React.TouchEvent) => {
    if (!startPosRef.current || e.touches.length !== 1) return;
    if (Math.hypot(e.touches[0].clientX - startPosRef.current.x, e.touches[0].clientY - startPosRef.current.y) > 8) clearPressTimer();
  }, [clearPressTimer]);
  const openOnce = useCallback(() => {
    const now = Date.now();
    if (lastOpenedRef.current.id === node.id && now - lastOpenedRef.current.ts < 180) return;
    lastOpenedRef.current = { id: node.id, ts: now };
    onOpen(node);
  }, [node, onOpen]);
  const handleClick = useCallback((e: React.MouseEvent) => {
    if (didLongPressRef.current) { didLongPressRef.current = false; e.preventDefault(); e.stopPropagation(); return; }
    if (!isTouchDevice) {
      if (e.detail >= 2) {
        e.preventDefault();
        openOnce();
        return;
      }
      if ((e.ctrlKey || e.metaKey || e.shiftKey) && onToggleSelect) {
        e.preventDefault();
        onToggleSelect(node.id, e.shiftKey, e.ctrlKey || e.metaKey);
        return;
      }
      if (onSelectSingle) onSelectSingle(node.id); else useDriveStore.getState().setSelectedIds([node.id]);
      return;
    }
    if (hasSelection && onToggleSelect) {
      e.preventDefault();
      onToggleSelect(node.id, e.shiftKey, e.ctrlKey || e.metaKey);
      return;
    }
    openOnce();
  }, [hasSelection, node.id, onSelectSingle, onToggleSelect, openOnce]);
  const handleDoubleClick = useCallback((e: React.MouseEvent) => {
    if (isTouchDevice) return;
    e.preventDefault();
    openOnce();
  }, [openOnce]);
  const handleDragStart = useCallback((e: React.DragEvent) => {
    e.dataTransfer.effectAllowed = 'move';
    const curSelected = useDriveStore.getState().selectedIds;
    const ids = selected && curSelected.length > 0 ? curSelected : [node.id];
    activeDraggedIds.clear(); ids.forEach((id) => activeDraggedIds.add(id));
    e.dataTransfer.setData('application/x-aerodrive-nodes', JSON.stringify(ids));
    const isDir = node.node_type === 'folder' || node.node_type === 'zip_folder';
    const title = ids.length > 1 ? `Moving ${ids.length} items` : `${isDir ? 'Folder' : 'File'}: ${node.name}`;
    const canvas = createDragGhostCanvas(title, isDir);
    document.body.appendChild(canvas);
    e.dataTransfer.setDragImage(canvas, -16, -16);
    window.requestAnimationFrame(() => canvas.remove());
  }, [node.id, node.name, node.node_type, selected]);
  const isFolder = node.node_type === 'folder' || node.node_type === 'zip_folder';
  const handleDragEnd = useCallback(() => { activeDraggedIds.clear(); setDragOver(false); }, []);
  const handleDragOver = useCallback((e: React.DragEvent) => {
    if (!isFolder || activeDraggedIds.has(node.id) || !e.dataTransfer.types.includes('application/x-aerodrive-nodes')) return;
    e.preventDefault(); e.dataTransfer.dropEffect = 'move'; setDragOver(true);
  }, [isFolder, node.id]);
  const handleDrop = useCallback((e: React.DragEvent) => {
    if (!isFolder || activeDraggedIds.has(node.id)) { setDragOver(false); return; }
    e.preventDefault(); setDragOver(false);
    try {
      const ids = JSON.parse(e.dataTransfer.getData('application/x-aerodrive-nodes')) as string[];
      if (Array.isArray(ids) && ids.length > 0 && !ids.includes(node.id)) onDropIdsOnFolder?.(node, ids);
    } catch { /* ignore invalid drag data */ }
  }, [isFolder, node, onDropIdsOnFolder]);
  const handleContextMenu = useCallback((e: React.MouseEvent<HTMLElement>) => {
    e.preventDefault();
    if (isTouchDevice || didLongPressRef.current) { e.stopPropagation(); return; }
    if (!selected) {
      if (onSelectSingle) onSelectSingle(node.id); else useDriveStore.getState().setSelectedIds([node.id]);
    }
    onOpenMenu?.(node, e);
  }, [node, onOpenMenu, onSelectSingle, selected]);

  const handleDragLeave = useCallback(() => setDragOver(false), []);
  const onTouchS = useCallback((e: React.TouchEvent) => { handleTouchStart(e); if (selected) onCardTouchStart?.(node, e); }, [handleTouchStart, node, onCardTouchStart, selected]);
  const onTouchM = useCallback((e: React.TouchEvent) => { handleTouchMove(e); if (selected) onCardTouchMove?.(node, e); }, [handleTouchMove, node, onCardTouchMove, selected]);
  const onTouchE = useCallback(() => { clearPressTimer(); onCardTouchEnd?.(); }, [clearPressTimer, onCardTouchEnd]);
  const onTouchC = useCallback(() => { clearPressTimer(); onCardTouchCancel?.(); }, [clearPressTimer, onCardTouchCancel]);

  if (thumbCacheVersion !== lastThumbCacheVersion) {
    loadedThumbUrls.clear();
    lastThumbCacheVersion = thumbCacheVersion;
  }
  const isZipFolder = node.node_type === 'zip_folder';
  const isImage = node.category === 'photo' || node.mime_type.startsWith('image/');
  const isVideo = node.category === 'video' || node.mime_type.startsWith('video/') || /\.(mp4|m4v|mov|webm|mkv|avi)$/i.test(node.name);
  const isPdf = node.mime_type === 'application/pdf' || /\.pdf$/i.test(node.name);
  const wantsThumb = !thumbFailed && ((node.thumb_available && (isImage || isVideo || isPdf)) || isImage || isVideo);
  const thumbUrl = wantsThumb
    ? `${buildThumbUrl(drive, node.id)}&v=${thumbCacheVersion}&u=${node.updated_at || 0}`
    : null;
  const { src: thumbSrc, failed: thumbFetchFailed } = useAuthedMediaUrl(thumbUrl, `${node.updated_at || node.id}:${thumbCacheVersion}`);
  const showThumb = wantsThumb && Boolean(thumbSrc) && !thumbFetchFailed;
  const pdfFallbackSrc = usePdfThumbFallback(isPdf && (!wantsThumb || thumbFetchFailed || thumbFailed), drive, node, `${node.updated_at || 0}:${thumbCacheVersion}`);
  const effectiveThumbSrc = showThumb ? thumbSrc : pdfFallbackSrc;
  const isThumbReady = thumbLoaded || (Boolean(effectiveThumbSrc) && loadedThumbUrls.has(effectiveThumbSrc!));

  if (listMode || isFolder) {
    return (
      <FileCardListRow
        node={node} listMode={listMode} isZipFolder={isZipFolder} isTouchDevice={isTouchDevice}
        selected={selected} hasSelection={hasSelection} focused={focused} dragOver={dragOver} isDropTarget={isDropTarget} isCut={isCut}
        onDragStart={handleDragStart} onDragEnd={handleDragEnd} onDragOver={handleDragOver} onDragLeave={handleDragLeave} onDrop={handleDrop}
        onClick={handleClick} onDoubleClick={handleDoubleClick} onOpen={onOpen} onOpenMenu={onOpenMenu}
        onTouchStart={onTouchS} onTouchMove={onTouchM} onTouchEnd={onTouchE} onTouchCancel={onTouchC} onContextMenu={handleContextMenu}
      />
    );
  }

  return (
    <div
      role="group"
      aria-label={node.name}
      tabIndex={0}
      draggable={!isTouchDevice}
      data-file-card="true"
      data-node-id={node.id}
      data-drop-folder-id={isFolder ? node.id : undefined}
      onDragStart={handleDragStart}
      onDragEnd={handleDragEnd}
      onDragOver={handleDragOver}
      onDragLeave={handleDragLeave}
      onDrop={handleDrop}
      onClick={handleClick}
      onDoubleClick={handleDoubleClick}
      onKeyDown={(e) => { if (e.target !== e.currentTarget) return; if (e.nativeEvent.isComposing || e.keyCode === 229) return; if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); onOpen(node); } }}
      onTouchStart={onTouchS}
      onTouchMove={onTouchM}
      onTouchEnd={onTouchE}
      onTouchCancel={onTouchC}
      onContextMenu={handleContextMenu}
      className={`group w-full rounded-xl bg-surface border overflow-hidden text-left aero-hover-lift active:scale-[0.98] flex flex-col select-none cursor-pointer touch-pan-y transition-[transform,opacity,border-color,background-color] duration-150 ${
        isBeingDragged ? 'opacity-40 scale-95' : isCut ? 'opacity-50 border-dashed' : ''
      } ${dragOver ? 'ring-2 ring-drive bg-[var(--accent-drive-soft)] border-drive' : focused ? 'border-drive ring-2 ring-drive' : selected ? 'border-drive ring-1 ring-drive/40' : 'border-[var(--border-subtle)]'}`}
      style={{ WebkitTouchCallout: 'none' }}
    >
      <div className="relative aspect-[16/10] w-full bg-elevated/90 dark:bg-black/35 p-1 flex items-center justify-center overflow-hidden">
        {hasSelection && (
          <span
            className={`absolute top-2 left-2 z-10 w-[22px] h-[22px] rounded-full inline-flex items-center justify-center ${
              selected ? 'bg-drive text-canvas border border-drive' : 'bg-black/45 border-2 border-white/80'
            }`}
          >
            {selected && <Check className="w-3.5 h-3.5 stroke-[3]" />}
          </span>
        )}
        {effectiveThumbSrc ? (
          <>
            {!isThumbReady && <div className="absolute inset-0 aero-skeleton aero-skeleton-delayed pointer-events-none" />}
            <img src={effectiveThumbSrc} alt={node.name} draggable={false} loading="lazy" decoding="async"
              onLoad={() => { markThumbLoaded(effectiveThumbSrc); setThumbLoaded(true); }} onError={() => setThumbFailed(true)}
              className={`w-full h-full object-contain pointer-events-none select-none transition-[transform,opacity] duration-200 group-hover:scale-[1.02] ${isThumbReady ? 'opacity-100 scale-100' : 'opacity-0 scale-[1.01]'}`} />
          </>
        ) : (
          <NodeIcon node={node} />
        )}
        {isVideo && (
          <span className="w-9 h-9 rounded-full bg-black/65 text-white group-hover:bg-drive group-hover:text-canvas transition-colors flex items-center justify-center pointer-events-none absolute">
            <Play className="w-4 h-4 fill-current ml-0.5" />
          </span>
        )}
      </div>
      <div className="p-2.5 pr-1 flex items-center justify-between gap-1">
        <div className="min-w-0 flex-1 space-y-0.5">
          <p className="text-xs font-medium line-clamp-2 break-words leading-snug text-ink" title={node.name}>{node.name}</p>
          <p className="text-[11px] font-mono tabular-nums text-ink-muted">
            {node.node_type === 'folder' ? 'Folder' : formatBytes(node.size_bytes)}
          </p>
        </div>
        <button
          type="button"
          aria-label="Actions"
          onClick={(e) => {
            e.stopPropagation();
            const r = e.currentTarget.getBoundingClientRect();
            onOpenMenu?.(node, { ...e, clientX: r.right, clientY: r.bottom + 6 } as React.MouseEvent<HTMLElement>);
          }}
          className="min-h-[44px] min-w-[44px] md:min-h-[36px] md:min-w-[36px] rounded-lg hover:bg-hover inline-flex items-center justify-center text-ink-2 shrink-0"
        >
          <MoreVertical className="w-4 h-4" />
        </button>
      </div>
    </div>
  );
});
