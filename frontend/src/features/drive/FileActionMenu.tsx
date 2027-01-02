import { useEffect, useRef, useState } from 'react';
import { formatUserError } from '../../lib/formatUserError';
import { createPortal } from 'react-dom';
import { Drawer } from 'vaul';
import {
  ClipboardPaste,
  Copy,
  Download,
  ExternalLink,
  FolderInput,
  PackageCheck,
  Pencil,
  Scissors,
  Trash2,
} from 'lucide-react';
import { FolderColorPicker } from '../../components/ui/FolderColorPicker';
import { useIsMobile } from '../../components/ui/ResponsiveSheet';
import { downloadDriveFile } from '../../lib/download';
import { DownloadChoiceModal } from './DownloadChoiceModal';
import { OptimizeFolderModal } from './OptimizeFolderModal';
import { useUiStore } from '../../stores/useUiStore';
import type { DriveType, NodeDTO } from '../../lib/types';

interface FileActionMenuProps {
  node: NodeDTO;
  drive: DriveType;
  x: number;
  y: number;
  hasClipboard: boolean;
  onClose: () => void;
  onOpen: (node: NodeDTO) => void;
  onRename: (node: NodeDTO) => void;
  onMove: (nodeIds: string[]) => void;
  onCut: (nodeIds: string[]) => void;
  onCopy: (nodeIds: string[]) => void;
  onPaste: () => void;
  onColorChange?: (node: NodeDTO, color: string) => void;
  onTrash: (nodeIds: string[]) => void;
}

export function FileActionMenu({
  node,
  drive,
  x,
  y,
  hasClipboard,
  onClose,
  onOpen,
  onRename,
  onMove,
  onCut,
  onCopy,
  onPaste,
  onColorChange,
  onTrash,
}: FileActionMenuProps) {
  const isFolder = node.node_type === 'folder' || node.node_type === 'zip_folder';
  const [showDownloadChoice, setShowDownloadChoice] = useState(false);
  const [showOptimizeModal, setShowOptimizeModal] = useState(false);
  const isMobile = useIsMobile();
  const menuRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (isMobile || showDownloadChoice || showOptimizeModal) return;
    const prevFocus = document.activeElement as HTMLElement | null;
    const getItems = () =>
      Array.from(menuRef.current?.querySelectorAll<HTMLButtonElement>('button:not([disabled])') ?? []);
    const raf = requestAnimationFrame(() => { getItems()[0]?.focus(); });
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); onClose(); return; }
      if (e.key === 'Backspace') { e.preventDefault(); e.stopPropagation(); return; }
      const list = getItems();
      if (list.length === 0) return;
      const idx = list.indexOf(document.activeElement as HTMLButtonElement);
      if (e.key === 'ArrowDown') { e.preventDefault(); e.stopPropagation(); list[(idx + 1) % list.length]?.focus(); }
      else if (e.key === 'ArrowUp') { e.preventDefault(); e.stopPropagation(); list[(idx - 1 + list.length) % list.length]?.focus(); }
      else if (e.key === 'Home') { e.preventDefault(); e.stopPropagation(); list[0]?.focus(); }
      else if (e.key === 'End') { e.preventDefault(); e.stopPropagation(); list[list.length - 1]?.focus(); }
    };
    window.addEventListener('keydown', onKey);
    return () => {
      cancelAnimationFrame(raf);
      window.removeEventListener('keydown', onKey);
      prevFocus?.focus?.();
    };
  }, [isMobile, showDownloadChoice, showOptimizeModal, onClose]);
  const menuW = 216;
  const menuH = 360;
  const computedLeft =
    x > 0
      ? Math.max(12, Math.min(x - menuW + 24, window.innerWidth - menuW - 12))
      : 12;
  const computedTop =
    y > 0
      ? y + menuH > window.innerHeight - 16
        ? Math.max(12, y - menuH)
        : Math.max(12, y)
      : 12;
  const menuStyle: React.CSSProperties =
    x > 0 && y > 0
      ? { left: computedLeft, top: computedTop, width: menuW }
      : { width: menuW };

  const itemRole = isMobile ? undefined : 'menuitem';
  const actions = (
    <div className="py-1.5 text-sm">
      <button
        type="button"
        role={itemRole}
        onClick={() => {
          onOpen(node);
          onClose();
        }}
        className="w-full min-h-[44px] md:min-h-0 px-4 py-2.5 flex items-center gap-3 text-left text-ink hover:bg-hover"
      >
        <ExternalLink className="w-4 h-4 text-ink-2" /> Open
      </button>
      <button
        type="button"
        role={itemRole}
        onClick={() => {
          if (isFolder) {
            setShowDownloadChoice(true);
            return;
          }
          onClose();
          void downloadDriveFile(drive, node.id, node.name)
            .then((msg) => useUiStore.getState().showToast(msg))
            .catch((err) => useUiStore.getState().showToast(formatUserError(err, 'Download failed')));
        }}
        className="w-full min-h-[44px] md:min-h-0 px-4 py-2.5 flex items-center gap-3 text-left text-ink hover:bg-hover"
      >
        <Download className="w-4 h-4 text-ink-2" /> Download
      </button>
      {node.node_type === 'zip_folder' && (
        <button
          type="button"
          role={itemRole}
          onClick={() => setShowOptimizeModal(true)}
          className="w-full min-h-[44px] md:min-h-0 px-4 py-2.5 flex items-center gap-3 text-left text-drive hover:bg-hover"
        >
          <PackageCheck className="w-4 h-4 text-drive" /> Optimize Folder Storage
        </button>
      )}
      <button
        type="button"
        role={itemRole}
        onClick={() => {
          onRename(node);
          onClose();
        }}
        className="w-full min-h-[44px] md:min-h-0 px-4 py-2.5 flex items-center gap-3 text-left text-ink hover:bg-hover"
      >
        <Pencil className="w-4 h-4 text-ink-2" /> Rename
      </button>
      <button
        type="button"
        role={itemRole}
        onClick={() => {
          onMove([node.id]);
          onClose();
        }}
        className="w-full min-h-[44px] md:min-h-0 px-4 py-2.5 flex items-center gap-3 text-left text-ink hover:bg-hover"
      >
        <FolderInput className="w-4 h-4 text-ink-2" /> Move to Folder
      </button>
      <button
        type="button"
        role={itemRole}
        onClick={() => {
          onCut([node.id]);
          onClose();
        }}
        className="w-full min-h-[44px] md:min-h-0 px-4 py-2.5 flex items-center gap-3 text-left text-ink hover:bg-hover"
      >
        <Scissors className="w-4 h-4 text-ink-2" /> Cut
      </button>
      <button
        type="button"
        role={itemRole}
        onClick={() => {
          onCopy([node.id]);
          onClose();
        }}
        className="w-full min-h-[44px] md:min-h-0 px-4 py-2.5 flex items-center gap-3 text-left text-ink hover:bg-hover"
      >
        <Copy className="w-4 h-4 text-ink-2" /> Copy
      </button>
      {hasClipboard && (
        <button
          type="button"
          role={itemRole}
          onClick={() => {
            onPaste();
            onClose();
          }}
          className="w-full min-h-[44px] md:min-h-0 px-4 py-2.5 flex items-center gap-3 text-left text-drive hover:bg-hover"
        >
          <ClipboardPaste className="w-4 h-4 text-drive" /> Paste Here
        </button>
      )}
      {isFolder && onColorChange && (
        <div className="px-4 py-2 border-t border-[var(--border-subtle)] space-y-1.5">
          <p className="text-[11px] font-medium text-ink-2">Folder Color</p>
          <FolderColorPicker compact value={node.color ?? ''} onChange={(c) => { onColorChange(node, c); onClose(); }} />
        </div>
      )}
      <div className="my-1 border-t border-[var(--border-subtle)]" />
      <button
        type="button"
        role={itemRole}
        onClick={() => {
          onTrash([node.id]);
          onClose();
        }}
        className="w-full min-h-[44px] md:min-h-0 px-4 py-2.5 flex items-center gap-3 text-left text-danger hover:bg-[var(--status-danger-soft)]"
      >
        <Trash2 className="w-4 h-4 text-danger" /> Move to Trash
      </button>
    </div>
  );

  if (isMobile) {
    return (
      <>
        <Drawer.Root open onOpenChange={(v) => { if (!v && !showDownloadChoice && !showOptimizeModal) onClose(); }}>
          <Drawer.Portal>
            <Drawer.Overlay className="fixed inset-0 z-[60] bg-black/65 backdrop-blur-[3px]" />
            <Drawer.Content className="fixed inset-x-0 bottom-0 z-[60] flex flex-col max-h-[85%] rounded-t-2xl bg-surface border-t border-[var(--border-subtle)] outline-none pb-[max(16px,env(safe-area-inset-bottom))]">
              <div className="mx-auto my-2.5 h-1.5 w-10 shrink-0 rounded-full bg-ink-muted/35" />
              <Drawer.Title className="px-4 pb-2.5 text-sm font-semibold text-ink truncate border-b border-[var(--border-subtle)]">
                {node.name}
              </Drawer.Title>
              <div className="overflow-y-auto">{actions}</div>
            </Drawer.Content>
          </Drawer.Portal>
        </Drawer.Root>
        <DownloadChoiceModal
          open={showDownloadChoice}
          drive={drive}
          nodeIds={[node.id]}
          label={node.name}
          onClose={() => {
            setShowDownloadChoice(false);
            onClose();
          }}
        />
        <OptimizeFolderModal
          open={showOptimizeModal}
          node={node}
          drive={drive}
          onClose={() => {
            setShowOptimizeModal(false);
            onClose();
          }}
        />
      </>
    );
  }

  return createPortal(
    <div
      className="fixed inset-0 z-[60] bg-transparent aero-backdrop-in"
      onClick={() => { if (!showDownloadChoice && !showOptimizeModal) onClose(); }}
      role="presentation"
    >
      <div
        ref={menuRef}
        className="fixed rounded-xl bg-surface border border-[var(--border-subtle)] shadow-2xl overflow-hidden aero-dropdown"
        style={menuStyle}
        onClick={(e) => e.stopPropagation()}
        role="menu"
      >
        {actions}
      </div>
      <DownloadChoiceModal
        open={showDownloadChoice}
        drive={drive}
        nodeIds={[node.id]}
        label={node.name}
        onClose={() => {
          setShowDownloadChoice(false);
          onClose();
        }}
      />
      <OptimizeFolderModal
        open={showOptimizeModal}
        node={node}
        drive={drive}
        onClose={() => {
          setShowOptimizeModal(false);
          onClose();
        }}
      />
    </div>,
    document.body
  );
}
