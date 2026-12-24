import { useEffect, useRef, useState } from 'react';
import { AlertCircle, CheckCircle2, Loader2 } from 'lucide-react';
import { useTransferStore } from '../stores/useTransferStore';
import { useUiStore } from '../stores/useUiStore';

export function MobileTransferBanner() {
  const activeView = useUiStore((s) => s.activeView);
  const setActiveView = useUiStore((s) => s.setActiveView);
  const jobs = useTransferStore((s) => s.jobs);
  const [visible, setVisible] = useState(false);
  const lastSigRef = useRef('');
  const timerRef = useRef<number | null>(null);

  const running = jobs.filter((j) => j.status === 'running');
  const latest = running[0] ?? jobs[0];
  const sig = latest ? `${latest.id}:${latest.status}:${running.length}` : '';

  useEffect(() => {
    if (!latest || !sig || sig === lastSigRef.current) return;
    lastSigRef.current = sig;
    if (activeView === 'transfers') return;
    setVisible(true);
    if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    timerRef.current = window.setTimeout(() => setVisible(false), 3000);
    return () => {
      if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    };
  }, [activeView, latest, sig]);

  if (!visible || !latest || activeView === 'transfers') return null;

  const pct =
    latest.bytes_total > 0
      ? Math.min(100, Math.round((latest.bytes_done / latest.bytes_total) * 100))
      : 0;
  const isDone = latest.status === 'completed' || latest.status === 'deduped';
  const isFailed = latest.status === 'failed';
  const label =
    running.length > 1
      ? `${running.length} transfers active`
      : latest.name;

  return (
    <div className="md:hidden fixed bottom-[68px] left-3 right-3 z-30 flex items-center gap-2.5 px-3.5 py-2.5 rounded-2xl bg-surface/95 border border-[var(--accent-drive-border)] backdrop-blur-md shadow-xl aero-enter motion-reduce:transition-none">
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
    </div>
  );
}
