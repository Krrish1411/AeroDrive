import { useState } from 'react';
import { Archive, FileUp, Info, X } from 'lucide-react';
import { formatBytes } from '../../lib/api';

interface LocalDirInfo {
  path: string;
  name: string;
  fileCount: number;
  totalBytes: number;
}

interface UploadDecisionModalProps {
  files: File[];
  isFolder?: boolean;
  localDir?: LocalDirInfo | null;
  onCancel: () => void;
  onConfirm: (mode: 'individual' | 'zip_folder') => void;
}

export function UploadDecisionModal({
  files,
  isFolder = false,
  localDir = null,
  onCancel,
  onConfirm,
}: UploadDecisionModalProps) {
  const fileCount = localDir ? localDir.fileCount : files.length;
  const totalBytes = localDir ? localDir.totalBytes : files.reduce((acc, f) => acc + f.size, 0);
  const autoZip = fileCount > 20 && !isFolder && !localDir;
  const defaultZip = isFolder || Boolean(localDir) || fileCount > 20;
  const [mode, setMode] = useState<'individual' | 'zip_folder'>(
    defaultZip ? 'zip_folder' : 'individual'
  );

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-3 aero-backdrop-in">
      <div className="aero-modal rounded-2xl w-full max-w-md max-h-[96%] overflow-y-auto aero-enter">
        <div className="aero-modal-header flex items-center justify-between px-5 py-4 border-b border-[var(--border-subtle)]">
          <h2 className="text-base font-semibold truncate">
            {localDir ? `Upload "${localDir.name}"` : `Upload ${fileCount} item(s)`}
          </h2>
          <button
            type="button"
            onClick={onCancel}
            aria-label="Close"
            className="min-h-[40px] min-w-[40px] inline-flex items-center justify-center rounded-lg hover:bg-hover text-ink-2 shrink-0"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="p-5 space-y-4">
          <p className="text-xs font-mono text-ink-2 tabular-nums">
            {fileCount} file(s) • Total size: {formatBytes(totalBytes)} •{' '}
            {mode === 'zip_folder' ? 'Seekable Virtual ZIP' : 'Direct RAM Stream'}
          </p>

          {autoZip ? (
            <div className="rounded-xl p-3.5 bg-[var(--accent-drive-soft)] border border-[var(--accent-drive-border)] flex gap-2.5">
              <Info className="w-4 h-4 text-drive shrink-0 mt-0.5" />
              <p className="text-xs leading-relaxed text-ink">
                More than 20 files detected — automatically bundling into a seekable{' '}
                <span className="font-mono">.zip</span> virtual folder for fast, Telegram
                rate-limit-safe upload.
              </p>
            </div>
          ) : (
            <div className="space-y-2">
              <button
                type="button"
                onClick={() => setMode('zip_folder')}
                className={`w-full p-3.5 rounded-xl border text-left flex items-start gap-3 transition-colors ${
                  mode === 'zip_folder'
                    ? 'bg-[var(--accent-drive-soft)] border-[var(--accent-drive-border)]'
                    : 'bg-elevated border-[var(--border-subtle)]'
                }`}
              >
                <Archive className="w-5 h-5 text-drive shrink-0 mt-0.5" />
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2">
                    <p className="text-sm font-medium text-ink">Bundle as Virtual ZIP Folder</p>
                    <span className="text-[10px] font-mono px-1.5 py-0.5 rounded bg-drive/15 text-drive">
                      Recommended
                    </span>
                  </div>
                  <p className="text-xs text-ink-2">
                    Streamed live with instant seeking inside Telegram.
                  </p>
                </div>
              </button>

              <button
                type="button"
                onClick={() => setMode('individual')}
                className={`w-full p-3.5 rounded-xl border text-left flex items-start gap-3 transition-colors ${
                  mode === 'individual'
                    ? 'bg-[var(--accent-drive-soft)] border-[var(--accent-drive-border)]'
                    : 'bg-elevated border-[var(--border-subtle)]'
                }`}
              >
                <FileUp className="w-5 h-5 text-drive shrink-0 mt-0.5" />
                <div>
                  <p className="text-sm font-medium text-ink">Upload Individually</p>
                  <p className="text-xs text-ink-2">Skips uploading duplicate copies of the same file.</p>
                </div>
              </button>
            </div>
          )}

          <div className="flex gap-2 pt-1">
            <button
              type="button"
              onClick={onCancel}
              className="flex-1 min-h-[46px] rounded-xl bg-elevated text-ink text-sm font-medium"
            >
              Cancel
            </button>
            <button
              type="button"
              onClick={() => onConfirm(autoZip ? 'zip_folder' : mode)}
              className="flex-1 min-h-[46px] rounded-xl bg-drive text-canvas text-sm font-semibold"
            >
              Start Upload
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
