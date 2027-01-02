import { useRef, useState } from 'react';
import { formatUserError } from '../../lib/formatUserError';
import { Database, RotateCcw } from 'lucide-react';
import { ApiError, apiRequest } from '../../lib/api';
import { useDriveStore } from '../../stores/useDriveStore';
import { useUiStore } from '../../stores/useUiStore';

export function LocalCacheResetSection() {
  const [confirming, setConfirming] = useState(false);
  const [syncFlushBlocked, setSyncFlushBlocked] = useState(false);
  const [busy, setBusy] = useState(false);
  const resettingRef = useRef(false);
  const showToast = useUiStore((s) => s.showToast);

  const handleResetCache = async (forceDiscard = false) => {
    if (resettingRef.current) return;
    resettingRef.current = true;
    setBusy(true);
    try {
      await apiRequest<{ reset?: boolean }>('/api/v1/storage/reset-cache', {
        method: 'POST',
        body: forceDiscard ? JSON.stringify({ force_discard: true }) : undefined,
      });
      setSyncFlushBlocked(false);
      const driveStore = useDriveStore.getState();
      driveStore.setDrive('normal');
      await Promise.all([driveStore.fetchNodes(), driveStore.fetchStats()]);
      setConfirming(false);
      showToast('Local drive cache cleared — Telegram login preserved.');
    } catch (err) {
      if (err instanceof ApiError && err.status === 409 && err.code === 'SYNC_FLUSH_FAILED') {
        setSyncFlushBlocked(true);
        showToast('Pending cloud sync could not finish. Retry online, or force reset to discard unsynced changes.');
        return;
      }
      showToast(formatUserError(err, 'Failed to reset local drive cache.'));
    } finally {
      resettingRef.current = false;
      setBusy(false);
    }
  };

  return (
    <div className="rounded-xl bg-surface border border-[var(--border-subtle)] p-4 space-y-3">
      <div className="flex items-start gap-2.5">
        <div className="rounded-lg bg-[var(--status-danger-soft)] p-2 text-danger shrink-0">
          <Database className="w-4 h-4" />
        </div>
        <div className="min-w-0 flex-1 space-y-1">
          <h3 className="text-sm font-semibold text-ink">Local Drive Cache Reset</h3>
          <p className="text-xs text-ink-2 leading-relaxed">
            Clears stale local folders, ghost entries, and old blob hashes from this device. Your
            Telegram login, API keys, and cloud channel files stay untouched.
          </p>
        </div>
      </div>

      {!confirming ? (
        <button
          type="button"
          onClick={() => setConfirming(true)}
          className="min-h-[44px] sm:min-h-[40px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] hover:bg-hover text-xs font-medium text-danger inline-flex items-center gap-2"
        >
          <RotateCcw className="w-3.5 h-3.5" />
          Reset Local Drive Cache (Keep Login)
        </button>
      ) : (
        <div className="flex flex-wrap items-center gap-2 pt-1">
          <button
            type="button"
            disabled={busy}
            onClick={() => void handleResetCache(false)}
            className="min-h-[44px] sm:min-h-[40px] px-3.5 rounded-xl bg-[var(--status-danger-bg)] text-white hover:opacity-95 text-xs font-semibold inline-flex items-center gap-1.5 disabled:opacity-50"
          >
            <RotateCcw className={`w-3.5 h-3.5 ${busy ? 'animate-spin' : ''}`} />
            {busy ? 'Clearing cache...' : 'Confirm Reset (Keep Login)'}
          </button>
          {syncFlushBlocked && (
            <button
              type="button"
              disabled={busy}
              onClick={() => void handleResetCache(true)}
              className="min-h-[44px] sm:min-h-[40px] px-3.5 rounded-xl border border-[var(--status-danger)] text-[var(--status-danger)] bg-[var(--status-danger-soft)] hover:opacity-95 text-xs font-semibold disabled:opacity-50"
            >
              Force Reset (Discard Unsynced)
            </button>
          )}
          <button
            type="button"
            disabled={busy}
            onClick={() => { setConfirming(false); setSyncFlushBlocked(false); }}
            className="min-h-[44px] sm:min-h-[40px] px-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-medium text-ink-2 hover:text-ink disabled:opacity-50"
          >
            Cancel
          </button>
        </div>
      )}
    </div>
  );
}
