import { memo } from 'react';
import { Archive, Check, File, FileText, Film, Folder, Image as ImageIcon, MoreVertical, Music } from 'lucide-react';
import { formatBytes } from '../../lib/api';
import { folderIconColorClass, folderIconStyle } from '../../lib/folderColors';
import type { NodeDTO } from '../../lib/types';

function RowNodeIcon({ node }: { node: NodeDTO }) {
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

interface FileCardListRowProps {
  node: NodeDTO;
  listMode?: boolean;
  isZipFolder: boolean;
  isTouchDevice: boolean;
  selected: boolean;
  hasSelection: boolean;
  focused?: boolean;
  dragOver: boolean;
  isDropTarget: boolean;
  isCut?: boolean;
  onDragStart: (e: React.DragEvent) => void;
  onDragEnd?: () => void;
  onDragOver: (e: React.DragEvent) => void;
  onDragLeave: () => void;
  onDrop: (e: React.DragEvent) => void;
  onClick: (e: React.MouseEvent) => void;
  onDoubleClick?: (e: React.MouseEvent) => void;
  onOpen: (node: NodeDTO) => void;
  onToggleSelect?: (nodeId: string, shiftKey?: boolean, additive?: boolean) => void;
  onOpenMenu?: (node: NodeDTO, e: React.MouseEvent<HTMLElement>) => void;
  onTouchStart: (e: React.TouchEvent) => void;
  onTouchMove: (e: React.TouchEvent) => void;
  onTouchEnd: () => void;
  onTouchCancel: () => void;
  onContextMenu: (e: React.MouseEvent<HTMLElement>) => void;
}

export const FileCardListRow = memo(function FileCardListRow({
  node,
  listMode,
  isZipFolder,
  isTouchDevice,
  selected,
  hasSelection,
  focused = false,
  dragOver,
  isDropTarget,
  isCut = false,
  onDragStart,
  onDragEnd,
  onDragOver,
  onDragLeave,
  onDrop,
  onClick,
  onDoubleClick,
  onOpen,
  onToggleSelect,
  onOpenMenu,
  onTouchStart,
  onTouchMove,
  onTouchEnd,
  onTouchCancel,
  onContextMenu,
}: FileCardListRowProps) {
  const isFolderTarget = node.node_type === 'folder' || node.node_type === 'zip_folder';
  return (
    <div
      role="group"
      aria-label={selected ? `${node.name}, selected` : node.name}
      tabIndex={0}
      draggable={!isTouchDevice}
      data-file-card="true"
      data-node-id={node.id}
      data-drop-folder-id={isFolderTarget ? node.id : undefined}
      onDragStart={onDragStart}
      onDragEnd={onDragEnd}
      onDragOver={onDragOver}
      onDragLeave={onDragLeave}
      onDrop={onDrop}
      onClick={onClick}
      onDoubleClick={onDoubleClick}
      onKeyDown={(e) => {
        if (e.target !== e.currentTarget) return;
        if (e.nativeEvent.isComposing || e.keyCode === 229) return;
        if (e.key === 'Enter') {
          e.preventDefault();
          onOpen(node);
        } else if (e.key === ' ') {
          e.preventDefault();
          if (onToggleSelect) onToggleSelect(node.id, e.shiftKey, e.ctrlKey || e.metaKey);
          else onOpen(node);
        }
      }}
      onTouchStart={onTouchStart}
      onTouchMove={onTouchMove}
      onTouchEnd={onTouchEnd}
      onTouchCancel={onTouchCancel}
      onContextMenu={onContextMenu}
      className={`w-full min-h-[48px] py-2 px-3 rounded-xl bg-surface border flex items-center gap-2.5 text-left aero-hover-lift select-none cursor-pointer touch-pan-y transition-transform duration-150 motion-reduce:transition-none ${
        isCut ? 'opacity-50 border-dashed' : ''
      } ${
        dragOver || isDropTarget
          ? 'ring-2 ring-drive bg-drive/10 border-drive scale-[1.02]'
          : focused
            ? 'border-drive ring-2 ring-drive'
            : selected
              ? 'border-drive ring-1 ring-drive/40'
              : 'border-[var(--border-subtle)]'
      }`}
      style={{ WebkitTouchCallout: 'none' }}
    >
      {hasSelection && (
        <span
          className={`shrink-0 w-[22px] h-[22px] rounded-full inline-flex items-center justify-center ${
            selected
              ? 'bg-drive text-canvas border border-drive'
              : 'bg-elevated border-2 border-[var(--border-strong)]'
          }`}
        >
          {selected && <Check className="w-3.5 h-3.5 stroke-[3]" />}
        </span>
      )}
      <RowNodeIcon node={node} />
      <div className="min-w-0 flex-1" title={isZipFolder ? 'Packed cloud folder' : node.name}>
        <p className="line-clamp-2 break-words leading-snug text-sm font-medium text-[var(--text-primary)]">{node.name}</p>
      </div>
      {listMode && (
        <span className="text-xs font-mono tabular-nums text-ink-2 shrink-0">
          {isFolderTarget ? 'Folder' : formatBytes(node.size_bytes)}
        </span>
      )}
      {isFolderTarget && (dragOver || isDropTarget) && (
        <span className="shrink-0 px-2 py-0.5 rounded-full bg-drive/20 border border-drive/50 text-[10px] font-semibold text-drive">
          Drop here
        </span>
      )}
      <button
        type="button"
        aria-label={`Actions for ${node.name}`}
        onClick={(e) => {
          e.stopPropagation();
          const rect = e.currentTarget.getBoundingClientRect();
          const syn = { ...e, clientX: rect.right, clientY: rect.bottom + 6 } as React.MouseEvent<HTMLElement>;
          onOpenMenu?.(node, syn);
        }}
        className="min-h-[44px] min-w-[44px] md:min-h-[36px] md:min-w-[36px] rounded-lg hover:bg-hover inline-flex items-center justify-center text-ink-2 shrink-0"
      >
        <MoreVertical className="w-4 h-4" />
      </button>
    </div>
  );
});
