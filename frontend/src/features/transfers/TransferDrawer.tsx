import { useCallback, useEffect, useRef, useState } from 'react';
import { useAnimatedPresence } from '../../hooks/useAnimatedPresence';
import { ChevronDown, ChevronUp, Trash2, X } from 'lucide-react';
import { AnimatedCounter } from '../../components/ui/AnimatedCounter';
import { apiRequest, formatBytes } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';
import { cancelNativeDownload, cancelNativeUpload } from '../../lib/download';
import { abortDesktopBatchDownload, activeBatchChildIds } from '../../lib/downloadBatch';
import { wasUploadLocallyAborted } from '../../lib/uploadRunner';
import { useTransferStore } from '../../stores/useTransferStore';
import { useUiStore } from '../../stores/useUiStore';
import { TransferJobList } from './TransferJobList';
import type { TransferRowAction } from './TransferRow';

interface TransferDrawerProps {
  compact?: boolean;
  panel?: boolean;
}

export function TransferDrawer({ compact, panel }: TransferDrawerProps) {
  const jobCount = useTransferStore((s) => s.jobs.length);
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

  const actionSeqRef = useRef(new Map<string, number>());

  const handleAction = useCallback((id: string, action: TransferRowAction) => {
    const seq = (actionSeqRef.current.get(id) ?? 0) + 1;
    actionSeqRef.current.set(id, seq);
    const job = useTransferStore.getState().jobs.find((j) => j.id === id);
    const prevStatus = job?.status;
    if (action === 'pause') {
      updateJobStatus(id, 'paused');
      void apiRequest(`/api/v1/transfers/${encodeURIComponent(id)}/pause`, { method: 'POST' }).catch((err) => {
        if (prevStatus && actionSeqRef.current.get(id) === seq) updateJobStatus(id, prevStatus);
        useUiStore.getState().showToast(formatUserError(err, 'Failed to pause transfer'));
      });
      return;
    }
    if (action === 'resume' || action === 'retry') {
      updateJobStatus(id, action === 'retry' ? 'queued' : 'running');
      void apiRequest(`/api/v1/transfers/${encodeURIComponent(id)}/resume`, { method: 'POST' }).catch((err) => {
        if (prevStatus && actionSeqRef.current.get(id) === seq) updateJobStatus(id, prevStatus);
        useUiStore.getState().showToast(formatUserError(err, action === 'retry' ? 'Failed to retry transfer' : 'Failed to resume transfer'));
      });
      return;
    }
    const locallyAborted = wasUploadLocallyAborted(id);
    updateJobStatus(id, 'cancelled');
    void apiRequest(`/api/v1/transfers/${encodeURIComponent(id)}/cancel`, { method: 'POST' }).catch((err) => {
      if (prevStatus && !locallyAborted && actionSeqRef.current.get(id) === seq) {
        updateJobStatus(id, prevStatus, undefined, true);
      }
      useUiStore.getState().showToast(formatUserError(err, 'Failed to cancel transfer'));
    });
    if (job?.direction === 'download') {
      abortDesktopBatchDownload(id);
      void cancelNativeDownload(activeBatchChildIds.get(id) ?? id);
    } else if (job?.direction === 'upload' && id.startsWith('saf-')) {
      void cancelNativeUpload(id);
    }
  }, [updateJobStatus]);

  const activeCount = useTransferStore((s) => s.activeCount);
  const activeDlCount = useTransferStore((s) => s.activeDlCount);
  const activeUpCount = useTransferStore((s) => s.activeUpCount);
  const pausedCount = useTransferStore((s) => s.activeOrPausedCount - s.activeCount);
  const hasClearable = useTransferStore((s) => s.jobs.length > s.activeOrPausedCount);
  const hasFailed = useTransferStore((s) => s.hasFailed);
  const [autoHidden, setAutoHidden] = useState(false);
  const [dismissed, setDismissed] = useState(false);
  const [pauseToggleBusy, setPauseToggleBusy] = useState(false);
  const [showAllTerminal, setShowAllTerminal] = useState(false);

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
    if (activeCount > 0 || transferWidgetOpen) setDismissed(false);
  }, [activeCount, transferWidgetOpen]);

  useEffect(() => {
    if (activeCount > 0 || pausedCount > 0) { setAutoHidden(false); return; }
    if (!compact && jobCount > 0 && !hasFailed) {
      const id = window.setTimeout(() => { setAutoHidden(true); setTransferWidgetOpen(false); }, 2500);
      return () => window.clearTimeout(id);
    }
  }, [activeCount, pausedCount, compact, hasFailed, jobCount, setTransferWidgetOpen]);

  const isFullHeight = Boolean(compact || panel);
  const hidden = (!compact && !panel && (activeView === 'transfers' || dismissed || (jobCount === 0 && !transferWidgetOpen) || (autoHidden && !transferWidgetOpen)));
  const activeLabel = activeDlCount > 0 && activeUpCount === 0 ? 'Downloading' : activeUpCount > 0 && activeDlCount === 0 ? 'Uploading' : 'Syncing';
  const { rendered, exiting } = useAnimatedPresence(!hidden);
  if (!rendered) return null;
  const listExpanded = isFullHeight || !transferWidgetMinimized;

  return (
    <section
      aria-label="Transfers"
      className={
        panel
          ? 'hidden md:flex flex-col w-[360px] shrink-0 border-l border-[var(--border-subtle)] bg-surface h-full'
          : compact
            ? 'flex flex-col bg-surface w-full h-full'
            : `hidden md:flex flex-col fixed bottom-4 left-4 z-[var(--z-fab)] w-[356px] max-w-[calc(100vw-2rem)] rounded-2xl bg-surface/95 backdrop-blur-md border border-[var(--border-strong)] shadow-2xl overflow-hidden ${exiting ? 'aero-exit pointer-events-none' : 'aero-enter'}`
      }
    >
      <div className={compact ? 'p-4 border-b border-[var(--border-subtle)] space-y-2.5' : 'px-3.5 py-2.5 bg-elevated/90 border-b border-[var(--border-subtle)]'}>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 className="text-sm font-semibold text-ink truncate">
            {compact ? (
              'Live Transfers'
            ) : activeCount > 0 ? (
              <>
                {activeLabel} <AnimatedCounter value={activeCount} />
              </>
            ) : (
              <>
                <AnimatedCounter value={jobCount} /> transfers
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
                    className="min-h-[44px] min-w-[44px] sm:min-h-[32px] sm:min-w-[32px] inline-flex items-center justify-center rounded-lg hover:bg-hover text-ink-2"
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
                  className="min-h-[44px] min-w-[44px] sm:min-h-[32px] sm:min-w-[32px] inline-flex items-center justify-center rounded-lg hover:bg-hover text-ink-2"
                >
                  <X className="w-4 h-4" />
                </button>
              </>
            )}
          </div>
          {compact && (
            floodWaitSec > 0 ? (
              <span role="status" aria-live="polite" className="text-[11px] font-mono px-2 py-0.5 rounded-full bg-warn/15 text-warn tabular-nums whitespace-nowrap shrink-0">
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
              <span role="status" aria-live="polite" className="text-[11px] font-mono px-2 py-0.5 rounded-full bg-warn/15 text-warn tabular-nums whitespace-nowrap shrink-0">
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
              {jobCount} jobs
            </span>
          </div>
        )}
      </div>

      <div className={isFullHeight ? 'flex-1 flex flex-col min-h-0' : 'aero-transfer-collapse'} data-minimized={!isFullHeight && transferWidgetMinimized ? 'true' : 'false'}>
        <div className={isFullHeight ? 'flex-1 flex flex-col min-h-0' : 'overflow-hidden'}>
          <div className={isFullHeight ? 'flex-1 overflow-y-auto p-3 space-y-2.5 pb-20 md:pb-3' : 'max-h-[280px] overflow-y-auto p-2.5 space-y-2'}>
            {listExpanded && (
              <TransferJobList
                showAllTerminal={showAllTerminal}
                onToggleShowAll={() => setShowAllTerminal((v) => !v)}
                onAction={handleAction}
              />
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
              disabled={!hasClearable}
              onClick={clearCompleted}
              className="min-h-[44px] md:min-h-[36px] px-3.5 rounded-lg bg-elevated hover:bg-hover disabled:opacity-50 text-xs font-medium text-ink-2 inline-flex items-center justify-center gap-1"
            >
              <Trash2 className="w-3 h-3" /> Clear Done
            </button>
          </div>
        </div>
      </div>
    </section>
  );
}
