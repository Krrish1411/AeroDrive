import { AlertTriangle } from 'lucide-react';
import { apiRequest } from '../lib/api';
import { formatUserError } from '../lib/formatUserError';
import { useDriveStore } from '../stores/useDriveStore';
import { useUiStore } from '../stores/useUiStore';

export function CloudMismatchBanner() {
  const cloudMismatch = useUiStore((s) => s.cloudMismatch);
  const setCloudMismatch = useUiStore((s) => s.setCloudMismatch);
  const showToast = useUiStore((s) => s.showToast);

  if (!cloudMismatch) return null;

  const handleClear = async () => {
    try {
      await apiRequest('/api/v1/storage/reset-cache', { method: 'POST' });
      setCloudMismatch(false);
      await Promise.all([useDriveStore.getState().fetchNodes(), useDriveStore.getState().fetchStats()]);
      showToast('Local cache cleared.');
    } catch (err) {
      showToast(formatUserError(err, 'Failed to clear cache.'));
    }
  };

  const handlePush = async () => {
    try {
      await apiRequest('/api/v1/sync/push', { method: 'POST' });
      setCloudMismatch(false);
      showToast('Synced local file list to Telegram.');
    } catch (err) {
      showToast(formatUserError(err, 'Failed to sync file list.'));
    }
  };

  return (
    <div className="mx-3 md:mx-5 mt-2 rounded-xl bg-warn/10 border border-warn/30 px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-2 text-xs">
      <div className="flex items-start gap-2 text-warn min-w-0">
        <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5" />
        <span className="leading-snug break-words">
          No cloud index backup found in Telegram — local cache may be outdated.
        </span>
      </div>
      <div className="flex flex-wrap items-center gap-2 shrink-0">
        <button
          type="button"
          onClick={() => void handleClear()}
          className="min-h-[44px] md:min-h-[30px] px-2.5 rounded-lg bg-elevated border border-[var(--border-subtle)] text-ink hover:bg-hover font-medium"
        >
          Clear Local Cache
        </button>
        <button
          type="button"
          onClick={() => void handlePush()}
          className="min-h-[44px] md:min-h-[30px] px-2.5 rounded-lg bg-drive text-canvas font-semibold"
        >
          Push Local to Cloud
        </button>
      </div>
    </div>
  );
}
