import { useEffect, useRef, useState } from 'react';
import { useAnimatedPresence } from '../../hooks/useAnimatedPresence';
import { formatUserError } from '../../lib/formatUserError';
import { Copy, Download, FolderInput, MoreVertical, Pencil, Scissors, Trash2, X } from 'lucide-react';
import { AnimatedCounter } from '../../components/ui/AnimatedCounter';
import { ResponsiveSheet } from '../../components/ui/ResponsiveSheet';
import { downloadDriveFile } from '../../lib/download';
import { useDriveStore } from '../../stores/useDriveStore';
import { useUiStore } from '../../stores/useUiStore';
import { DownloadChoiceModal } from './DownloadChoiceModal';
import type { DriveType } from '../../lib/types';

interface SelectionActionBarProps {
  selectedCount: number;
  drive?: DriveType;
  selectedIds?: string[];
  onRename: () => void;
  onMove: () => void;
  onCopy: () => void;
  onCut: () => void;
  onTrash: () => void;
  onSelectAll: () => void;
  onClear: () => void;
  hidden?: boolean;
}

export function SelectionActionBar({
  selectedCount,
  drive = 'normal',
  selectedIds = [],
  onRename,
  onMove,
  onCopy,
  onCut,
  onTrash,
  onSelectAll,
  onClear,
  hidden = false,
}: SelectionActionBarProps) {
  const [downloadOpen, setDownloadOpen] = useState(false);
  const [moreOpen, setMoreOpen] = useState(false);
  const dlGuardRef = useRef<string | null>(null);
  const transferWidgetOpen = useUiStore((s) => s.transferWidgetOpen);
  const transfersPanelOpen = useUiStore((s) => s.transfersPanelOpen);

  useEffect(() => {
    const onCloseOverlays = (e: Event) => {
      if (downloadOpen || moreOpen) {
        e.preventDefault();
        setDownloadOpen(false);
        setMoreOpen(false);
      }
    };
    window.addEventListener('aerodrive:close-local-overlays', onCloseOverlays);
    return () => window.removeEventListener('aerodrive:close-local-overlays', onCloseOverlays);
  }, [downloadOpen, moreOpen]);

  const visible = selectedCount > 0 && !hidden;
  const { rendered, exiting } = useAnimatedPresence(visible);
  if (!rendered) return null;
  const drawerShift = transferWidgetOpen || transfersPanelOpen ? 'md:left-[calc(50%-180px)]' : 'md:left-1/2';

  const runMore = (fn: () => void) => {
    setMoreOpen(false);
    fn();
  };

  return (
    <div
      role="toolbar"
      aria-label="Selection actions"
      className={`fixed bottom-[calc(4.75rem+env(safe-area-inset-bottom,0px))] md:bottom-4 left-1/2 ${drawerShift} -translate-x-1/2 z-[var(--z-fab)] max-w-[calc(100vw-1.5rem)] px-3 py-1.5 sm:py-2 rounded-2xl bg-surface/95 sm:backdrop-blur-md border border-[var(--accent-drive-border)] shadow-2xl flex items-center justify-between gap-2 sm:gap-2.5 ${exiting ? 'aero-exit pointer-events-none' : 'aero-enter'}`}
    >
      <div className="flex items-center gap-2 shrink-0">
        <span className="text-xs font-mono font-semibold text-drive tabular-nums inline-flex items-center gap-1">
          <AnimatedCounter value={selectedCount} />
          <span className="hidden sm:inline">selected</span>
        </span>
        <button
          type="button"
          onClick={onSelectAll}
          title="Select all (Ctrl+A)"
          className="hidden sm:inline-flex text-[11px] px-2 py-1 rounded-md hover:bg-hover text-ink-2"
        >
          All
        </button>
      </div>

      <div className="flex items-center gap-1 shrink-0">
        {selectedIds.length > 0 && (
          <button
            type="button"
            onClick={() => {
              if (selectedIds.length === 1) {
                const node = useDriveStore.getState().items.find((n) => n.id === selectedIds[0]);
                if (node && node.node_type !== 'folder' && node.node_type !== 'zip_folder') {
                  if (dlGuardRef.current === node.id) return;
                  dlGuardRef.current = node.id;
                  window.setTimeout(() => { if (dlGuardRef.current === node.id) dlGuardRef.current = null; }, 500);
                  void downloadDriveFile(drive, node.id, node.name)
                    .then((msg) => useUiStore.getState().showToast(msg))
                    .catch((err) => useUiStore.getState().showToast(formatUserError(err, 'Download failed')));
                  return;
                }
              }
              setDownloadOpen(true);
            }}
            aria-label="Download"
            title="Download selected"
            className="min-h-[44px] min-w-[44px] sm:min-h-[36px] sm:min-w-0 px-2 rounded-lg hover:bg-hover text-drive inline-flex items-center justify-center gap-1 text-xs"
          >
            <Download className="w-4 h-4 sm:w-3.5 sm:h-3.5" />
            <span className="hidden sm:inline">Download</span>
          </button>
        )}
        {selectedCount === 1 && (
          <button
            type="button"
            onClick={onRename}
            aria-label="Rename"
            title="Rename (F2)"
            className="hidden sm:inline-flex min-h-[36px] px-2 rounded-lg hover:bg-hover text-ink-2 items-center gap-1 text-xs"
          >
            <Pencil className="w-3.5 h-3.5" />
            <span>Rename</span>
          </button>
        )}
        <button type="button" onClick={onMove} aria-label="Move" title="Move to folder" className="hidden sm:inline-flex min-h-[36px] px-2 rounded-lg hover:bg-hover text-ink-2 items-center gap-1 text-xs">
          <FolderInput className="w-3.5 h-3.5" />
          <span>Move</span>
        </button>
        <button type="button" onClick={onCopy} aria-label="Copy" title="Copy (Ctrl+C)" className="hidden sm:inline-flex min-h-[36px] px-2 rounded-lg hover:bg-hover text-ink-2 items-center gap-1 text-xs">
          <Copy className="w-3.5 h-3.5" />
        </button>
        <button type="button" onClick={onCut} aria-label="Cut" title="Cut (Ctrl+X)" className="hidden sm:inline-flex min-h-[36px] px-2 rounded-lg hover:bg-hover text-ink-2 items-center gap-1 text-xs">
          <Scissors className="w-3.5 h-3.5" />
        </button>
        <button
          type="button"
          onClick={onTrash}
          aria-label="Move to Trash"
          title="Move to Trash (Delete)"
          className="min-h-[44px] min-w-[44px] sm:min-h-[36px] sm:min-w-0 px-2 rounded-lg hover:bg-[var(--status-danger-soft)] text-danger inline-flex items-center justify-center gap-1 text-xs"
        >
          <Trash2 className="w-4 h-4 sm:w-3.5 sm:h-3.5" />
        </button>
        <button
          type="button"
          onClick={() => setMoreOpen(true)}
          aria-label="More selection actions"
          title="More actions"
          className="sm:hidden min-h-[44px] min-w-[44px] rounded-lg hover:bg-hover text-ink-2 inline-flex items-center justify-center"
        >
          <MoreVertical className="w-4 h-4" />
        </button>
        <button
          type="button"
          onClick={onClear}
          aria-label="Clear selection"
          title="Clear selection (Esc)"
          className="min-h-[44px] min-w-[44px] sm:min-h-[36px] sm:min-w-0 px-2 rounded-lg hover:bg-hover text-ink-2 inline-flex items-center justify-center"
        >
          <X className="w-4 h-4 sm:w-3.5 sm:h-3.5" />
        </button>
      </div>
      <ResponsiveSheet open={moreOpen} onOpenChange={setMoreOpen} title={`${selectedCount} selected`}>
        <div className="space-y-1 text-sm">
          <button type="button" onClick={() => runMore(onSelectAll)} className="w-full min-h-[44px] px-3 rounded-xl flex items-center gap-3 text-left text-ink hover:bg-hover">Select All</button>
          {selectedCount === 1 && (
            <button type="button" onClick={() => runMore(onRename)} className="w-full min-h-[44px] px-3 rounded-xl flex items-center gap-3 text-left text-ink hover:bg-hover"><Pencil className="w-4 h-4 text-ink-2" /> Rename</button>
          )}
          <button type="button" onClick={() => runMore(onMove)} className="w-full min-h-[44px] px-3 rounded-xl flex items-center gap-3 text-left text-ink hover:bg-hover"><FolderInput className="w-4 h-4 text-ink-2" /> Move</button>
          <button type="button" onClick={() => runMore(onCopy)} className="w-full min-h-[44px] px-3 rounded-xl flex items-center gap-3 text-left text-ink hover:bg-hover"><Copy className="w-4 h-4 text-ink-2" /> Copy</button>
          <button type="button" onClick={() => runMore(onCut)} className="w-full min-h-[44px] px-3 rounded-xl flex items-center gap-3 text-left text-ink hover:bg-hover"><Scissors className="w-4 h-4 text-ink-2" /> Cut</button>
        </div>
      </ResponsiveSheet>
      <DownloadChoiceModal open={downloadOpen} drive={drive} nodeIds={selectedIds} label={`${selectedIds.length} items`} onClose={() => setDownloadOpen(false)} />
    </div>
  );
}
