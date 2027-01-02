import { memo, useEffect, useState } from 'react';
import { Archive, Eye, File, FileText, Film, Folder, Image as ImageIcon, Music, Play, RotateCcw } from 'lucide-react';
import { buildAuthedThumbPath, formatBytes } from '../../lib/api';
import { folderIconColorClass, folderIconStyle } from '../../lib/folderColors';
import { useAuthedMediaUrl } from '../../hooks/useAuthedMediaUrl';
import { useUiStore } from '../../stores/useUiStore';
import { HoldToConfirmButton } from '../../components/HoldToConfirmButton';
import { isTouchDevice } from '../drive/fileCardHelpers';
import type { DriveType, NodeDTO } from '../../lib/types';

interface TrashItemCardProps {
  node: NodeDTO;
  drive: DriveType;
  listMode: boolean;
  childCount: number;
  selected?: boolean;
  restoring?: boolean;
  onSelect?: (id: string) => void;
  onOpenFolder: (node: NodeDTO) => void;
  onPreviewFile: (node: NodeDTO) => void;
  onRestore: (id: string) => void;
  onDeletePermanent: (id: string, name: string) => Promise<void>;
}

function TrashIcon({ node, className = 'w-6 h-6' }: { node: NodeDTO; className?: string }) {
  if (node.node_type === 'folder' || node.node_type === 'zip_folder') {
    return <Folder className={`${className} ${folderIconColorClass(node.color)}`} style={folderIconStyle(node.color)} />;
  }
  switch (node.category) {
    case 'photo': return <ImageIcon className={`${className} text-drive`} />;
    case 'video': return <Film className={`${className} text-drive`} />;
    case 'doc': return <FileText className={`${className} text-ink-2`} />;
    case 'audio': return <Music className={`${className} text-vault`} />;
    case 'archive': return <Archive className={`${className} text-warn`} />;
    default: return <File className={`${className} text-ink-2`} />;
  }
}

export const TrashItemCard = memo(function TrashItemCard({
  node,
  drive,
  listMode,
  childCount,
  selected = false,
  restoring = false,
  onSelect,
  onOpenFolder,
  onPreviewFile,
  onRestore,
  onDeletePermanent,
}: TrashItemCardProps) {
  const [thumbFailed, setThumbFailed] = useState(false);
  const thumbCacheVersion = useUiStore((s) => s.thumbCacheVersion);

  useEffect(() => { setThumbFailed(false); }, [node.id, drive, node.thumb_available, thumbCacheVersion]);

  const isDir = node.node_type === 'folder' || node.node_type === 'zip_folder';
  const isImage = node.category === 'photo' || node.mime_type.startsWith('image/');
  const isVideo = node.category === 'video' || node.mime_type.startsWith('video/');
  const isPdf = node.mime_type === 'application/pdf' || /\.pdf$/i.test(node.name);
  const wantsThumb = !isDir && !thumbFailed && ((node.thumb_available && (isImage || isVideo || isPdf)) || isImage);
  const thumbUrl = wantsThumb ? buildAuthedThumbPath(drive, node.id, thumbCacheVersion > 0 ? `v=${thumbCacheVersion}` : undefined) : null;
  const { src: thumbSrc, failed: fetchFailed } = useAuthedMediaUrl(thumbUrl, `${node.updated_at || node.id}:${thumbCacheVersion}`);
  const showThumb = wantsThumb && Boolean(thumbSrc) && !fetchFailed;

  const handleOpen = () => {
    if (isDir) onOpenFolder(node);
    else onPreviewFile(node);
  };
  const handleCardClick = () => {
    if (isTouchDevice) handleOpen();
    else onSelect?.(node.id);
  };
  const handleCardDoubleClick = () => {
    if (!isTouchDevice) handleOpen();
  };
  const selectedClass = selected ? 'ring-2 ring-drive border-drive/60' : '';

  const subtitle = isDir
    ? (childCount > 0 ? `${childCount} item${childCount === 1 ? '' : 's'} inside` : 'Empty folder')
    : formatBytes(node.size_bytes);

  if (listMode) {
    return (
      <div
        role="group"
        aria-label={node.name}
        tabIndex={0}
        onClick={handleCardClick}
        onDoubleClick={handleCardDoubleClick}
        onKeyDown={(e) => { if (e.nativeEvent.isComposing || e.keyCode === 229) return; if (e.target !== e.currentTarget) return; if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); handleOpen(); } }}
        className={`flex flex-wrap sm:flex-nowrap items-center justify-between gap-2.5 p-2.5 rounded-xl bg-surface border border-[var(--border-subtle)] hover:bg-hover/40 transition-colors cursor-pointer ${selectedClass}`}
      >
        <div className="flex items-center gap-2.5 min-w-0 flex-1">
          <div className="w-9 h-9 rounded-lg bg-elevated flex items-center justify-center overflow-hidden shrink-0">
            {showThumb && thumbSrc ? (
              <img src={thumbSrc} alt="" onError={() => setThumbFailed(true)} className="w-full h-full object-cover" />
            ) : (
              <TrashIcon node={node} className="w-4 h-4" />
            )}
          </div>
          <div className="min-w-0">
            <p className="text-xs font-medium text-ink truncate" title={node.name}>{node.name}</p>
            <p className="text-[11px] font-mono text-ink-muted tabular-nums">{subtitle} • Soft-deleted</p>
          </div>
        </div>
        <div className="flex items-center gap-2 shrink-0" onClick={(e) => e.stopPropagation()}>
          {!isDir && (
            <button
              type="button"
              aria-label={`Preview ${node.name}`}
              onClick={() => onPreviewFile(node)}
              className="min-h-[44px] min-w-[44px] md:min-h-[34px] md:min-w-[34px] rounded-lg bg-elevated hover:bg-hover text-ink-2 inline-flex items-center justify-center"
            >
              <Eye className="w-3.5 h-3.5" />
            </button>
          )}
          <button
            type="button"
            disabled={restoring}
            onClick={() => onRestore(node.id)}
            className="min-h-[44px] md:min-h-[34px] px-2.5 rounded-lg bg-elevated hover:bg-hover text-[11px] font-medium text-drive inline-flex items-center gap-1 aero-press disabled:opacity-50"
          >
            <RotateCcw className="w-3 h-3" /> {restoring ? 'Restoring...' : 'Restore'}
          </button>
          <HoldToConfirmButton
            label="Hold to Delete"
            ariaLabel={`Delete ${node.name} permanently`}
            holdMs={1200}
            className="min-h-[44px] md:min-h-[32px] px-2.5 text-[11px]"
            onConfirmed={() => onDeletePermanent(node.id, node.name)}
          />
        </div>
      </div>
    );
  }

  return (
    <div
      role="group"
      aria-label={node.name}
      tabIndex={0}
      onClick={handleCardClick}
      onDoubleClick={handleCardDoubleClick}
      onKeyDown={(e) => { if (e.nativeEvent.isComposing || e.keyCode === 229) return; if (e.target !== e.currentTarget) return; if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); handleOpen(); } }}
      className={`group rounded-xl bg-surface border border-[var(--border-subtle)] hover:border-[var(--border-strong)] overflow-hidden flex flex-col cursor-pointer transition-colors aero-hover-lift ${selectedClass}`}
    >
      <div className="relative aspect-[16/10] w-full bg-elevated/90 dark:bg-black/35 p-1 flex items-center justify-center overflow-hidden">
        {showThumb && thumbSrc ? (
          <img
            src={thumbSrc}
            alt={node.name}
            loading="lazy"
            decoding="async"
            onError={() => setThumbFailed(true)}
            className="w-full h-full object-contain pointer-events-none select-none"
          />
        ) : (
          <TrashIcon node={node} className="w-7 h-7" />
        )}
        {isVideo && (
          <span className="w-8 h-8 rounded-full bg-black/60 text-white ring-1 ring-black/25 flex items-center justify-center pointer-events-none absolute">
            <Play className="w-3.5 h-3.5 fill-current ml-0.5" />
          </span>
        )}
      </div>
      <div className="p-2.5 space-y-2 flex-1 flex flex-col justify-between">
        <div className="min-w-0">
          <p className="text-xs font-medium text-ink line-clamp-2 break-words leading-snug" title={node.name}>{node.name}</p>
          <p className="text-[11px] font-mono text-ink-muted tabular-nums mt-0.5">{subtitle}</p>
        </div>
        <div className="flex flex-col gap-2 pt-1" onClick={(e) => e.stopPropagation()}>
          <button
            type="button"
            disabled={restoring}
            onClick={() => onRestore(node.id)}
            className="w-full min-h-[44px] md:min-h-[32px] px-2.5 rounded-lg bg-elevated hover:bg-hover text-[11px] font-medium text-drive inline-flex items-center justify-center gap-1.5 aero-press disabled:opacity-50"
          >
            <RotateCcw className="w-3 h-3 shrink-0" />
            <span>{restoring ? 'Restoring...' : 'Restore'}</span>
          </button>
          <HoldToConfirmButton
            label="Hold to Delete"
            ariaLabel={`Delete ${node.name} permanently`}
            holdingLabel="Keep holding..."
            confirmingLabel="Deleting..."
            holdMs={1200}
            className="w-full min-h-[44px] md:min-h-[32px] px-2.5 text-[11px]"
            onConfirmed={() => onDeletePermanent(node.id, node.name)}
          />
        </div>
      </div>
    </div>
  );
});
