import { useCallback, useEffect, useState } from 'react';
import { formatUserError } from '../../lib/formatUserError';
import { AlertTriangle, Lock, RefreshCw, ShieldCheck } from 'lucide-react';
import { apiRequest } from '../../lib/api';
import { useDriveStore } from '../../stores/useDriveStore';
import { useUiStore } from '../../stores/useUiStore';
import { useVaultStore } from '../../stores/useVaultStore';
import { VfsSnapshotPicker } from './VfsSnapshotPicker';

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
  const [statusError, setStatusError] = useState<string | null>(null);
  const [confirmDrive, setConfirmDrive] = useState<'normal' | 'vault' | null>(null);
  const [busyDrive, setBusyDrive] = useState<'normal' | 'vault' | null>(null);
  const [backingUp, setBackingUp] = useState(false);

  const handleBackupNow = async () => {
    setBackingUp(true);
    try {
      await apiRequest('/api/v1/vfs/backup-now', { method: 'POST' });
      showToast(
        vaultUnlocked
          ? 'Cloud index backup started.'
          : 'Normal Drive backup started (Vault is locked and was skipped).'
      );
    } catch (err) {
      showToast(formatUserError(err, 'Failed to trigger index backup.'));
    } finally {
      setBackingUp(false);
    }
  };
  const offline = useUiStore((s) => s.offline);
  const showToast = useUiStore((s) => s.showToast);
  const vaultUnlocked = useVaultStore((s) => s.unlocked);

  const loadStatus = useCallback(() => {
    setStatusError(null);
    apiRequest<VFSStatusDTO>('/api/v1/vfs/status')
      .then((res) => { setStatus(res); setStatusError(null); })
      .catch((err) => setStatusError(formatUserError(err, 'Unable to verify storage format version.')));
  }, []);

  useEffect(() => {
    loadStatus();
  }, [loadStatus]);

  const handleRebuild = async (drive: 'normal' | 'vault') => {
    setBusyDrive(drive);
    try {
      const report = await apiRequest<RebuildReportDTO>('/api/v1/storage/rebuild', {
        method: 'POST',
        body: JSON.stringify({ drive }),
      });
      const driveStore = useDriveStore.getState();
      await Promise.all([driveStore.fetchNodes(), driveStore.fetchStats()]);
      setConfirmDrive(null);
      const label = drive === 'vault' ? 'Vault' : 'Normal Drive';
      showToast(
        `${label} rebuilt: ${report.rebuilt_nodes} items and ${report.applied_ops_events} ops restored.`,
      );
    } catch (err) {
      showToast(
        formatUserError(
          err,
          drive === 'vault'
            ? 'Failed to rebuild Vault from Telegram.'
            : 'Failed to rebuild Normal Drive from Telegram.',
        ),
      );
      setConfirmDrive(null);
    } finally {
      setBusyDrive(null);
    }
  };

  return (
    <div className="rounded-xl bg-surface border border-[var(--border-subtle)] p-4 space-y-3">
      <div className="flex items-start gap-2.5">
        <div className="rounded-lg bg-[var(--accent-drive-soft)] p-2 text-drive shrink-0">
          <ShieldCheck className="w-4 h-4" />
        </div>
        <div className="min-w-0 flex-1 space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <h3 className="text-sm font-semibold text-ink">Cloud Recovery &amp; Time-Machine</h3>
            <span className="px-2 py-0.5 rounded-full bg-elevated border border-[var(--border-subtle)] text-[10px] font-medium text-ink-2">
              Time-Machine &amp; Safety Guard Active
            </span>
          </div>
          <p className="text-xs text-ink-2 leading-relaxed">
            Reconstruct your Drive index directly from Telegram captions and event logs if cloud
            snapshots are ever lost or corrupted. Normal Drive and Vault snapshots are managed separately.
          </p>
        </div>
      </div>

      {statusError && (
        <div role="alert" className="rounded-lg border border-danger/35 bg-danger/10 px-3 py-2 flex items-center justify-between gap-2 text-xs text-danger">
          <span>{statusError}</span>
          <button type="button" onClick={loadStatus} className="min-h-[44px] min-w-[44px] sm:min-h-0 sm:min-w-0 px-2 inline-flex items-center justify-center underline font-medium shrink-0">Retry</button>
        </div>
      )}

      {status?.read_only_locked && (
        <div className="rounded-lg border border-warn/35 bg-warn/15 px-3 py-2 flex items-center gap-2 text-xs text-warn">
          <AlertTriangle className="w-4 h-4 shrink-0" />
          <span>Newer storage format detected — update AeroDrive before editing.</span>
        </div>
      )}

      {!confirmDrive ? (
        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            disabled={offline || busyDrive !== null || Boolean(status?.read_only_locked)}
            onClick={() => setConfirmDrive('normal')}
            className="min-h-[44px] sm:min-h-[40px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] hover:bg-hover text-xs font-medium text-ink inline-flex items-center gap-2 disabled:opacity-40"
          >
            <RefreshCw className="w-3.5 h-3.5 text-drive" />
            Rebuild Normal Drive
          </button>
          <button
            type="button"
            disabled={offline || busyDrive !== null || !vaultUnlocked || Boolean(status?.read_only_locked)}
            onClick={() => setConfirmDrive('vault')}
            className="min-h-[44px] sm:min-h-[40px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] hover:bg-hover text-xs font-medium text-ink inline-flex items-center gap-2 disabled:opacity-40"
          >
            <Lock className="w-3.5 h-3.5 text-vault" />
            Rebuild Vault
          </button>
          <button
            type="button"
            disabled={offline || backingUp || busyDrive !== null || Boolean(status?.read_only_locked)}
            onClick={() => void handleBackupNow()}
            className="min-h-[44px] sm:min-h-[40px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] hover:bg-hover text-xs font-medium text-ink inline-flex items-center gap-2 disabled:opacity-40"
          >
            <ShieldCheck className="w-3.5 h-3.5 text-drive" />
            {backingUp ? 'Backing up...' : 'Backup Index Now'}
          </button>
          {!vaultUnlocked && (
            <span className="text-[11px] text-ink-muted">
              Locked — unlock Vault to rebuild
            </span>
          )}
        </div>
      ) : (
        <div className="flex flex-wrap items-center gap-2 pt-1">
          <button
            type="button"
            disabled={offline || busyDrive !== null || Boolean(status?.read_only_locked)}
            onClick={() => void handleRebuild(confirmDrive)}
            className="min-h-[44px] sm:min-h-[40px] px-3.5 rounded-xl bg-drive text-canvas text-xs font-semibold inline-flex items-center gap-1.5 disabled:opacity-50"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${busyDrive !== null ? 'animate-spin' : ''}`} />
            {busyDrive !== null
              ? 'Rebuilding...'
              : confirmDrive === 'vault'
                ? 'Confirm Rebuild Vault'
                : 'Confirm Rebuild Normal Drive'}
          </button>
          <button
            type="button"
            disabled={busyDrive !== null}
            onClick={() => setConfirmDrive(null)}
            className="min-h-[44px] sm:min-h-[40px] px-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-medium text-ink-2 hover:text-ink disabled:opacity-50"
          >
            Cancel
          </button>
        </div>
      )}
      <VfsSnapshotPicker />
    </div>
  );
}
