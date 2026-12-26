import { Archive, FolderDown, X } from 'lucide-react';
import { downloadBatch } from '../../lib/download';
import { useUiStore } from '../../stores/useUiStore';
import type { DriveType } from '../../lib/types';

interface DownloadChoiceModalProps {
  open: boolean;
  drive: DriveType;
  nodeIds: string[];
  label: string;
  onClose: () => void;
}

export function DownloadChoiceModal({
  open,
  drive,
  nodeIds,
  label,
  onClose,
}: DownloadChoiceModalProps) {
  if (!open) return null;

  const trigger = (mode: 'zip' | 'individual') => {
    onClose();
    void downloadBatch(drive, nodeIds, mode, label)
      .then((msg) => useUiStore.getState().showToast(msg))
      .catch((err) =>
        useUiStore.getState().showToast(err instanceof Error ? err.message : 'Download failed')
      );
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4"
      role="dialog"
      aria-modal="true"
      onClick={onClose}
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="aero-modal w-full max-w-sm rounded-2xl p-5 space-y-3"
      >
        <div className="flex items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-ink truncate">Download {label}</h3>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close"
            className="p-1 rounded-lg hover:bg-hover text-ink-2"
          >
            <X className="w-4 h-4" />
          </button>
        </div>
        <p className="text-xs text-ink-2">
          Choose how to save {nodeIds.length === 1 ? 'this folder' : `${nodeIds.length} selected items`} to your Downloads folder:
        </p>
        <div className="space-y-2 pt-1">
          <button
            type="button"
            onClick={() => trigger('zip')}
            className="w-full min-h-[44px] px-3 rounded-xl border border-[var(--accent-drive-border)] bg-[var(--accent-drive-soft)] hover:bg-drive/20 text-left flex items-center gap-3 transition-colors"
          >
            <Archive className="w-4 h-4 text-drive shrink-0" />
            <div>
              <p className="text-xs font-semibold text-ink">Download as ZIP</p>
              <p className="text-[11px] text-ink-2">One compact archive file</p>
            </div>
          </button>
          <button
            type="button"
            onClick={() => trigger('individual')}
            className="w-full min-h-[44px] px-3 rounded-xl border border-[var(--border-subtle)] bg-elevated hover:bg-hover text-left flex items-center gap-3 transition-colors"
          >
            <FolderDown className="w-4 h-4 text-ink-2 shrink-0" />
            <div>
              <p className="text-xs font-semibold text-ink">Download Individual Files</p>
              <p className="text-[11px] text-ink-2">Keep original folder layout</p>
            </div>
          </button>
        </div>
      </div>
    </div>
  );
}
