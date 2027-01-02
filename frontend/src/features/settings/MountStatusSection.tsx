import { useCallback, useEffect, useState } from 'react';
import { formatUserError } from '../../lib/formatUserError';
import { HardDrive } from 'lucide-react';
import { AeroToggle } from '../../components/ui/AeroToggle';
import { apiRequest } from '../../lib/api';
import type { AppConfigDTO } from '../../lib/types';

interface MountStatusDTO {
  available: boolean;
  mounted: boolean;
  mount_point?: string;
  driver?: string;
  reason?: string;
  download_url?: string;
}

export function MountStatusSection() {
  const [status, setStatus] = useState<MountStatusDTO | null>(null);
  const [autoMount, setAutoMount] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const fetchStatus = useCallback(() => {
    void apiRequest<MountStatusDTO>('/api/v1/mount/status')
      .then(setStatus)
      .catch(() => setStatus(null));
    void apiRequest<AppConfigDTO>('/api/v1/config')
      .then((c) => setAutoMount(Boolean(c.auto_mount_on_startup)))
      .catch(() => {});
  }, []);

  useEffect(() => {
    fetchStatus();
    window.addEventListener('focus', fetchStatus);
    window.addEventListener('aerodrive:drive-refresh', fetchStatus);
    return () => {
      window.removeEventListener('focus', fetchStatus);
      window.removeEventListener('aerodrive:drive-refresh', fetchStatus);
    };
  }, [fetchStatus]);

  const toggleAutoMount = async (next: boolean) => {
    setAutoMount(next);
    try {
      await apiRequest<AppConfigDTO>('/api/v1/config', {
        method: 'PATCH',
        body: JSON.stringify({ auto_mount_on_startup: next }),
      });
    } catch (e) {
      setAutoMount(!next);
      setError(formatUserError(e, 'Failed to save auto-mount preference.'));
    }
  };

  const toggleMount = async () => {
    if (!status || busy) return;
    setBusy(true);
    setError('');
    try {
      const path = status.mounted ? '/api/v1/mount/disable' : '/api/v1/mount/enable';
      const next = await apiRequest<MountStatusDTO>(path, { method: 'POST', body: '{}' });
      setStatus(next);
      const syncTray = (window as unknown as { go?: { main?: { DesktopBridge?: { SyncTray?: () => Promise<void> } } } }).go?.main?.DesktopBridge?.SyncTray;
      void syncTray?.()?.catch(() => undefined);
    } catch (e) {
      setError(formatUserError(e, 'Mount operation failed.'));
    } finally {
      setBusy(false);
    }
  };

  if (!status) return null;

  return (
    <div className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2.5">
          <HardDrive size={16} className="text-[var(--accent-drive)]" />
          <div>
            <div className="text-sm font-medium text-[var(--text-primary)]">
              Native Drive Mount
            </div>
            <div className="text-xs text-[var(--text-muted)]">
              {status.mounted
                ? `Mounted at ${status.mount_point || 'AeroDrive'} (${status.driver || 'native'})`
                : status.available
                  ? `Ready (${status.driver || 'native'})`
                  : status.reason === 'windows_mount_not_implemented'
                    ? 'Native drive mount is currently available on Linux only.'
                    : status.reason === 'winfsp_missing'
                      ? 'WinFsp driver is required on Windows.'
                      : status.reason === 'dev_fuse_unavailable'
                        ? 'FUSE (/dev/fuse) is not available on this system. Install fuse3 or run with FUSE enabled.'
                        : status.reason === 'fusermount_missing'
                          ? 'fusermount3 / fusermount binary not found. Install the fuse3 package to mount AeroDrive.'
                          : `Unavailable (${status.reason || 'unsupported'})`}
            </div>
          </div>
        </div>

        <div className="flex items-center gap-2">
          {!status.available && (status.reason === 'windows_mount_not_implemented' || status.reason === 'winfsp_missing') && (
            <span className="inline-flex min-h-[28px] items-center rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface-elevated)] px-2.5 text-[11px] font-medium text-[var(--text-muted)]">
              Coming Soon on Windows
            </span>
          )}
          <button
            type="button"
            disabled={!status.available || busy}
            onClick={() => void toggleMount()}
            className="min-h-[44px] sm:min-h-[36px] rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface-elevated)] px-3 text-xs font-medium text-[var(--text-primary)] disabled:opacity-50"
          >
            {busy ? 'Working...' : status.mounted ? 'Unmount' : 'Enable Mount'}
          </button>
        </div>
      </div>
      {status.available && (
        <div className="mt-3 border-t border-[var(--border-subtle)] pt-3">
          <AeroToggle
            label="Auto-mount drive when AeroDrive starts"
            description="Automatically mounts ~/AeroDrive on launch so your files are ready in your file manager."
            checked={autoMount}
            onChange={(v) => void toggleAutoMount(v)}
          />
        </div>
      )}
      {error && <p role="alert" className="mt-2 text-xs text-[var(--status-danger)]">{error}</p>}
    </div>
  );
}
