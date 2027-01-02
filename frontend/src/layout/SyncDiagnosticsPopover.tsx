import { useEffect, useRef } from 'react';
import { createPortal } from 'react-dom';
import { X } from 'lucide-react';
import { useFocusTrap } from '../hooks/useFocusTrap';
import { apiRequest } from '../lib/api';
import { useDriveStore } from '../stores/useDriveStore';
import { useUiStore } from '../stores/useUiStore';
import { formatUserError } from '../lib/formatUserError';

interface SyncDiagnosticsPopoverProps {
  syncState: string;
  syncError: string | null;
  lastSyncAt: number | null;
  lastVfsMsgId: number | null;
  onClose: () => void;
}

export function SyncDiagnosticsPopover({
  syncState,
  syncError,
  lastSyncAt,
  lastVfsMsgId,
  onClose,
}: SyncDiagnosticsPopoverProps) {
  const fetchNodes = useDriveStore((s) => s.fetchNodes);
  const popoverRef = useRef<HTMLDivElement | null>(null);
  useFocusTrap(popoverRef, true);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        onClose();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onClose]);

  return createPortal(
    <div
      ref={popoverRef}
      data-sync-diagnostics
      role="dialog"
      aria-modal="true"
      aria-label="Sync diagnostics"
      className="fixed left-3 right-3 top-[calc(3.75rem+env(safe-area-inset-top,0px))] sm:left-auto sm:right-5 sm:top-[calc(3.5rem+env(safe-area-inset-top,0px))] sm:w-64 rounded-2xl bg-surface border border-[var(--border-strong)] shadow-2xl p-3 space-y-2.5 z-50 origin-top sm:origin-top-right aero-enter"
    >
      <div className="flex items-center justify-between gap-2 text-xs font-semibold text-ink">
        <span>Sync Diagnostics</span>
        <div className="flex items-center gap-1.5">
          <span className="text-[10px] font-mono text-ink-muted">{syncState}</span>
          <button type="button" onClick={onClose} aria-label="Close sync diagnostics" className="min-h-[32px] min-w-[32px] -mr-1 rounded-lg hover:bg-hover inline-flex items-center justify-center text-ink-2">
            <X className="w-3.5 h-3.5" />
          </button>
        </div>
      </div>
      <div className="text-[11px] font-mono text-ink-2 space-y-1">
        <div>Last sync: {lastSyncAt ? new Date(lastSyncAt * 1000).toLocaleTimeString() : '—'}</div>
        <div>Sync Checkpoint: {lastVfsMsgId ?? '—'}</div>
        {syncError && <div role="alert" className="text-danger break-words">Error: {syncError}</div>}
      </div>
      <div className="flex items-center gap-2 pt-1">
        <button
          type="button"
          onClick={() => {
            onClose();
            useUiStore.getState().setSyncState('syncing');
            void apiRequest<{ restored_nodes?: number }>('/api/v1/sync/pull', { method: 'POST' })
              .then(async (res) => {
                await Promise.all([fetchNodes(), useDriveStore.getState().fetchStats()]);
                useUiStore.getState().setSyncMeta({ state: 'synced', error: null, lastSyncAt: Math.floor(Date.now() / 1000) });
                const n = res.restored_nodes ?? 0;
                useUiStore.getState().showToast(n > 0 ? `Synced ${n} items from Telegram` : 'Drive is up to date');
              })
              .catch((err) => useUiStore.getState().setSyncMeta({ state: 'error', error: formatUserError(err, 'Pull failed') }));
          }}
          className="flex-1 min-h-[44px] md:min-h-[32px] rounded-xl bg-drive text-canvas text-[11px] font-semibold hover:opacity-90"
        >
          Pull Now
        </button>
        <button
          type="button"
          onClick={() => {
            onClose();
            useUiStore.getState().setSyncState('syncing');
            void apiRequest('/api/v1/sync/push', { method: 'POST' })
              .then(() => {
                useUiStore.getState().setSyncMeta({ state: 'synced', error: null, lastSyncAt: Math.floor(Date.now() / 1000) });
                useUiStore.getState().showToast('Synced file list to Telegram');
              })
              .catch((err) => useUiStore.getState().setSyncMeta({ state: 'error', error: formatUserError(err, 'Push failed') }));
          }}
          className="flex-1 min-h-[44px] md:min-h-[32px] rounded-xl bg-elevated border border-[var(--border-subtle)] text-[11px] font-semibold text-ink hover:bg-hover"
        >
          Sync to Cloud
        </button>
      </div>
    </div>,
    document.body
  );
}
