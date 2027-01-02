import { useRef, useState } from 'react';
import { Archive, FileUp, Info } from 'lucide-react';
import { ResponsiveSheet } from '../../components/ui/ResponsiveSheet';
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
  localDirs?: LocalDirInfo[];
  looseFileCount?: number;
  onCancel: () => void;
  onConfirm: (mode: 'individual' | 'zip_folder') => void;
}

export function UploadDecisionModal({
  files,
  isFolder = false,
  localDir = null,
  localDirs,
  looseFileCount = 0,
  onCancel,
  onConfirm,
}: UploadDecisionModalProps) {
  const dirsList = localDirs && localDirs.length > 0 ? localDirs : localDir ? [localDir] : [];
  const hasLocalDirs = dirsList.length > 0;
  const fileCount = hasLocalDirs
    ? dirsList.reduce((acc, d) => acc + d.fileCount, 0) + looseFileCount
    : files.length;
  const totalBytes = hasLocalDirs
    ? dirsList.reduce((acc, d) => acc + d.totalBytes, 0)
    : files.reduce((acc, f) => acc + f.size, 0);
  const autoZip = fileCount > 20 && !isFolder && !hasLocalDirs;
  const defaultZip = isFolder || hasLocalDirs || fileCount > 20;
  const [mode, setMode] = useState<'individual' | 'zip_folder'>(
    defaultZip ? 'zip_folder' : 'individual'
  );
  const [submitting, setSubmitting] = useState(false);
  const submittingRef = useRef(false);
  const modalTitle =
    dirsList.length > 1
      ? `Upload ${dirsList.length} folders`
      : dirsList.length === 1
        ? `Upload "${dirsList[0].name}"`
        : `Upload ${fileCount} item(s)`;

  return (
    <ResponsiveSheet
      open
      onOpenChange={(v) => { if (!v && !submittingRef.current) onCancel(); }}
      title={modalTitle}
    >
      <div className="space-y-4">
        <p className="text-xs font-mono text-ink-2 tabular-nums">
          {fileCount} file(s)
          {looseFileCount > 0 ? ` (plus ${looseFileCount} loose file${looseFileCount === 1 ? '' : 's'})` : ''} • Total size: {formatBytes(totalBytes)} •{' '}
          {mode === 'zip_folder' ? 'Packed Cloud Folder' : 'Direct RAM Stream'}
        </p>

        {autoZip ? (
          <div className="rounded-xl p-3.5 bg-[var(--accent-drive-soft)] border border-[var(--accent-drive-border)] flex gap-2.5">
            <Info className="w-4 h-4 text-drive shrink-0 mt-0.5" />
            <p className="text-xs leading-relaxed text-ink">
              More than 20 files detected — automatically bundling into a packed cloud folder for fast, Telegram rate-limit-safe upload.
            </p>
          </div>
        ) : (
          <div role="radiogroup" aria-label="Upload mode" onKeyDown={(e) => { if (e.key === 'ArrowUp' || e.key === 'ArrowDown' || e.key === 'ArrowLeft' || e.key === 'ArrowRight') { e.preventDefault(); const next = mode === 'zip_folder' ? 'individual' : 'zip_folder'; setMode(next); document.getElementById(`upload-mode-${next}`)?.focus(); } }} className="space-y-2">
            <button
              id="upload-mode-zip_folder"
              type="button"
              role="radio"
              aria-checked={mode === 'zip_folder'}
              tabIndex={mode === 'zip_folder' ? 0 : -1}
              onClick={() => setMode('zip_folder')}
              className={`w-full p-3.5 rounded-xl border text-left flex items-start gap-3 aero-press ${
                mode === 'zip_folder'
                  ? 'bg-[var(--accent-drive-soft)] border-[var(--accent-drive-border)]'
                  : 'bg-elevated border-[var(--border-subtle)]'
              }`}
            >
              <Archive className="w-5 h-5 text-drive shrink-0 mt-0.5" />
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2">
                  <p className="text-sm font-medium text-ink">Bundle as Packed Folder</p>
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
              id="upload-mode-individual"
              type="button"
              role="radio"
              aria-checked={mode === 'individual'}
              tabIndex={mode === 'individual' ? 0 : -1}
              onClick={() => setMode('individual')}
              className={`w-full p-3.5 rounded-xl border text-left flex items-start gap-3 aero-press ${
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
            disabled={submitting}
            onClick={onCancel}
            className="flex-1 min-h-[46px] rounded-xl bg-elevated text-ink text-sm font-medium aero-press disabled:opacity-50"
          >
            Cancel
          </button>
          <button
            type="button"
            disabled={submitting}
            onClick={() => {
              if (submittingRef.current || submitting) return;
              submittingRef.current = true;
              setSubmitting(true);
              onConfirm(autoZip ? 'zip_folder' : mode);
            }}
            className="flex-1 min-h-[46px] rounded-xl bg-drive text-canvas text-sm font-semibold aero-press disabled:opacity-50"
          >
            {submitting ? 'Starting...' : 'Start Upload'}
          </button>
        </div>
      </div>
    </ResponsiveSheet>
  );
}
