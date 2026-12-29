import { useEffect, useRef, useState } from 'react';
import { Capacitor } from '@capacitor/core';
import { Archive, Check, File, FileText, Film, Folder, Image as ImageIcon, MoreVertical, Music, Play } from 'lucide-react';
import { buildThumbUrl, formatBytes } from '../../lib/api';
import { folderIconColorClass, folderIconStyle } from '../../lib/folderColors';
import { useAuthedMediaUrl } from '../../hooks/useAuthedMediaUrl';
import { useDriveStore } from '../../stores/useDriveStore';
import type { DriveType, NodeDTO } from '../../lib/types';
import { FileCardListRow } from './FileCardListRow';

interface FileCardProps {
  node: NodeDTO;
  drive: DriveType;
  listMode?: boolean;
  selected?: boolean;
  selectedCount?: number;
  focused?: boolean;
  onOpen: (node: NodeDTO) => void;
  onToggleSelect?: (nodeId: string, shiftKey?: boolean) => void;
  selectedIds?: string[];
  onLongPress?: (node: NodeDTO) => void;
  onOpenMenu?: (node: NodeDTO, e: React.MouseEvent<HTMLElement>) => void;
  onDropSelectedHere?: (targetFolder: NodeDTO) => void;
  onDropIdsOnFolder?: (targetFolder: NodeDTO, ids: string[]) => void;
  isDropTarget?: boolean;
  isBeingDragged?: boolean;
  isCut?: boolean;
  onCardTouchStart?: (e: React.TouchEvent) => void;
  onCardTouchMove?: (e: React.TouchEvent) => void;
  onCardTouchEnd?: () => void;
  onCardTouchCancel?: () => void;
}

const loadedThumbUrls = new Set<string>();
const activeDraggedIds = new Set<string>();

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

export function FileCard({
  node,
  drive,
  listMode,
  selected = false,
  selectedCount = 0,
  focused = false,
  selectedIds,
  onOpen,
  onToggleSelect,
  onLongPress,
  onOpenMenu,
  onDropIdsOnFolder,
  isDropTarget = false,
  isBeingDragged = false,
  isCut = false,
  onCardTouchStart,
  onCardTouchMove,
  onCardTouchEnd,
  onCardTouchCancel,
}: FileCardProps) {
  const [thumbFailed, setThumbFailed] = useState(false);
  const [thumbLoaded, setThumbLoaded] = useState(false);
  const [dragOver, setDragOver] = useState(false);
  const pressTimerRef = useRef<number | null>(null);
  const startPosRef = useRef<{ x: number; y: number } | null>(null);
  const didLongPressRef = useRef(false);
  const mouseDownAtRef = useRef(0);

  useEffect(() => { setThumbFailed(false); setThumbLoaded(false); }, [node.id, drive]);
  useEffect(() => () => { if (pressTimerRef.current !== null) window.clearTimeout(pressTimerRef.current); }, []);

  const clearPressTimer = () => {
    if (pressTimerRef.current !== null) { window.clearTimeout(pressTimerRef.current); pressTimerRef.current = null; }
    startPosRef.current = null;
  };

  const handleTouchStart = (e: React.TouchEvent) => {
    if (e.touches.length !== 1) return;
    clearPressTimer();
    startPosRef.current = { x: e.touches[0].clientX, y: e.touches[0].clientY };
    didLongPressRef.current = false;
    if (selectedCount > 0 && selected) return;
    pressTimerRef.current = window.setTimeout(() => {
      didLongPressRef.current = true;
      pressTimerRef.current = null;
      if (selectedCount > 0 && onToggleSelect) onToggleSelect(node.id);
      else onLongPress?.(node);
    }, 420);
  };
  const handleTouchMove = (e: React.TouchEvent) => {
    if (!startPosRef.current || e.touches.length !== 1) return;
    if (Math.hypot(e.touches[0].clientX - startPosRef.current.x, e.touches[0].clientY - startPosRef.current.y) > 8) clearPressTimer();
  };
  const handleClick = (e: React.MouseEvent) => {
    if (didLongPressRef.current) { didLongPressRef.current = false; e.preventDefault(); e.stopPropagation(); return; }
    if (!isTouchDevice) {
      if ((e.ctrlKey || e.metaKey || e.shiftKey) && onToggleSelect) {
        e.preventDefault();
        onToggleSelect(node.id, e.shiftKey);
        return;
      }
      useDriveStore.getState().setSelectedIds([node.id]);
      return;
    }
    if (selectedCount > 0 && onToggleSelect) {
      e.preventDefault();
      onToggleSelect(node.id, e.shiftKey);
      return;
    }
    onOpen(node);
  };
  const handleDoubleClick = (e: React.MouseEvent) => {
    if (isTouchDevice) return;
    e.preventDefault();
    onOpen(node);
  };
  const handleDragStart = (e: React.DragEvent) => {
    if (!isTouchDevice && Date.now() - mouseDownAtRef.current < 140) { e.preventDefault(); return; }
    e.dataTransfer.effectAllowed = 'move';
    const ids = selected && selectedIds && selectedIds.length > 0 ? selectedIds : [node.id];
    activeDraggedIds.clear(); ids.forEach((id) => activeDraggedIds.add(id));
    e.dataTransfer.setData('application/x-aerodrive-nodes', JSON.stringify(ids));
    const isDir = node.node_type === 'folder' || node.node_type === 'zip_folder';
    const ghost = document.createElement('div');
    const cs = getComputedStyle(document.documentElement);
    const accent = cs.getPropertyValue('--accent-drive').trim() || '#38bdf8';
    const surface = cs.getPropertyValue('--bg-surface').trim() || '#111827';
    const ink = cs.getPropertyValue('--text-primary').trim() || '#f8fafc';
    const svgPath = isDir ? '<path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/>' : '<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/>';
    const title = (ids.length > 1 ? `Moving ${ids.length} items` : `${isDir ? 'Moving folder' : 'Moving'}: ${node.name}`).replace(/</g, '&lt;');
    ghost.innerHTML = `<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="${accent}" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">${svgPath}</svg><span style="max-width:200px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">${title}</span>`;
    ghost.style.cssText = `position:fixed;top:-999px;left:-999px;display:inline-flex;align-items:center;gap:8px;padding:7px 13px;border-radius:12px;background:${surface};color:${ink};font:600 12px/1.2 Inter,sans-serif;border:1.5px solid ${accent};box-shadow:0 10px 24px rgba(0,0,0,0.35);`;
    document.body.appendChild(ghost);
    e.dataTransfer.setDragImage(ghost, -16, -16);
    window.setTimeout(() => ghost.remove(), 0);
  };
  const isFolder = node.node_type === 'folder' || node.node_type === 'zip_folder';
  const handleDragEnd = () => { activeDraggedIds.clear(); setDragOver(false); };
  const handleDragOver = (e: React.DragEvent) => {
    if (!isFolder || activeDraggedIds.has(node.id)) return;
    e.preventDefault(); e.dataTransfer.dropEffect = 'move'; setDragOver(true);
  };
  const handleDrop = (e: React.DragEvent) => {
    if (!isFolder || activeDraggedIds.has(node.id)) { setDragOver(false); return; }
    e.preventDefault(); setDragOver(false);
    try {
      const ids = JSON.parse(e.dataTransfer.getData('application/x-aerodrive-nodes')) as string[];
      if (Array.isArray(ids) && ids.length > 0 && !ids.includes(node.id)) onDropIdsOnFolder?.(node, ids);
    } catch { /* ignore invalid drag data */ }
  };
  const handleContextMenu = (e: React.MouseEvent<HTMLElement>) => {
    e.preventDefault();
    if (isTouchDevice || didLongPressRef.current || selectedCount > 0) { e.stopPropagation(); return; }
    onOpenMenu?.(node, e);
  };

  const onTouchS = (e: React.TouchEvent) => { handleTouchStart(e); if (selected) onCardTouchStart?.(e); };
  const onTouchM = (e: React.TouchEvent) => { handleTouchMove(e); if (selected) onCardTouchMove?.(e); };
  const onTouchE = () => { clearPressTimer(); onCardTouchEnd?.(); };
  const onTouchC = () => { clearPressTimer(); onCardTouchCancel?.(); };

  const isZipFolder = node.node_type === 'zip_folder';
  const isImage = node.category === 'photo' || node.mime_type.startsWith('image/');
  const isPdf = node.mime_type === 'application/pdf' || /\.pdf$/i.test(node.name);
  const wantsThumb = !thumbFailed && ((node.thumb_available && (isImage || node.category === 'video' || isPdf)) || isImage);
  const { src: thumbSrc, failed: thumbFetchFailed } = useAuthedMediaUrl(wantsThumb ? buildThumbUrl(drive, node.id) : null, node.updated_at || node.id);
  const showThumb = wantsThumb && Boolean(thumbSrc) && !thumbFetchFailed;
  const isThumbReady = thumbLoaded || (Boolean(thumbSrc) && loadedThumbUrls.has(thumbSrc!));

  if (listMode || isFolder) {
    return (
      <FileCardListRow
        node={node} icon={<NodeIcon node={node} />} listMode={listMode} isZipFolder={isZipFolder} isTouchDevice={isTouchDevice}
        selected={selected} selectedCount={selectedCount} focused={focused} dragOver={dragOver} isDropTarget={isDropTarget} isCut={isCut}
        onDragStart={handleDragStart} onDragEnd={handleDragEnd} onDragOver={handleDragOver} onDragLeave={() => setDragOver(false)} onDrop={handleDrop}
        onClick={handleClick} onDoubleClick={handleDoubleClick} onOpen={onOpen} onOpenMenu={onOpenMenu}
        onTouchStart={onTouchS} onTouchMove={onTouchM} onTouchEnd={onTouchE} onTouchCancel={onTouchC} onContextMenu={handleContextMenu}
      />
    );
  }

  return (
    <div
      role="button"
      tabIndex={0}
      draggable={!isTouchDevice}
      data-file-card="true"
      data-node-id={node.id}
      data-drop-folder-id={isFolder ? node.id : undefined}
      onDragStart={handleDragStart}
      onDragEnd={handleDragEnd}
      onDragOver={handleDragOver}
      onDragLeave={() => setDragOver(false)}
      onDrop={handleDrop}
      onMouseDown={() => { mouseDownAtRef.current = Date.now(); }}
      onClick={handleClick}
      onDoubleClick={handleDoubleClick}
      onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); onOpen(node); } }}
      onTouchStart={onTouchS}
      onTouchMove={onTouchM}
      onTouchEnd={onTouchE}
      onTouchCancel={onTouchC}
      onContextMenu={handleContextMenu}
      className={`group w-full rounded-xl bg-surface border overflow-hidden text-left aero-hover-lift active:scale-[0.98] flex flex-col select-none cursor-pointer touch-pan-y transition-all duration-150 ${
        isBeingDragged ? 'opacity-40 scale-95' : isCut ? 'opacity-50 border-dashed' : ''
      } ${dragOver ? 'ring-2 ring-drive bg-[var(--accent-drive-soft)] border-drive' : focused ? 'border-drive ring-2 ring-drive' : selected ? 'border-drive ring-1 ring-drive/40' : 'border-[var(--border-subtle)]'}`}
      style={{ WebkitTouchCallout: 'none' }}
    >
      <div className="relative aspect-[16/10] w-full bg-elevated/90 dark:bg-black/35 p-1 flex items-center justify-center overflow-hidden">
        {selectedCount > 0 && (
          <span
            className={`absolute top-2 left-2 z-10 w-[22px] h-[22px] rounded-full inline-flex items-center justify-center ${
              selected ? 'bg-drive text-canvas border border-drive' : 'bg-black/45 border-2 border-white/80'
            }`}
          >
            {selected && <Check className="w-3.5 h-3.5 stroke-[3]" />}
          </span>
        )}
        {showThumb && thumbSrc ? (
          <>
            {!isThumbReady && <div className="absolute inset-0 aero-skeleton aero-skeleton-delayed pointer-events-none" />}
            <img
              src={thumbSrc}
              alt={node.name}
              draggable={false}
              loading="lazy"
              decoding="async"
              onLoad={() => { if (thumbSrc) loadedThumbUrls.add(thumbSrc); setThumbLoaded(true); }}
              onError={() => setThumbFailed(true)}
              className={`w-full h-full object-contain pointer-events-none select-none transition-all duration-200 group-hover:scale-[1.02] ${isThumbReady ? 'opacity-100 scale-100' : 'opacity-0 scale-[1.01]'}`}
            />
          </>
        ) : (
          <NodeIcon node={node} />
        )}
        {(node.category === 'video' || node.mime_type.startsWith('video/') || /\.(mp4|m4v|mov|webm|mkv|avi)$/i.test(node.name)) && (
          <span className="w-9 h-9 rounded-full bg-black/60 backdrop-blur-sm text-white group-hover:bg-drive group-hover:text-canvas transition-colors flex items-center justify-center pointer-events-none absolute">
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
          className="min-h-[36px] min-w-[36px] rounded-lg hover:bg-hover inline-flex items-center justify-center text-ink-2 shrink-0"
        >
          <MoreVertical className="w-4 h-4" />
        </button>
      </div>
    </div>
  );
}
