import { useEffect, useLayoutEffect, useRef, useState } from 'react';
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
  selectedIds?: string[];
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
  selectedIds,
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
  const isBulk = Boolean(selectedIds && selectedIds.length > 1 && selectedIds.includes(node.id));
  const actionIds = isBulk ? selectedIds! : [node.id];
  const bulkSuffix = isBulk ? ` (${actionIds.length})` : '';
  const isFolder = node.node_type === 'folder' || node.node_type === 'zip_folder';
  const [showDownloadChoice, setShowDownloadChoice] = useState(false);
  const [showOptimizeModal, setShowOptimizeModal] = useState(false);
  const isMobile = useIsMobile();
  const menuRef = useRef<HTMLDivElement | null>(null);
  const suppressRestoreFocusRef = useRef(false);
  const dlGuardRef = useRef<string | null>(null);
  const [menuPos, setMenuPos] = useState<{ left: number; top: number }>(() => ({
    left: Math.max(12, x > 0 ? x : 12),
    top: Math.max(12, y > 0 ? y : 12),
  }));

  useLayoutEffect(() => {
    if (isMobile || !menuRef.current) return;
    const rect = menuRef.current.getBoundingClientRect();
    const w = rect.width || 216;
    const h = rect.height || 300;
    const left = x > 0
      ? (x + w > window.innerWidth - 12 ? Math.max(12, x - w) : Math.max(12, Math.min(x, window.innerWidth - w - 12)))
      : 12;
    const top = y > 0
      ? (y + h > window.innerHeight - 12 ? Math.max(12, Math.min(y - h, window.innerHeight - h - 12)) : Math.max(12, y))
      : 12;
    setMenuPos((prev) => (prev.left === left && prev.top === top ? prev : { left, top }));
  }, [isMobile, x, y, hasClipboard, isBulk, node.node_type]);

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
      if (!suppressRestoreFocusRef.current) prevFocus?.focus?.();
    };
  }, [isMobile, showDownloadChoice, showOptimizeModal, onClose]);
  const menuW = 216;
  const menuStyle: React.CSSProperties =
    x > 0 && y > 0
      ? { left: menuPos.left, top: menuPos.top, width: menuW }
      : { width: menuW };

  const itemRole = isMobile ? undefined : 'menuitem';
  const btnCls = 'w-full min-h-[44px] md:min-h-0 px-4 py-2.5 flex items-center gap-3 text-left text-ink hover:bg-hover';
  const actions = (
    <div className="py-1.5 text-sm">
      {!isBulk && (
        <button type="button" role={itemRole} onClick={() => { onOpen(node); onClose(); }} className={btnCls}>
          <ExternalLink className="w-4 h-4 text-ink-2" /> Open
        </button>
      )}
      {!isBulk && (
        <button type="button" role={itemRole} onClick={() => {
          if (isFolder) { suppressRestoreFocusRef.current = true; setShowDownloadChoice(true); return; }
          if (dlGuardRef.current === node.id) return;
          dlGuardRef.current = node.id;
          window.setTimeout(() => { if (dlGuardRef.current === node.id) dlGuardRef.current = null; }, 500);
          onClose();
          void downloadDriveFile(drive, node.id, node.name)
            .then((msg) => useUiStore.getState().showToast(msg))
            .catch((err) => useUiStore.getState().showToast(formatUserError(err, 'Download failed')));
        }} className={btnCls}>
          <Download className="w-4 h-4 text-ink-2" /> Download
        </button>
      )}
      {!isBulk && node.node_type === 'zip_folder' && (
        <button type="button" role={itemRole} onClick={() => { suppressRestoreFocusRef.current = true; setShowOptimizeModal(true); }} className="w-full min-h-[44px] md:min-h-0 px-4 py-2.5 flex items-center gap-3 text-left text-drive hover:bg-hover">
          <PackageCheck className="w-4 h-4 text-drive" /> Optimize Folder Storage
        </button>
      )}
      {!isBulk && (
        <button type="button" role={itemRole} onClick={() => { suppressRestoreFocusRef.current = true; onRename(node); onClose(); }} className={btnCls}>
          <Pencil className="w-4 h-4 text-ink-2" /> Rename
        </button>
      )}
      <button type="button" role={itemRole} onClick={() => { suppressRestoreFocusRef.current = true; onMove(actionIds); onClose(); }} className={btnCls}>
        <FolderInput className="w-4 h-4 text-ink-2" /> Move to Folder{bulkSuffix}
      </button>
      <button type="button" role={itemRole} onClick={() => { onCut(actionIds); onClose(); }} className={btnCls}>
        <Scissors className="w-4 h-4 text-ink-2" /> Cut{bulkSuffix}
      </button>
      <button type="button" role={itemRole} onClick={() => { onCopy(actionIds); onClose(); }} className={btnCls}>
        <Copy className="w-4 h-4 text-ink-2" /> Copy{bulkSuffix}
      </button>
      {hasClipboard && (
        <button type="button" role={itemRole} onClick={() => { onPaste(); onClose(); }} className="w-full min-h-[44px] md:min-h-0 px-4 py-2.5 flex items-center gap-3 text-left text-drive hover:bg-hover">
          <ClipboardPaste className="w-4 h-4 text-drive" /> Paste Here
        </button>
      )}
      {!isBulk && isFolder && onColorChange && (
        <div className="px-4 py-2 border-t border-[var(--border-subtle)] space-y-1.5">
          <p className="text-[11px] font-medium text-ink-2">Folder Color</p>
          <FolderColorPicker compact value={node.color ?? ''} onChange={(c) => { onColorChange(node, c); onClose(); }} />
        </div>
      )}
      <div className="my-1 border-t border-[var(--border-subtle)]" />
      <button type="button" role={itemRole} onClick={() => { onTrash(actionIds); onClose(); }} className="w-full min-h-[44px] md:min-h-0 px-4 py-2.5 flex items-center gap-3 text-left text-danger hover:bg-[var(--status-danger-soft)]">
        <Trash2 className="w-4 h-4 text-danger" /> Move to Trash{bulkSuffix}
      </button>
    </div>
  );

  if (isMobile) {
    return (
      <>
        <Drawer.Root open onOpenChange={(v) => { if (!v && !showDownloadChoice && !showOptimizeModal) onClose(); }}>
          <Drawer.Portal>
            <Drawer.Overlay className="fixed inset-0 z-[var(--z-menu)] bg-[var(--bg-backdrop)] backdrop-blur-[3px]" />
            <Drawer.Content className="fixed inset-x-0 bottom-0 z-[var(--z-menu)] flex flex-col max-h-[85%] rounded-t-2xl bg-surface border-t border-[var(--border-subtle)] outline-none pl-[env(safe-area-inset-left,0px)] pr-[env(safe-area-inset-right,0px)] pb-[max(16px,env(safe-area-inset-bottom))]">
              <div className="mx-auto my-2.5 h-1.5 w-10 shrink-0 rounded-full bg-ink-muted/35" />
              <Drawer.Title className="px-4 pb-2.5 text-sm font-semibold text-ink truncate border-b border-[var(--border-subtle)]">
                {node.name}
              </Drawer.Title>
              <div className="overflow-y-auto overscroll-contain">{actions}</div>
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
      className="fixed inset-0 z-[var(--z-menu)] bg-transparent aero-backdrop-in"
      onClick={() => { if (!showDownloadChoice && !showOptimizeModal) onClose(); }}
      role="presentation"
    >
      <div
        ref={menuRef}
        className="fixed rounded-xl bg-surface border border-[var(--border-subtle)] shadow-2xl max-h-[calc(100vh-24px)] overflow-y-auto aero-dropdown"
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
