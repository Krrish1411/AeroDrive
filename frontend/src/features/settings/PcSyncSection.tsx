import { useCallback, useEffect, useRef, useState } from 'react';
import { FolderPlus, FolderSync, RefreshCw, Trash2 } from 'lucide-react';
import { AeroSelect } from '../../components/ui/AeroSelect';
import { ApiError, apiRequest } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';
import { useDriveStore } from '../../stores/useDriveStore';
import { useUiStore } from '../../stores/useUiStore';

interface PCSyncFolderDTO {
  id: string;
  local_path: string;
  drive: string;
  last_scan_at?: number;
}

export function PcSyncSection() {
  const [folders, setFolders] = useState<PCSyncFolderDTO[]>([]);
  const [available, setAvailable] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [scanning, setScanning] = useState(false);
  const [adding, setAdding] = useState(false);
  const [syncMode, setSyncMode] = useState<'individual' | 'initial_bundle'>('individual');
  const [repackingId, setRepackingId] = useState<string | null>(null);
  const [removingId, setRemovingId] = useState<string | null>(null);
  const [confirmRemoveId, setConfirmRemoveId] = useState<string | null>(null);
  const addLockRef = useRef(false);
  const scanLockRef = useRef(false);
  const removeLockRef = useRef(false);
  const repackLockRef = useRef(false);
  const showToast = useUiStore((s) => s.showToast);
  const currentDrive = useDriveStore((s) => s.drive);
  const breadcrumbs = useDriveStore((s) => s.breadcrumbs);
  const targetFolderLabel = currentDrive === 'normal' && breadcrumbs.length > 0
    ? breadcrumbs[breadcrumbs.length - 1].name
    : 'Normal Drive (Root)';

  const loadFolders = useCallback(async () => {
    try {
      const res = await apiRequest<{ folders: PCSyncFolderDTO[] }>('/api/v1/pcsync/folders');
      setAvailable(true);
      setLoadError(null);
      setFolders(res.folders ?? []);
    } catch (err) {
      if (err instanceof ApiError && err.status === 503 && err.code === 'PCSYNC_NOT_CONFIGURED') {
        setAvailable(false);
        return;
      }
      setLoadError(formatUserError(err, 'Unable to load PC Sync folders.'));
    }
  }, []);

  useEffect(() => {
    void loadFolders();
    const onRefresh = () => { void loadFolders(); };
    window.addEventListener('focus', onRefresh);
    window.addEventListener('aerodrive:drive-refresh', onRefresh);
    return () => {
      window.removeEventListener('focus', onRefresh);
      window.removeEventListener('aerodrive:drive-refresh', onRefresh);
    };
  }, [loadFolders]);

  const handleAdd = async () => {
    if (addLockRef.current || adding) return;
    const wailsPick = (
      window as unknown as {
        go?: { main?: { DesktopBridge?: { PickFolder?: () => Promise<string> } } };
      }
    ).go?.main?.DesktopBridge?.PickFolder;
    if (typeof wailsPick !== 'function') {
      showToast('Folder picker is available in the desktop app.');
      return;
    }
    addLockRef.current = true;
    setAdding(true);
    try {
      const dirPath = await wailsPick();
      if (!dirPath) return;
      const driveState = useDriveStore.getState();
      const targetRemoteFolderId = driveState.drive === 'normal' ? (driveState.parentId || 'root') : 'root';
      const activeFolderName = driveState.drive === 'normal' && driveState.breadcrumbs.length > 0
        ? driveState.breadcrumbs[driveState.breadcrumbs.length - 1].name
        : 'Normal Drive (Root)';
      await apiRequest('/api/v1/pcsync/folders', {
        method: 'POST',
        body: JSON.stringify({
          local_path: dirPath,
          remote_folder_id: targetRemoteFolderId,
          drive: 'normal',
          sync_mode: syncMode,
        }),
      });
      await loadFolders();
      showToast(`Folder added to "${activeFolderName}" — initial sync started.`);
    } catch (err) {
      showToast(formatUserError(err, 'Failed to add sync folder'));
    } finally {
      addLockRef.current = false;
      setAdding(false);
    }
  };

  const handleScan = async () => {
    if (scanLockRef.current || scanning) return;
    scanLockRef.current = true;
    setScanning(true);
    try {
      const res = await apiRequest<{ queued_files?: number }>('/api/v1/pcsync/scan', {
        method: 'POST',
      });
      const n = res.queued_files ?? 0;
      showToast(
        n > 0 ? `Queued ${n} file(s) for sync` : 'All watched folders are up to date'
      );
    } catch (err) {
      showToast(formatUserError(err, 'Folder scan failed'));
    } finally {
      scanLockRef.current = false;
      setScanning(false);
    }
  };

  const handleRemove = async (id: string) => {
    if (removeLockRef.current || removingId) return;
    removeLockRef.current = true;
    setRemovingId(id);
    try {
      await apiRequest(`/api/v1/pcsync/folders/${encodeURIComponent(id)}`, {
        method: 'DELETE',
      });
      await loadFolders();
      showToast('Stopped watching folder.');
    } catch (err) {
      showToast(formatUserError(err, 'Failed to remove folder'));
    } finally {
      removeLockRef.current = false;
      setRemovingId(null);
    }
  };

  const handleRepack = async (id: string) => {
    if (repackLockRef.current || repackingId) return;
    repackLockRef.current = true;
    setRepackingId(id);
    try {
      const res = await apiRequest<{ status?: string; individual_files?: number }>('/api/v1/pcsync/repack', {
        method: 'POST',
        body: JSON.stringify({ folder_id: id }),
      });
      showToast(
        res.status === 'running'
          ? `Re-pack queued for ${res.individual_files ?? 0} file(s).`
          : 'Nothing to optimize right now.'
      );
    } catch (err) {
      showToast(formatUserError(err, 'Re-pack failed'));
    } finally {
      repackLockRef.current = false;
      setRepackingId(null);
    }
  };

  if (!available) return null;

  return (
    <div className="rounded-xl bg-surface border border-[var(--border-subtle)] p-4 space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <FolderSync className="w-4 h-4 text-drive" />
          <h2 className="text-xs font-semibold uppercase tracking-wider text-ink-muted">
            PC Folder Auto-Sync
          </h2>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <div className="min-w-[160px]">
            <AeroSelect
              ariaLabel="PC sync mode"
              value={syncMode}
              options={[
                { value: 'individual', label: 'Individual Files', description: 'Upload each new file directly' },
                { value: 'initial_bundle', label: 'Bundle Initial Scan', description: 'Pack existing files into 1 bundle' },
              ]}
              onChange={(v) => setSyncMode(v as 'individual' | 'initial_bundle')}
            />
          </div>
          <button
            type="button"
            disabled={scanning}
            onClick={() => void handleScan()}
            className="min-h-[44px] sm:min-h-[36px] px-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-medium text-ink inline-flex items-center gap-1.5 hover:bg-hover active:scale-[0.97] disabled:opacity-50"
          >
            <RefreshCw className={`w-3.5 h-3.5 text-drive ${scanning ? 'animate-spin' : ''}`} />
            Scan Now
          </button>
          <span className="text-[11px] text-ink-muted truncate max-w-[160px]" title={targetFolderLabel}>
            Target: {targetFolderLabel}
          </span>
          <button
            type="button"
            disabled={adding}
            onClick={() => void handleAdd()}
            className="min-h-[44px] sm:min-h-[36px] px-3 rounded-xl bg-drive text-canvas text-xs font-semibold inline-flex items-center gap-1.5 active:scale-[0.97] disabled:opacity-50"
          >
            <FolderPlus className="w-3.5 h-3.5" />
            Add Folder
          </button>
        </div>
      </div>

      {loadError && (
        <div role="alert" className="flex items-center justify-between gap-2 rounded-lg border border-danger/40 bg-danger/10 px-3 py-2 text-xs text-danger">
          <span>{loadError}</span>
          <button type="button" onClick={() => void loadFolders()} className="min-h-[44px] min-w-[44px] sm:min-h-0 sm:min-w-0 px-2 inline-flex items-center justify-center underline font-medium shrink-0">
            Retry
          </button>
        </div>
      )}
      {!loadError && folders.length === 0 ? (
        <p className="text-xs text-ink-2">
          No folders watched yet. Add a local folder to auto-sync new files to your drive.
        </p>
      ) : (
        <div className="space-y-1.5">
          {folders.map((f) => (
            <div
              key={f.id}
              className="flex items-center justify-between gap-2 px-3 py-2 rounded-lg bg-elevated text-xs"
            >
              <div className="flex items-center gap-2 min-w-0">
                <span className="truncate font-mono text-ink" title={f.local_path}>
                  {f.local_path}
                </span>
                <span className="px-1.5 py-0.5 rounded bg-surface border border-[var(--border-subtle)] text-[10px] font-mono text-ink-muted uppercase shrink-0">
                  {f.drive}
                </span>
              </div>
              <div className="flex items-center gap-1 shrink-0">
                <button
                  type="button"
                  disabled={repackingId === f.id}
                  onClick={() => void handleRepack(f.id)}
                  className="min-h-[44px] sm:min-h-[36px] px-2 rounded-lg bg-surface border border-[var(--border-subtle)] hover:bg-hover text-[11px] font-medium text-ink-2 disabled:opacity-50"
                >
                  {repackingId === f.id ? 'Packing...' : 'Re-pack'}
                </button>
                {confirmRemoveId === f.id ? (
                  <div className="flex items-center gap-1">
                    <button
                      type="button"
                      disabled={removingId === f.id}
                      onClick={() => { setConfirmRemoveId(null); void handleRemove(f.id); }}
                      className="min-h-[44px] sm:min-h-[32px] px-2 rounded-lg bg-danger-bg text-white text-[11px] font-semibold disabled:opacity-50"
                    >
                      Confirm
                    </button>
                    <button
                      type="button"
                      disabled={removingId === f.id}
                      onClick={() => setConfirmRemoveId(null)}
                      className="min-h-[44px] sm:min-h-[32px] px-2 rounded-lg bg-surface border border-[var(--border-subtle)] text-[11px] text-ink-2"
                    >
                      Cancel
                    </button>
                  </div>
                ) : (
                  <button
                    type="button"
                    disabled={removingId === f.id}
                    onClick={() => setConfirmRemoveId(f.id)}
                    aria-label={`Remove watched folder ${f.local_path}`}
                    className="min-h-[44px] min-w-[44px] sm:min-h-[36px] sm:min-w-[36px] rounded-lg hover:bg-hover text-danger inline-flex items-center justify-center shrink-0 active:scale-[0.97] disabled:opacity-50"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                )}
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
