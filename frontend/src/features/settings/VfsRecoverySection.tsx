import { useEffect, useState } from 'react';
import { AlertTriangle, RefreshCw, ShieldCheck } from 'lucide-react';
import { apiRequest } from '../../lib/api';
import { useDriveStore } from '../../stores/useDriveStore';
import { useUiStore } from '../../stores/useUiStore';

interface VFSStatusDTO {
  schema_version: number;
  min_reader_version: number;
  supported_version: number;
  read_only_locked: boolean;
}

interface RebuildReportDTO {
  drive: string;
  scanned_messages: number;
  rebuilt_blobs: number;
  rebuilt_nodes: number;
  applied_ops_events: number;
  skipped_untagged: number;
}

export function VfsRecoverySection() {
  const [status, setStatus] = useState<VFSStatusDTO | null>(null);
  const [confirming, setConfirming] = useState(false);
  const [busy, setBusy] = useState(false);
  const offline = useUiStore((s) => s.offline);
  const showToast = useUiStore((s) => s.showToast);

  useEffect(() => {
    apiRequest<VFSStatusDTO>('/api/v1/vfs/status')
      .then(setStatus)
      .catch(() => undefined);
  }, []);

  const handleRebuild = async () => {
    setBusy(true);
    try {
      const report = await apiRequest<RebuildReportDTO>('/api/v1/storage/rebuild', {
        method: 'POST',
        body: JSON.stringify({ drive: 'normal' }),
      });
      const driveStore = useDriveStore.getState();
      await Promise.all([driveStore.fetchNodes(), driveStore.fetchStats()]);
      setConfirming(false);
      showToast(
        `Rebuilt ${report.rebuilt_nodes} items and ${report.applied_ops_events} ops from Telegram.`,
      );
    } catch (err) {
      showToast(err instanceof Error ? err.message : 'Failed to rebuild drive from Telegram.');
    } finally {
      setBusy(false);
    }
  };

  const versionLabel = status
    ? `VFS v${status.schema_version} • Time-Machine & Safety Guard Active`
    : 'VFS v2 • Time-Machine & Safety Guard Active';

  return (
    <div className="rounded-xl bg-surface border border-[var(--border-subtle)] p-4 space-y-3">
      <div className="flex items-start gap-2.5">
        <div className="rounded-lg bg-[var(--accent-drive-soft)] p-2 text-drive shrink-0">
          <ShieldCheck className="w-4 h-4" />
        </div>
        <div className="min-w-0 flex-1 space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <h3 className="text-sm font-semibold text-ink">Zero-VFS Recovery &amp; Time-Machine</h3>
            <span className="px-2 py-0.5 rounded-full bg-elevated border border-[var(--border-subtle)] text-[10px] font-medium text-ink-2">
              {versionLabel}
            </span>
          </div>
          <p className="text-xs text-ink-2 leading-relaxed">
            Reconstruct your Normal Drive index directly from Telegram captions and event logs if
            cloud snapshots are ever lost or corrupted.
          </p>
        </div>
      </div>

      {status?.read_only_locked && (
        <div className="rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-2 flex items-center gap-2 text-xs text-amber-600 dark:text-amber-300">
          <AlertTriangle className="w-4 h-4 shrink-0" />
          <span>Newer VFS schema detected — update AeroDrive before editing.</span>
        </div>
      )}

      {!confirming ? (
        <button
          type="button"
          disabled={offline || busy}
          onClick={() => setConfirming(true)}
          className="min-h-[40px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] hover:bg-hover text-xs font-medium text-ink inline-flex items-center gap-2 disabled:opacity-40"
        >
          <RefreshCw className="w-3.5 h-3.5 text-drive" />
          Rebuild Drive from Telegram
        </button>
      ) : (
        <div className="flex flex-wrap items-center gap-2 pt-1">
          <button
            type="button"
            disabled={offline || busy}
            onClick={() => void handleRebuild()}
            className="min-h-[40px] px-3.5 rounded-xl bg-drive text-canvas text-xs font-semibold inline-flex items-center gap-1.5 disabled:opacity-50"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${busy ? 'animate-spin' : ''}`} />
            {busy ? 'Rebuilding...' : 'Confirm Rebuild'}
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => setConfirming(false)}
            className="min-h-[40px] px-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-medium text-ink-2 hover:text-ink disabled:opacity-50"
          >
            Cancel
          </button>
        </div>
      )}
    </div>
  );
}
