import { useEffect, useRef, useState } from 'react';
import { AlertCircle, CheckCircle2, Loader2, X } from 'lucide-react';
import { AnimatedCounter } from '../components/ui/AnimatedCounter';
import { useDriveStore } from '../stores/useDriveStore';
import { useTransferStore } from '../stores/useTransferStore';
import { useUiStore } from '../stores/useUiStore';

export function MobileTransferBanner() {
  const activeView = useUiStore((s) => s.activeView);
  const setActiveView = useUiStore((s) => s.setActiveView);
  const hasSelection = useDriveStore((s) => s.selectedIds.length > 0);
  const activeCount = useTransferStore((s) => s.activeCount);
  const latestId = useTransferStore((s) => {
    const cur = s.jobs.find((j) => j.status === 'running') ?? s.jobs.find((j) => j.status === 'queued') ?? s.jobs[0];
    return cur?.id ?? '';
  });
  const latestStatus = useTransferStore((s) => {
    const cur = s.jobs.find((j) => j.status === 'running') ?? s.jobs.find((j) => j.status === 'queued') ?? s.jobs[0];
    return cur?.status ?? '';
  });
  const latestName = useTransferStore((s) => {
    const cur = s.jobs.find((j) => j.status === 'running') ?? s.jobs.find((j) => j.status === 'queued') ?? s.jobs[0];
    return cur?.name ?? '';
  });
  const pct = useTransferStore((s) => {
    const act = s.jobs.filter((j) => j.status === 'running' || j.status === 'queued');
    const cur = act.find((j) => j.status === 'running') ?? act[0];
    if (act.length > 1) {
      const tot = act.reduce((acc, j) => acc + Math.max(0, j.bytes_total), 0);
      const done = act.reduce((acc, j) => acc + Math.max(0, j.bytes_done), 0);
      return tot > 0 ? Math.min(100, Math.round((done / tot) * 100)) : 0;
    }
    return cur && cur.bytes_total > 0 ? Math.min(100, Math.round((cur.bytes_done / cur.bytes_total) * 100)) : 0;
  });
  const [visible, setVisible] = useState(false);
  const [dismissedSig, setDismissedSig] = useState('');
  const lastSigRef = useRef('');

  const runningCount = activeCount;
  const sig = latestId ? `${latestId}:${latestStatus}:${runningCount}` : '';
  const isDone = latestStatus === 'completed' || latestStatus === 'deduped';
  const isFailed = latestStatus === 'failed';

  // Effect 1: Show banner whenever a new transfer signature arrives.
  useEffect(() => {
    if (!sig || sig === lastSigRef.current) return;
    lastSigRef.current = sig;
    if (activeView === 'transfers' || sig === dismissedSig) return;
    setVisible(true);
  }, [activeView, dismissedSig, sig]);

  // Effect 2: Dedicated auto-hide timer keyed strictly on primitive status values.
  useEffect(() => {
    if (!visible || !sig || runningCount > 0) return;
    const delay = isFailed ? 4500 : 1800;
    const id = window.setTimeout(() => {
      setVisible(false);
      setDismissedSig(sig);
    }, delay);
    return () => window.clearTimeout(id);
  }, [visible, sig, runningCount, isFailed]);

  if (!visible || !latestId || activeView === 'transfers' || sig === dismissedSig) return null;

  const label = activeCount > 1 ? `Uploading ${activeCount} files · ${latestName}` : latestName;

  return (
    <div className={`md:hidden fixed ${hasSelection ? 'bottom-[calc(8.75rem+env(safe-area-inset-bottom,0px))]' : 'bottom-[calc(4.5rem+env(safe-area-inset-bottom,0px))]'} left-3 right-20 z-30 flex items-center gap-2 px-3 py-2 rounded-2xl bg-surface/95 border border-[var(--accent-drive-border)] shadow-xl aero-enter motion-reduce:transition-none`}>
      {isFailed ? (
        <AlertCircle className="w-4 h-4 text-danger shrink-0" />
      ) : isDone ? (
        <CheckCircle2 className="w-4 h-4 text-vault shrink-0" />
      ) : (
        <Loader2 className="w-4 h-4 text-drive animate-spin shrink-0" />
      )}
      <div className="min-w-0 flex-1">
        <p className="text-xs font-medium text-ink truncate">{label}</p>
        <p className="text-[10px] font-mono text-ink-2">
          {isFailed ? 'Failed' : isDone ? 'Completed' : <AnimatedCounter value={pct} suffix="%" />}
        </p>
      </div>
      <button
        type="button"
        onClick={() => {
          setVisible(false);
          setActiveView('transfers');
        }}
        className="shrink-0 min-h-[44px] px-3 rounded-lg bg-drive/15 text-drive text-[11px] font-semibold"
      >
        View
      </button>
      <button
        type="button"
        aria-label="Dismiss"
        onClick={() => {
          setDismissedSig(sig);
          setVisible(false);
        }}
        className="shrink-0 min-h-[44px] min-w-[44px] rounded-lg hover:bg-hover inline-flex items-center justify-center text-ink-2"
      >
        <X className="w-3.5 h-3.5" />
      </button>
    </div>
  );
}
