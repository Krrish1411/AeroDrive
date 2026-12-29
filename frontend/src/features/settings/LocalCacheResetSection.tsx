import { useEffect, useState } from 'react';
import { Database, ImageOff, RotateCcw } from 'lucide-react';
import { apiRequest, formatBytes } from '../../lib/api';
import { useDriveStore } from '../../stores/useDriveStore';
import { useUiStore } from '../../stores/useUiStore';

export function LocalCacheResetSection() {
  const [confirming, setConfirming] = useState(false);
  const [busy, setBusy] = useState(false);
  const [thumbBusy, setThumbBusy] = useState(false);
  const [thumbUsedBytes, setThumbUsedBytes] = useState<number>(0);
  const showToast = useUiStore((s) => s.showToast);

  useEffect(() => {
    void apiRequest<{ local_cache_used_bytes?: number }>('/api/v1/health')
      .then((h) => setThumbUsedBytes(h.local_cache_used_bytes ?? 0))
      .catch(() => {});
  }, []);

  const handleClearThumbs = async () => {
    setThumbBusy(true);
    try {
      const res = await apiRequest<{ freed_bytes?: number; local_cache_used_bytes?: number }>(
        '/api/v1/thumbs/clear-cache',
        { method: 'POST' }
      );
      setThumbUsedBytes(res.local_cache_used_bytes ?? 0);
      const freedMB = ((res.freed_bytes ?? 0) / (1024 * 1024)).toFixed(1);
      showToast(`Thumbnail cache cleared (freed ${freedMB} MB) — your Drive files were untouched.`);
    } catch (err) {
      showToast(err instanceof Error ? err.message : 'Failed to clear thumbnail cache.');
    } finally {
      setThumbBusy(false);
    }
  };

  const handleResetCache = async () => {
    setBusy(true);
    try {
      await apiRequest<{ reset?: boolean }>('/api/v1/storage/reset-cache', {
        method: 'POST',
      });
      const driveStore = useDriveStore.getState();
      driveStore.setDrive('normal');
      await Promise.all([driveStore.fetchNodes(), driveStore.fetchStats()]);
      setConfirming(false);
      showToast('Local drive cache cleared — Telegram login preserved.');
    } catch (err) {
      showToast(err instanceof Error ? err.message : 'Failed to reset local drive cache.');
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="space-y-3">
      <div className="rounded-xl bg-surface border border-[var(--border-subtle)] p-4 space-y-3">
        <div className="flex items-start gap-2.5">
          <div className="rounded-lg bg-[var(--accent-drive-soft)] p-2 text-drive shrink-0">
            <ImageOff className="w-4 h-4" />
          </div>
          <div className="min-w-0 flex-1 space-y-1">
            <h3 className="text-sm font-semibold text-ink">Clear Thumbnail Cache</h3>
            <p className="text-xs text-ink-2 leading-relaxed">
              Removes cached Normal Drive thumbnails from disk only ({formatBytes(thumbUsedBytes)} used). Your Drive folders, files, and Telegram login stay completely untouched.
            </p>
          </div>
        </div>
        <button
          type="button"
          disabled={thumbBusy}
          onClick={() => void handleClearThumbs()}
          className="min-h-[40px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] hover:bg-hover text-xs font-medium text-drive inline-flex items-center gap-2 disabled:opacity-50"
        >
          <ImageOff className="w-3.5 h-3.5" />
          {thumbBusy ? 'Clearing thumbnails...' : 'Clear Thumbnail Cache'}
        </button>
      </div>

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
          className="min-h-[40px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] hover:bg-hover text-xs font-medium text-danger inline-flex items-center gap-2"
        >
          <RotateCcw className="w-3.5 h-3.5" />
          Reset Local Drive Cache (Keep Login)
        </button>
      ) : (
        <div className="flex flex-wrap items-center gap-2 pt-1">
          <button
            type="button"
            disabled={busy}
            onClick={() => void handleResetCache()}
            className="min-h-[40px] px-3.5 rounded-xl bg-[var(--status-danger)] text-white text-xs font-semibold inline-flex items-center gap-1.5 disabled:opacity-50"
          >
            <RotateCcw className={`w-3.5 h-3.5 ${busy ? 'animate-spin' : ''}`} />
            {busy ? 'Clearing cache...' : 'Confirm Reset (Keep Login)'}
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
    </div>
  );
}
