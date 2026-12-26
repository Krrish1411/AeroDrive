import { useEffect, useState } from 'react';
import { HardDrive, ExternalLink } from 'lucide-react';
import { apiRequest } from '../../lib/api';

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
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    void apiRequest<MountStatusDTO>('/api/v1/mount/status')
      .then(setStatus)
      .catch(() => setStatus(null));
  }, []);

  const toggleMount = async () => {
    if (!status || busy) return;
    setBusy(true);
    setError('');
    try {
      const path = status.mounted ? '/api/v1/mount/disable' : '/api/v1/mount/enable';
      const next = await apiRequest<MountStatusDTO>(path, { method: 'POST', body: '{}' });
      setStatus(next);
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Mount operation failed.');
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
                      : `Unavailable (${status.reason || 'unsupported'})`}
            </div>
          </div>
        </div>

        <div className="flex items-center gap-2">
          {!status.available && status.reason === 'winfsp_missing' && status.download_url && (
            <a
              href={status.download_url}
              target="_blank"
              rel="noreferrer"
              className="inline-flex min-h-[36px] items-center gap-1.5 rounded-lg border border-[var(--border-subtle)] px-3 text-xs text-[var(--accent-drive)] hover:bg-[var(--bg-surface-elevated)]"
            >
              Install WinFsp
              <ExternalLink size={12} />
            </a>
          )}
          <button
            type="button"
            disabled={!status.available || busy}
            onClick={() => void toggleMount()}
            className="min-h-[36px] rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface-elevated)] px-3 text-xs font-medium text-[var(--text-primary)] disabled:opacity-50"
          >
            {busy ? 'Working...' : status.mounted ? 'Unmount' : 'Enable Mount'}
          </button>
        </div>
      </div>
      {error && <p className="mt-2 text-xs text-[var(--status-danger)]">{error}</p>}
    </div>
  );
}
