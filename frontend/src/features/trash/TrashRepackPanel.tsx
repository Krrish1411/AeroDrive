import { formatBytes } from '../../lib/api';
import type { DriveType, RepackCandidateDTO } from '../../lib/types';

interface TrashRepackPanelProps {
  activeDrive: DriveType;
  loading: boolean;
  repackError: string | null;
  candidates: RepackCandidateDTO[];
  repackingIds: Set<string>;
  onRetry: () => void;
  onRepack: (blobId: string, folderName: string) => void;
}

export function TrashRepackPanel({
  activeDrive,
  loading,
  repackError,
  candidates,
  repackingIds,
  onRetry,
  onRepack,
}: TrashRepackPanelProps) {
  return (
    <div id="trash-panel-repack" role="tabpanel" aria-labelledby="trash-tab-repack" className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-[11px] text-ink-2">
          Optimize Folder Storage downloads active files, removes deleted bloat, and uploads a clean archive (uses internet bandwidth).
        </p>
        <span
          className={`px-2 py-0.5 rounded-full text-[10px] font-semibold border shrink-0 ${
            activeDrive === 'vault'
              ? 'bg-[var(--accent-vault-soft)] border-[var(--accent-vault-border)] text-vault'
              : 'bg-[var(--accent-drive-soft)] border-[var(--accent-drive-border)] text-drive'
          }`}
        >
          Target: {activeDrive === 'vault' ? 'Encrypted Vault' : 'Normal Drive'}
        </span>
      </div>
      {repackError ? (
        <div className="py-10 text-center space-y-2">
          <p role="alert" className="text-xs text-danger">{repackError}</p>
          <button type="button" onClick={onRetry} className="min-h-[44px] md:min-h-[36px] px-3.5 rounded-lg bg-elevated border border-[var(--border-subtle)] text-xs font-medium text-ink">
            Retry
          </button>
        </div>
      ) : loading && candidates.length === 0 ? (
        <div aria-busy="true" className="space-y-2">
          <span className="sr-only">Loading...</span>
          {Array.from({ length: 3 }, (_, i) => (<div key={i} className="h-14 rounded-xl aero-skeleton" />))}
        </div>
      ) : candidates.length === 0 ? (
        <p className="text-xs text-ink-muted py-12 text-center">
          All ZIP / Vault volumes are compact and healthy.
        </p>
      ) : (
        candidates.map((c, idx) => (
          <div
            key={c.blob_id}
            className="flex flex-wrap items-center justify-between gap-3 p-3 rounded-xl bg-surface border border-[var(--border-subtle)]"
          >
            <div className="min-w-0">
              <p className="text-xs font-medium text-ink truncate">
                {c.folder_name || `Archive Bundle #${idx + 1}`}
              </p>
              <p className="text-[11px] font-mono text-warn tabular-nums">
                {formatBytes(c.dead_bytes)} wasted / {formatBytes(c.size_bytes)} ({c.dead_pct.toFixed(1)}%)
                {typeof c.active_files === 'number' && c.active_files > 0 ? ` • ${c.active_files} active` : ''}
              </p>
            </div>
            <button
              type="button"
              disabled={repackingIds.has(c.blob_id)}
              onClick={() => onRepack(c.blob_id, c.folder_name || `Archive Bundle #${idx + 1}`)}
              className="min-h-[44px] md:min-h-[34px] px-3 rounded-lg bg-drive text-canvas text-xs font-semibold shrink-0 disabled:opacity-50 aero-press"
            >
              {repackingIds.has(c.blob_id) ? 'Cleaning...' : 'Clean Up Now'}
            </button>
          </div>
        ))
      )}
    </div>
  );
}
