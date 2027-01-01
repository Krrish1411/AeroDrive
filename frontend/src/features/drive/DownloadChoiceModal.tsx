import { useEffect, useRef } from 'react';
import { formatUserError } from '../../lib/formatUserError';
import { Archive, FolderDown } from 'lucide-react';
import { ResponsiveSheet } from '../../components/ui/ResponsiveSheet';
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
  const triggeredRef = useRef(false);

  useEffect(() => {
    if (open) triggeredRef.current = false;
  }, [open]);

  const trigger = (mode: 'zip' | 'individual') => {
    if (triggeredRef.current) return;
    triggeredRef.current = true;
    onClose();
    void downloadBatch(drive, nodeIds, mode, label)
      .then((msg) => useUiStore.getState().showToast(msg))
      .catch((err) =>
        useUiStore.getState().showToast(formatUserError(err, 'Download failed'))
      );
  };

  return (
    <ResponsiveSheet
      open={open}
      onOpenChange={(v) => { if (!v) onClose(); }}
      title={`Download ${label}`}
      maxWidthClass="sm:max-w-sm"
    >
      <div className="space-y-3">
        <p className="text-xs text-ink-2">
          Choose how to save {nodeIds.length === 1 ? 'this folder' : `${nodeIds.length} selected items`} to your Downloads folder:
        </p>
        <div className="space-y-2 pt-1">
          <button
            type="button"
            onClick={() => trigger('zip')}
            className="w-full min-h-[44px] px-3 rounded-xl border border-[var(--accent-drive-border)] bg-[var(--accent-drive-soft)] hover:bg-drive/20 text-left flex items-center gap-3 aero-press"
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
            className="w-full min-h-[44px] px-3 rounded-xl border border-[var(--border-subtle)] bg-elevated hover:bg-hover text-left flex items-center gap-3 aero-press"
          >
            <FolderDown className="w-4 h-4 text-ink-2 shrink-0" />
            <div>
              <p className="text-xs font-semibold text-ink">Download Individual Files</p>
              <p className="text-[11px] text-ink-2">Keep original folder layout</p>
            </div>
          </button>
        </div>
      </div>
    </ResponsiveSheet>
  );
}
