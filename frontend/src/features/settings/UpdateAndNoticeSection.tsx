import { useEffect, useState } from 'react';
import { Info, RefreshCw } from 'lucide-react';
import { apiRequest } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';
import { APP_VERSION } from '../../lib/version';
import type { UpdateCheckDTO } from '../../lib/types';
import { useUiStore } from '../../stores/useUiStore';

export function UpdateAndNoticeSection() {
  const [pkgLabel, setPkgLabel] = useState('');
  const [checking, setChecking] = useState(false);
  const [statusMsg, setStatusMsg] = useState('');
  const setNoticeOpen = useUiStore((s) => s.setNoticeOpen);
  const setUpdateModalInfo = useUiStore((s) => s.setUpdateModalInfo);

  useEffect(() => {
    void apiRequest<UpdateCheckDTO>('/api/v1/system/update-check')
      .then((res) => {
        if (res.package_label) setPkgLabel(res.package_label);
      })
      .catch(() => {
        // Silent best-effort label probe.
      });
  }, []);

  const checkUpdates = async () => {
    if (checking) return;
    setChecking(true);
    setStatusMsg('');
    try {
      const res = await apiRequest<UpdateCheckDTO>('/api/v1/system/update-check');
      if (res.package_label) setPkgLabel(res.package_label);
      if (res.offline) {
        setStatusMsg('Offline — unable to check GitHub');
      } else if (res.update_available) {
        setUpdateModalInfo(res);
      } else {
        setStatusMsg("You're on the latest version");
      }
    } catch (err) {
      setStatusMsg(formatUserError(err, 'Unable to check for updates right now.'));
    } finally {
      setChecking(false);
    }
  };

  return (
    <div className="rounded-[12px] border border-[var(--border-subtle)] bg-surface p-4 w-full min-w-0 overflow-x-hidden">
      <div className="flex flex-wrap items-center justify-between gap-3 min-w-0">
        <div className="min-w-0 flex-1">
          <div className="text-sm font-medium text-[var(--text-primary)] tabular-nums">
            AeroDrive v{APP_VERSION}
          </div>
          <div className="text-xs text-[var(--text-muted)]">
            {pkgLabel || 'Detecting package format...'}
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            disabled={checking}
            onClick={() => void checkUpdates()}
            className="inline-flex min-h-[44px] sm:min-h-[36px] items-center gap-1.5 rounded-[8px] border border-[var(--border-subtle)] bg-elevated px-3 text-xs font-medium text-[var(--text-primary)] disabled:opacity-50"
          >
            <RefreshCw size={12} className={checking ? 'animate-spin' : ''} />
            {checking ? 'Checking...' : 'Check for Updates'}
          </button>
          <button
            type="button"
            onClick={() => setNoticeOpen(true)}
            className="inline-flex min-h-[44px] sm:min-h-[36px] items-center gap-1.5 rounded-[8px] border border-[var(--border-subtle)] px-3 text-xs font-medium text-[var(--text-primary)] hover:bg-elevated"
          >
            <Info size={12} />
            App Notice &amp; Info
          </button>
        </div>
      </div>
      {statusMsg && <p role="status" aria-live="polite" className="mt-2 text-xs text-[var(--text-muted)]">{statusMsg}</p>}
    </div>
  );
}
