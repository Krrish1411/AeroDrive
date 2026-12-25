import { useEffect, useRef, useState } from 'react';
import { AlertCircle, CheckCircle2, Loader2, X } from 'lucide-react';
import { useTransferStore } from '../stores/useTransferStore';
import { useUiStore } from '../stores/useUiStore';

export function MobileTransferBanner() {
  const activeView = useUiStore((s) => s.activeView);
  const setActiveView = useUiStore((s) => s.setActiveView);
  const jobs = useTransferStore((s) => s.jobs);
  const [visible, setVisible] = useState(false);
  const [dismissedSig, setDismissedSig] = useState('');
  const lastSigRef = useRef('');
  const timerRef = useRef<number | null>(null);

  const running = jobs.filter((j) => j.status === 'running');
  const latest = running[0] ?? jobs[0];
  const sig = latest ? `${latest.id}:${latest.status}:${running.length}` : '';
  const isDone = latest?.status === 'completed' || latest?.status === 'deduped';
  const isFailed = latest?.status === 'failed';

  useEffect(() => {
    if (!latest || !sig || sig === lastSigRef.current) return;
    lastSigRef.current = sig;
    if (activeView === 'transfers' || sig === dismissedSig) return;
    setVisible(true);
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
    if (running.length === 0) {
      const delay = isFailed ? 5000 : 1800;
      timerRef.current = window.setTimeout(() => {
        setVisible(false);
        timerRef.current = null;
      }, delay);
    }
    return () => {
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current);
        timerRef.current = null;
      }
    };
  }, [activeView, dismissedSig, isFailed, latest, running.length, sig]);

  if (!visible || !latest || activeView === 'transfers' || sig === dismissedSig) return null;

  const pct =
    latest.bytes_total > 0
      ? Math.min(100, Math.round((latest.bytes_done / latest.bytes_total) * 100))
      : 0;
  const label =
    running.length > 1
      ? `${running.length} transfers active`
      : latest.name;

  return (
    <div className="md:hidden fixed bottom-[calc(4.5rem+env(safe-area-inset-bottom))] left-3 right-20 z-30 flex items-center gap-2 px-3 py-2 rounded-2xl bg-surface/95 border border-[var(--accent-drive-border)] backdrop-blur-md shadow-xl aero-enter motion-reduce:transition-none">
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
          {isFailed ? 'Failed' : isDone ? 'Completed' : `${pct}%`}
        </p>
      </div>
      <button
        type="button"
        onClick={() => {
          setVisible(false);
          setActiveView('transfers');
        }}
        className="shrink-0 min-h-[30px] px-2.5 rounded-lg bg-drive/15 text-drive text-[11px] font-semibold"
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
        className="shrink-0 min-h-[28px] min-w-[28px] rounded-lg hover:bg-hover inline-flex items-center justify-center text-ink-2"
      >
        <X className="w-3.5 h-3.5" />
      </button>
    </div>
  );
}
