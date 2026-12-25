import { useEffect, useRef, useState } from 'react';
import {
  Archive,
  File,
  FileText,
  Film,
  Folder,
  Image as ImageIcon,
  MoreVertical,
  Music,
} from 'lucide-react';
import { buildThumbUrl, formatBytes } from '../../lib/api';
import { folderIconColorClass } from '../../lib/folderColors';
import { useAuthedMediaUrl } from '../../hooks/useAuthedMediaUrl';
import { useUiStore } from '../../stores/useUiStore';
import type { DriveType, NodeDTO } from '../../lib/types';

interface FileCardProps {
  node: NodeDTO;
  drive: DriveType;
  listMode?: boolean;
  selected?: boolean;
  selectedCount?: number;
  onOpen: (node: NodeDTO) => void;
  onToggleSelect?: (nodeId: string, shiftKey?: boolean) => void;
  selectedIds?: string[];
  onLongPress?: (node: NodeDTO) => void;
  onOpenMenu?: (node: NodeDTO, e: React.MouseEvent<HTMLElement>) => void;
  onDropSelectedHere?: (targetFolder: NodeDTO) => void;
  onDropIdsOnFolder?: (targetFolder: NodeDTO, ids: string[]) => void;
  isDropTarget?: boolean;
  onCardTouchStart?: (e: React.TouchEvent) => void;
  onCardTouchMove?: (e: React.TouchEvent) => void;
  onCardTouchEnd?: () => void;
  onCardTouchCancel?: () => void;
}

function NodeIcon({ node }: { node: NodeDTO }) {
  if (node.node_type === 'folder') {
    return <Folder className={`w-6 h-6 ${folderIconColorClass(node.color)}`} />;
  }
  if (node.node_type === 'zip_folder') return <Archive className="w-6 h-6 text-drive" />;
  switch (node.category) {
    case 'photo':
      return <ImageIcon className="w-6 h-6 text-drive" />;
    case 'video':
      return <Film className="w-6 h-6 text-drive" />;
    case 'doc':
      return <FileText className="w-6 h-6 text-ink-2" />;
    case 'audio':
      return <Music className="w-6 h-6 text-vault" />;
    case 'archive':
      return <Archive className="w-6 h-6 text-warn" />;
    default:
      return <File className="w-6 h-6 text-ink-2" />;
  }
}

export function FileCard({
  node,
  drive,
  listMode,
  selected = false,
  selectedCount = 0,
  selectedIds,
  onOpen,
  onToggleSelect,
  onLongPress,
  onOpenMenu,
  onDropIdsOnFolder,
  isDropTarget = false,
  onCardTouchStart,
  onCardTouchMove,
  onCardTouchEnd,
  onCardTouchCancel,
}: FileCardProps) {
  const [thumbFailed, setThumbFailed] = useState(false);
  const [dragOver, setDragOver] = useState(false);
  const pressTimerRef = useRef<number | null>(null);
  const startPosRef = useRef<{ x: number; y: number } | null>(null);
  const didLongPressRef = useRef(false);

  const syncState = useUiStore((s) => s.syncState);
  useEffect(() => {
    setThumbFailed(false);
  }, [node.id, drive]);
  useEffect(() => {
    if (syncState === 'synced') setThumbFailed(false);
  }, [syncState]);

  useEffect(() => {
    return () => {
      if (pressTimerRef.current !== null) {
        window.clearTimeout(pressTimerRef.current);
      }
    };
  }, []);

  const clearPressTimer = () => {
    if (pressTimerRef.current !== null) {
      window.clearTimeout(pressTimerRef.current);
      pressTimerRef.current = null;
    }
    startPosRef.current = null;
  };

  const handleTouchStart = (e: React.TouchEvent) => {
    if (selectedCount > 0) return;
    if (e.touches.length !== 1) return;
    clearPressTimer();
    startPosRef.current = { x: e.touches[0].clientX, y: e.touches[0].clientY };
    didLongPressRef.current = false;
    pressTimerRef.current = window.setTimeout(() => { didLongPressRef.current = true; pressTimerRef.current = null; onLongPress?.(node); }, 450);
  };
  const handleTouchMove = (e: React.TouchEvent) => {
    if (!startPosRef.current || e.touches.length !== 1) return;
    if (Math.abs(e.touches[0].clientX - startPosRef.current.x) > 10 || Math.abs(e.touches[0].clientY - startPosRef.current.y) > 10) clearPressTimer();
  };
  const handleClick = (e: React.MouseEvent) => {
    if (didLongPressRef.current) { didLongPressRef.current = false; e.preventDefault(); e.stopPropagation(); return; }
    if (((e.ctrlKey || e.metaKey || e.shiftKey) || selectedCount > 0) && onToggleSelect) { e.preventDefault(); onToggleSelect(node.id, e.shiftKey); return; }
    onOpen(node);
  };

  const handleDragStart = (e: React.DragEvent) => {
    e.dataTransfer.effectAllowed = 'move';
    const ids = selected && selectedIds && selectedIds.length > 0 ? selectedIds : [node.id];
    e.dataTransfer.setData('application/x-aerodrive-nodes', JSON.stringify(ids));
  };
  const handleDragOver = (e: React.DragEvent) => {
    if (node.node_type !== 'folder') return;
    e.preventDefault();
    e.dataTransfer.dropEffect = 'move';
    setDragOver(true);
  };
  const handleDrop = (e: React.DragEvent) => {
    if (node.node_type !== 'folder') return;
    e.preventDefault();
    setDragOver(false);
    try {
      const raw = e.dataTransfer.getData('application/x-aerodrive-nodes');
      const ids = JSON.parse(raw) as string[];
      if (Array.isArray(ids) && ids.length > 0) onDropIdsOnFolder?.(node, ids);
    } catch { /* ignore invalid drag data */ }
  };

  const isFolder = node.node_type === 'folder' || node.node_type === 'zip_folder';
  const isZipFolder = node.node_type === 'zip_folder';
  const isImage = node.category === 'photo' || node.mime_type.startsWith('image/');
  const wantsThumb = !thumbFailed && (node.thumb_available || isImage) && (isImage || node.category === 'video');
  const { src: thumbSrc, failed: thumbFetchFailed } = useAuthedMediaUrl(
    wantsThumb ? buildThumbUrl(drive, node.id) : null,
    node.updated_at || node.id,
  );
  const showThumb = wantsThumb && Boolean(thumbSrc) && !thumbFetchFailed;

  const handleContextMenu = (e: React.MouseEvent<HTMLElement>) => {
    e.preventDefault();
    if (isCoarsePointer || didLongPressRef.current || selectedCount > 0) { e.stopPropagation(); return; }
    onOpenMenu?.(node, e);
  };
  const isCoarsePointer = typeof window !== 'undefined' && window.matchMedia?.('(pointer: coarse)').matches;
  const onTouchS = (e: React.TouchEvent) => { handleTouchStart(e); if (selected) onCardTouchStart?.(e); };
  const onTouchM = (e: React.TouchEvent) => { handleTouchMove(e); if (selected) onCardTouchMove?.(e); };
  const onTouchE = () => { clearPressTimer(); onCardTouchEnd?.(); };
  const onTouchC = () => { clearPressTimer(); onCardTouchCancel?.(); };

  if (listMode || isFolder) {
    return (
      <div
        role="button"
        tabIndex={0}
        draggable={!isCoarsePointer}
        data-file-card="true"
        data-node-id={node.id}
        data-drop-folder-id={node.node_type === 'folder' ? node.id : undefined}
        onDragStart={handleDragStart}
        onDragOver={handleDragOver}
        onDragLeave={() => setDragOver(false)}
        onDrop={handleDrop}
        onClick={handleClick}
        onKeyDown={(e) => {
          if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); onOpen(node); }
        }}
        onTouchStart={onTouchS}
        onTouchMove={onTouchM}
        onTouchEnd={onTouchE}
        onTouchCancel={onTouchC}
        onContextMenu={handleContextMenu}
        className={`w-full min-h-[52px] px-3 rounded-xl bg-surface border flex items-center gap-2.5 text-left aero-hover-lift select-none cursor-pointer transition-transform duration-150 motion-reduce:transition-none ${
          dragOver || isDropTarget ? 'ring-2 ring-drive bg-drive/10 border-drive scale-[1.02]' : selected ? 'border-drive ring-1 ring-drive/40' : 'border-[var(--border-subtle)]'
        }`}
        style={{ WebkitTouchCallout: 'none' }}
      >
        <NodeIcon node={node} />
        <div className="min-w-0 flex-1">
          <p className="text-sm font-medium truncate text-ink">{node.name}</p>
          {isZipFolder && (
            <span className="inline-block text-[10px] font-mono px-1.5 py-0.5 rounded bg-[var(--accent-drive-soft)] text-drive">
              Virtual ZIP Folder
            </span>
          )}
        </div>
        {listMode && (
          <span className="text-xs font-mono tabular-nums text-ink-2 shrink-0">
            {node.node_type === 'folder' ? 'Folder' : formatBytes(node.size_bytes)}
          </span>
        )}
        {node.node_type === 'folder' && (dragOver || isDropTarget) && (
          <span className="shrink-0 px-2 py-0.5 rounded-full bg-drive/20 border border-drive/50 text-[10px] font-semibold text-drive">
            Drop here
          </span>
        )}
        <button
          type="button"
          aria-label="Actions"
          onClick={(e) => { e.stopPropagation(); onOpenMenu?.(node, e); }}
          className="min-h-[36px] min-w-[36px] rounded-lg hover:bg-hover inline-flex items-center justify-center text-ink-2 shrink-0"
        >
          <MoreVertical className="w-4 h-4" />
        </button>
      </div>
    );
  }

  return (
    <div
      role="button"
      tabIndex={0}
      draggable={!isCoarsePointer}
      data-file-card="true"
      data-node-id={node.id}
      data-drop-folder-id={node.node_type === 'folder' ? node.id : undefined}
      onDragStart={handleDragStart}
      onDragOver={handleDragOver}
      onDragLeave={() => setDragOver(false)}
      onDrop={handleDrop}
      onClick={handleClick}
      onKeyDown={(e) => {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault();
          onOpen(node);
        }
      }}
      onTouchStart={onTouchS}
      onTouchMove={onTouchM}
      onTouchEnd={onTouchE}
      onTouchCancel={onTouchC}
      onContextMenu={handleContextMenu}
      className={`w-full rounded-xl bg-surface border overflow-hidden text-left aero-hover-lift flex flex-col select-none cursor-pointer ${
        dragOver ? 'ring-2 ring-drive bg-[var(--accent-drive-soft)] border-drive' : selected ? 'border-drive ring-1 ring-drive/40' : 'border-[var(--border-subtle)]'
      }`}
      style={{ WebkitTouchCallout: 'none' }}
    >
      <div className="relative aspect-[16/10] w-full bg-elevated flex items-center justify-center overflow-hidden">
        {showThumb && thumbSrc ? (
          <img
            src={thumbSrc}
            alt={node.name}
            loading="lazy"
            decoding="async"
            onError={() => setThumbFailed(true)}
            className="w-full h-full object-cover"
          />
        ) : (
          <NodeIcon node={node} />
        )}
        {isZipFolder && (
          <span className="absolute top-2 left-2 text-[10px] font-mono px-2 py-0.5 rounded-md bg-canvas/90 text-drive border border-[var(--accent-drive-border)]">
            Virtual ZIP Folder
          </span>
        )}
      </div>
      <div className="p-2.5 pr-1 flex items-center justify-between gap-1">
        <div className="min-w-0 flex-1 space-y-0.5">
          <p className="text-xs font-medium truncate text-ink">{node.name}</p>
          <p className="text-[11px] font-mono tabular-nums text-ink-muted">
            {node.node_type === 'folder' ? 'Folder' : formatBytes(node.size_bytes)}
          </p>
        </div>
        {node.node_type === 'folder' && (dragOver || isDropTarget) && (
          <span className="shrink-0 px-2 py-0.5 rounded-full bg-drive/20 border border-drive/50 text-[10px] font-semibold text-drive">
            Drop here
          </span>
        )}
        <button
          type="button"
          aria-label="Actions"
          onClick={(e) => {
            e.stopPropagation();
            onOpenMenu?.(node, e);
          }}
          className="min-h-[36px] min-w-[36px] rounded-lg hover:bg-hover inline-flex items-center justify-center text-ink-2 shrink-0"
        >
          <MoreVertical className="w-4 h-4" />
        </button>
      </div>
    </div>
  );
}
