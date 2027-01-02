import { useCallback, useEffect, useMemo, useState } from 'react';
import { ChevronDown, ChevronUp, Trash2, X } from 'lucide-react';
import { AnimatedCounter } from '../../components/ui/AnimatedCounter';
import { apiRequest, formatBytes } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';
import { cancelNativeDownload } from '../../lib/download';
import { activeBatchChildIds } from '../../lib/downloadBatch';
import { wasUploadLocallyAborted } from '../../lib/uploadRunner';
import { useTransferStore } from '../../stores/useTransferStore';
import { useUiStore } from '../../stores/useUiStore';
import { TransferRow } from './TransferRow';

interface TransferDrawerProps {
  compact?: boolean;
  panel?: boolean;
}

const statusRank = (s: string): number => {
  if (s === 'running') return 0;
  if (s === 'paused') return 1;
  if (s === 'queued') return 2;
  if (s === 'failed') return 3;
  return 4;
};

export function TransferDrawer({ compact, panel }: TransferDrawerProps) {
  const jobs = useTransferStore((s) => s.jobs);
  const totalSpeedBps = useTransferStore((s) => s.totalSpeedBps);
  const activeBotCount = useTransferStore((s) => s.activeBotCount);
  const floodWaitSec = useTransferStore((s) => s.floodWaitSec);
  const queuePaused = useTransferStore((s) => s.queuePaused);
  const setQueuePaused = useTransferStore((s) => s.setQueuePaused);
  const updateJobStatus = useTransferStore((s) => s.updateJobStatus);
  const clearCompleted = useTransferStore((s) => s.clearCompleted);
  const activeView = useUiStore((s) => s.activeView);
  const transferWidgetOpen = useUiStore((s) => s.transferWidgetOpen);
  const transferWidgetMinimized = useUiStore((s) => s.transferWidgetMinimized);
  const setTransferWidgetOpen = useUiStore((s) => s.setTransferWidgetOpen);
  const setTransferWidgetMinimized = useUiStore((s) => s.setTransferWidgetMinimized);
  const setTransfersPanelOpen = useUiStore((s) => s.setTransfersPanelOpen);

  const handleAction = useCallback((id: string, action: 'pause' | 'resume' | 'cancel') => {
    const job = useTransferStore.getState().jobs.find((j) => j.id === id);
    const prevStatus = job?.status;
    if (action === 'pause') {
      updateJobStatus(id, 'paused');
      void apiRequest(`/api/v1/transfers/${encodeURIComponent(id)}/pause`, { method: 'POST' }).catch((err) => {
        if (prevStatus) updateJobStatus(id, prevStatus);
        useUiStore.getState().showToast(formatUserError(err, 'Failed to pause transfer'));
      });
      return;
    }
    if (action === 'resume') {
      updateJobStatus(id, 'running');
      void apiRequest(`/api/v1/transfers/${encodeURIComponent(id)}/resume`, { method: 'POST' }).catch((err) => {
        if (prevStatus) updateJobStatus(id, prevStatus);
        useUiStore.getState().showToast(formatUserError(err, 'Failed to resume transfer'));
      });
      return;
    }
    const locallyAborted = wasUploadLocallyAborted(id);
    updateJobStatus(id, 'cancelled');
    void apiRequest(`/api/v1/transfers/${encodeURIComponent(id)}/cancel`, { method: 'POST' }).catch((err) => {
      if (prevStatus && !locallyAborted) updateJobStatus(id, prevStatus, undefined, true);
      useUiStore.getState().showToast(formatUserError(err, 'Failed to cancel transfer'));
    });
    if (job?.direction === 'download') {
      void cancelNativeDownload(activeBatchChildIds.get(id) ?? id);
    }
  }, [updateJobStatus]);

  const activeJobs = jobs.filter((j) => j.status === 'running' || j.status === 'queued');
  const activeCount = activeJobs.length;
  const activeDlCount = activeJobs.filter((j) => j.direction === 'download').length;
  const activeUpCount = activeJobs.filter((j) => j.direction === 'upload').length;
  const activeLabel =
    activeDlCount > 0 && activeUpCount === 0
      ? 'Downloading'
      : activeUpCount > 0 && activeDlCount === 0
        ? 'Uploading'
        : 'Syncing';
  const pausedCount = jobs.filter((j) => j.status === 'paused').length;
  const hasFailed = jobs.some((j) => j.status === 'failed');
  const sortedJobs = useMemo(
    () =>
      [...jobs].sort((a, b) => {
        const ra = statusRank(a.status);
        const rb = statusRank(b.status);
        if (ra !== rb) return ra - rb;
        return (b.updated_at ?? 0) - (a.updated_at ?? 0);
      }),
    [jobs]
  );
  const [autoHidden, setAutoHidden] = useState(false);
  const [dismissed, setDismissed] = useState(false);
  const [pauseToggleBusy, setPauseToggleBusy] = useState(false);

  useEffect(() => {
    const syncPaused = () => {
      void apiRequest<{ paused?: boolean }>('/api/v1/transfers/status')
        .then((res) => { if (typeof res.paused === 'boolean') setQueuePaused(res.paused); })
        .catch(() => undefined);
    };
    syncPaused();
    window.addEventListener('focus', syncPaused);
    return () => window.removeEventListener('focus', syncPaused);
  }, [setQueuePaused]);

  useEffect(() => {
    if (activeCount > 0 || transferWidgetOpen) {
      setDismissed(false);
    }
  }, [activeCount, transferWidgetOpen]);

  useEffect(() => {
    if (activeCount > 0 || pausedCount > 0) {
      setAutoHidden(false);
      return;
    }
    if (!compact && jobs.length > 0 && !hasFailed) {
      const id = window.setTimeout(() => {
        setAutoHidden(true);
        setTransferWidgetOpen(false);
      }, 2500);
      return () => window.clearTimeout(id);
    }
  }, [activeCount, pausedCount, compact, hasFailed, jobs.length, setTransferWidgetOpen]);

  const isFullHeight = Boolean(compact || panel);
  if (!compact && !panel && activeView === 'transfers') {
    return null;
  }
  if (!compact && !panel && (dismissed || (jobs.length === 0 && !transferWidgetOpen) || (autoHidden && !transferWidgetOpen))) {
    return null;
  }

  return (
    <section
      className={
        panel
          ? 'hidden md:flex flex-col w-[360px] shrink-0 border-l border-[var(--border-subtle)] bg-surface h-full'
          : compact
            ? 'flex flex-col bg-surface w-full h-full'
            : 'hidden md:flex flex-col fixed bottom-4 left-4 z-40 w-[356px] max-w-[calc(100vw-2rem)] rounded-2xl bg-surface/95 backdrop-blur-md border border-[var(--border-strong)] shadow-2xl overflow-hidden aero-enter'
      }
    >
      <div className={compact ? 'p-4 border-b border-[var(--border-subtle)] space-y-2.5' : 'px-3.5 py-2.5 bg-elevated/90 border-b border-[var(--border-subtle)]'}>
        <div className="flex items-center justify-between gap-2">
          <h2 className="text-sm font-semibold text-ink truncate">
            {compact ? (
              'Live Transfers'
            ) : activeCount > 0 ? (
              <>
                {activeLabel} <AnimatedCounter value={activeCount} />
              </>
            ) : (
              <>
                <AnimatedCounter value={jobs.length} /> transfers
              </>
            )}
          </h2>
          <div className="flex items-center gap-1.5 shrink-0">
            {!compact && (
              <>
                <span className="text-[11px] font-mono text-drive tabular-nums">
                  {formatBytes(totalSpeedBps)}/s
                </span>
                {!panel && (
                  <button
                    type="button"
                    aria-label={transferWidgetMinimized ? 'Expand transfers' : 'Minimize transfers'}
                    onClick={() => setTransferWidgetMinimized(!transferWidgetMinimized)}
                    className="p-1 rounded-lg hover:bg-hover text-ink-2"
                  >
                    {transferWidgetMinimized ? <ChevronUp className="w-4 h-4" /> : <ChevronDown className="w-4 h-4" />}
                  </button>
                )}
                <button
                  type="button"
                  aria-label="Close transfers"
                  onClick={() => {
                    if (panel) {
                      setTransfersPanelOpen(false);
                    } else {
                      setDismissed(true);
                      setTransferWidgetOpen(false);
                      if (activeCount === 0 && pausedCount === 0) clearCompleted();
                    }
                  }}
                  className="p-1 rounded-lg hover:bg-hover text-ink-2"
                >
                  <X className="w-4 h-4" />
                </button>
              </>
            )}
          </div>
          {compact && (
            floodWaitSec > 0 ? (
              <span className="text-[11px] font-mono px-2 py-0.5 rounded-full bg-warn/15 text-warn tabular-nums">
                Rate limited — resuming in {floodWaitSec}s
              </span>
            ) : activeBotCount > 0 ? (
              <span className="text-[11px] font-mono px-2 py-0.5 rounded-full bg-[var(--accent-vault-soft)] text-vault">
                Bot Pool: {activeBotCount} Active
              </span>
            ) : (
              <span className="text-[11px] font-mono px-2 py-0.5 rounded-full bg-elevated text-ink-2">
                Single User
              </span>
            )
          )}
        </div>
        {panel && (
          <div className="mt-1.5 flex items-center justify-between gap-2">
            {floodWaitSec > 0 ? (
              <span className="text-[11px] font-mono px-2 py-0.5 rounded-full bg-warn/15 text-warn tabular-nums">
                Rate limited — resuming in {floodWaitSec}s
              </span>
            ) : activeBotCount > 0 ? (
              <span className="text-[11px] font-mono px-2 py-0.5 rounded-full bg-[var(--accent-vault-soft)] text-vault">
                Bot Pool: {activeBotCount} Active
              </span>
            ) : (
              <span className="text-[11px] font-mono px-2 py-0.5 rounded-full bg-elevated text-ink-2">
                Single User
              </span>
            )}
          </div>
        )}

        {compact && (
          <div className="flex items-baseline justify-between">
            <p className="text-[clamp(1.5rem,4vw,2rem)] font-semibold leading-none text-drive tabular-nums font-mono">
              {formatBytes(totalSpeedBps)}/s
            </p>
            <span className="text-[11px] font-mono text-ink-muted tabular-nums">
              {jobs.length} jobs
            </span>
          </div>
        )}
      </div>

      <div className={isFullHeight ? 'flex-1 flex flex-col min-h-0' : 'aero-transfer-collapse'} data-minimized={!isFullHeight && transferWidgetMinimized ? 'true' : 'false'}>
        <div className={isFullHeight ? 'flex-1 flex flex-col min-h-0' : 'overflow-hidden'}>
          <div className={isFullHeight ? 'flex-1 overflow-y-auto p-3 space-y-2.5 pb-20 md:pb-3' : 'max-h-[280px] overflow-y-auto p-2.5 space-y-2'}>
            {jobs.length === 0 ? (
              <div className="py-10 text-center text-xs text-ink-muted">
                No active transfers — uploads stream directly through RAM with zero SSD temp files.
              </div>
            ) : (
              sortedJobs.map((job) => <TransferRow key={job.id} job={job} onAction={handleAction} />)
            )}
          </div>

          <div className={`p-2.5 border-t border-[var(--border-subtle)] flex items-center justify-end gap-2 ${
            isFullHeight ? 'pb-[calc(4.75rem+env(safe-area-inset-bottom,0px))] md:pb-2.5' : ''
          }`}>
            <button
              type="button"
              disabled={pauseToggleBusy}
              onClick={() => {
                if (pauseToggleBusy) return;
                const nextPaused = !queuePaused;
                setPauseToggleBusy(true);
                setQueuePaused(nextPaused);
                void apiRequest(nextPaused ? '/api/v1/transfers/pause-all' : '/api/v1/transfers/resume-all', { method: 'POST' }).catch((err) => {
                  setQueuePaused(!nextPaused);
                  useUiStore.getState().showToast(formatUserError(err, 'Could not update transfer queue'));
                }).finally(() => setPauseToggleBusy(false));
              }}
              className="min-h-[44px] md:min-h-[36px] px-3.5 rounded-lg bg-elevated hover:bg-hover disabled:opacity-60 text-xs font-medium text-ink-2 inline-flex items-center justify-center gap-1"
            >
              {queuePaused ? 'Resume Queue' : 'Pause Queue'}
            </button>
            <button
              type="button"
              onClick={clearCompleted}
              className="min-h-[44px] md:min-h-[36px] px-3.5 rounded-lg bg-elevated hover:bg-hover text-xs font-medium text-ink-2 inline-flex items-center justify-center gap-1"
            >
              <Trash2 className="w-3 h-3" /> Clear
            </button>
          </div>
        </div>
      </div>
    </section>
  );
}
