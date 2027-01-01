import { useState } from 'react';
import { Copy, Download, FolderInput, Pencil, Scissors, Trash2, X } from 'lucide-react';
import { AnimatedCounter } from '../../components/ui/AnimatedCounter';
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
  const transferWidgetOpen = useUiStore((s) => s.transferWidgetOpen);
  const transfersPanelOpen = useUiStore((s) => s.transfersPanelOpen);
  if (selectedCount === 0 || hidden) return null;
  const drawerShift = transferWidgetOpen || transfersPanelOpen ? 'md:left-[calc(50%-180px)]' : 'md:left-1/2';

  return (
    <div className={`fixed bottom-[calc(4.75rem+env(safe-area-inset-bottom,0px))] md:bottom-4 left-1/2 ${drawerShift} -translate-x-1/2 z-40 max-w-[calc(100vw-1.5rem)] px-3 py-2 rounded-2xl bg-surface/95 backdrop-blur-md border border-[var(--accent-drive-border)] shadow-2xl flex items-center justify-between gap-2.5 overflow-x-auto aero-enter`}>
      <div className="flex items-center gap-2 shrink-0">
        <span className="text-xs font-mono font-semibold text-drive tabular-nums inline-flex items-center gap-1">
          <AnimatedCounter value={selectedCount} />
          <span>selected</span>
        </span>
        <button
          type="button"
          onClick={onSelectAll}
          className="text-[11px] px-2 py-1 rounded-md hover:bg-hover text-ink-2"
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
                  void downloadDriveFile(drive, node.id, node.name)
                    .then((msg) => useUiStore.getState().showToast(msg))
                    .catch((err) => useUiStore.getState().showToast(err instanceof Error ? err.message : 'Download failed'));
                  return;
                }
              }
              setDownloadOpen(true);
            }}
            aria-label="Download"
            className="min-h-[44px] min-w-[44px] sm:min-h-[36px] sm:min-w-0 px-2 rounded-lg hover:bg-hover text-drive inline-flex items-center gap-1 text-xs"
          >
            <Download className="w-3.5 h-3.5" />
            <span className="hidden sm:inline">Download</span>
          </button>
        )}
        {selectedCount === 1 && (
          <button
            type="button"
            onClick={onRename}
            aria-label="Rename"
            className="min-h-[44px] min-w-[44px] sm:min-h-[36px] sm:min-w-0 px-2 rounded-lg hover:bg-hover text-ink-2 inline-flex items-center gap-1 text-xs"
          >
            <Pencil className="w-3.5 h-3.5" />
            <span className="hidden sm:inline">Rename</span>
          </button>
        )}
        <button
          type="button"
          onClick={onMove}
          aria-label="Move"
          className="min-h-[44px] min-w-[44px] sm:min-h-[36px] sm:min-w-0 px-2 rounded-lg hover:bg-hover text-ink-2 inline-flex items-center gap-1 text-xs"
        >
          <FolderInput className="w-3.5 h-3.5" />
          <span className="hidden sm:inline">Move</span>
        </button>
        <button
          type="button"
          onClick={onCopy}
          aria-label="Copy"
          className="min-h-[44px] min-w-[44px] sm:min-h-[36px] sm:min-w-0 px-2 rounded-lg hover:bg-hover text-ink-2 inline-flex items-center gap-1 text-xs"
        >
          <Copy className="w-3.5 h-3.5" />
        </button>
        <button
          type="button"
          onClick={onCut}
          aria-label="Cut"
          className="min-h-[44px] min-w-[44px] sm:min-h-[36px] sm:min-w-0 px-2 rounded-lg hover:bg-hover text-ink-2 inline-flex items-center gap-1 text-xs"
        >
          <Scissors className="w-3.5 h-3.5" />
        </button>
        <button
          type="button"
          onClick={onTrash}
          aria-label="Move to Trash"
          className="min-h-[44px] min-w-[44px] sm:min-h-[36px] sm:min-w-0 px-2 rounded-lg hover:bg-[var(--status-danger-soft)] text-danger inline-flex items-center gap-1 text-xs"
        >
          <Trash2 className="w-3.5 h-3.5" />
        </button>
        <button
          type="button"
          onClick={onClear}
          aria-label="Clear selection"
          className="min-h-[44px] min-w-[44px] sm:min-h-[36px] sm:min-w-0 px-2 rounded-lg hover:bg-hover text-ink-2 inline-flex items-center justify-center"
        >
          <X className="w-3.5 h-3.5" />
        </button>
      </div>
      <DownloadChoiceModal
        open={downloadOpen}
        drive={drive}
        nodeIds={selectedIds}
        label={`${selectedIds.length} items`}
        onClose={() => setDownloadOpen(false)}
      />
    </div>
  );
}
