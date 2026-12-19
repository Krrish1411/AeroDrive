import { useEffect, useState } from 'react';
import {
  Archive,
  File,
  FileText,
  Film,
  Folder,
  Image as ImageIcon,
  Music,
} from 'lucide-react';
import { buildThumbUrl, formatBytes } from '../../lib/api';
import type { DriveType, NodeDTO } from '../../lib/types';

interface FileCardProps {
  node: NodeDTO;
  drive: DriveType;
  listMode?: boolean;
  onOpen: (node: NodeDTO) => void;
}

function NodeIcon({ node }: { node: NodeDTO }) {
  if (node.node_type === 'folder') return <Folder className="w-6 h-6 text-drive" />;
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

export function FileCard({ node, drive, listMode, onOpen }: FileCardProps) {
  const [thumbFailed, setThumbFailed] = useState(false);
  useEffect(() => {
    setThumbFailed(false);
  }, [node.id, drive]);

  const isZipFolder = node.node_type === 'zip_folder';
  const showThumb =
    node.thumb_available &&
    !thumbFailed &&
    (node.category === 'photo' || node.category === 'video');

  if (listMode) {
    return (
      <button
        type="button"
        onClick={() => onOpen(node)}
        className="w-full min-h-[52px] px-3 rounded-xl bg-surface border border-[var(--border-subtle)] flex items-center gap-3 text-left aero-hover-lift"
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
        <span className="text-xs font-mono tabular-nums text-ink-2 shrink-0">
          {node.node_type === 'folder' ? 'Folder' : formatBytes(node.size_bytes)}
        </span>
      </button>
    );
  }

  return (
    <button
      type="button"
      onClick={() => onOpen(node)}
      className="w-full rounded-xl bg-surface border border-[var(--border-subtle)] overflow-hidden text-left aero-hover-lift flex flex-col"
    >
      <div className="relative aspect-[16/10] w-full bg-elevated flex items-center justify-center overflow-hidden">
        {showThumb ? (
          <img
            src={buildThumbUrl(drive, node.id)}
            alt={node.name}
            loading="lazy"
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
      <div className="p-2.5 space-y-0.5">
        <p className="text-xs font-medium truncate text-ink">{node.name}</p>
        <p className="text-[11px] font-mono tabular-nums text-ink-muted">
          {node.node_type === 'folder' ? 'Folder' : formatBytes(node.size_bytes)}
        </p>
      </div>
    </button>
  );
}
