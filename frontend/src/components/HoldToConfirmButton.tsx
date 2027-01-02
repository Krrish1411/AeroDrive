import { useEffect, useId, useRef, useState } from 'react';
import { Loader2 } from 'lucide-react';
import { useUiStore } from '../stores/useUiStore';
import { formatUserError } from '../lib/formatUserError';
import { ResponsiveSheet } from './ui/ResponsiveSheet';

interface HoldToConfirmButtonProps {
  label: string;
  ariaLabel?: string;
  holdingLabel?: string;
  confirmingLabel?: string;
  onConfirmed: () => void | Promise<void>;
  holdMs?: number;
  className?: string;
}

export function HoldToConfirmButton({
  label,
  ariaLabel,
  holdingLabel = 'Keep holding...',
  confirmingLabel = 'Deleting...',
  onConfirmed,
  holdMs = 1100,
  className = '',
}: HoldToConfirmButtonProps) {
  const hintId = useId();
  const [holding, setHolding] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const [dialogOpen, setDialogOpen] = useState(false);
  const timerRef = useRef<number | null>(null);
  const holdStartedRef = useRef(false);
  const holdStartAtRef = useRef(0);
  const holdCompletedRef = useRef(false);

  useEffect(() => () => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
  }, []);

  const runConfirmed = () => {
    setConfirming(true);
    void Promise.resolve()
      .then(() => onConfirmed())
      .catch((err) => {
        useUiStore.getState().showToast(formatUserError(err, 'Action failed. Please try again.'), { type: 'error' });
      })
      .finally(() => {
        setConfirming(false);
      });
  };

  const startHold = () => {
    if (confirming || timerRef.current !== null) return;
    holdStartedRef.current = true;
    holdStartAtRef.current = Date.now();
    holdCompletedRef.current = false;
    setHolding(true);
    timerRef.current = window.setTimeout(() => {
      timerRef.current = null;
      holdCompletedRef.current = true;
      navigator.vibrate?.(12);
      setHolding(false);
      runConfirmed();
    }, holdMs);
  };

  const cancelHold = () => {
    if (confirming) return;
    setHolding(false);
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
  };

  const handleClick = () => {
    if (confirming || holdCompletedRef.current) {
      holdCompletedRef.current = false;
      return;
    }
    if (holdStartedRef.current) {
      holdStartedRef.current = false;
      return;
    }
    setDialogOpen(true);
  };

  return (
    <>
      <button
        type="button"
        aria-label={ariaLabel ?? label}
        aria-describedby={hintId}
        disabled={confirming}
        onPointerDown={startHold}
        onPointerUp={cancelHold}
        onPointerLeave={cancelHold}
        onPointerCancel={cancelHold}
        onBlur={cancelHold}
        onClick={handleClick}
        onKeyDown={(e) => {
          if ((e.key === 'Enter' || e.key === ' ') && !e.repeat) {
            e.preventDefault();
            startHold();
          }
        }}
        onKeyUp={(e) => {
          if (e.key === 'Enter' || e.key === ' ') {
            e.preventDefault();
            const quickTap = !holdCompletedRef.current && Date.now() - holdStartAtRef.current < 250;
            cancelHold();
            if (quickTap) {
              holdStartedRef.current = false;
              setDialogOpen(true);
            }
          }
        }}
        className={`relative overflow-hidden min-h-[42px] px-4 rounded-xl bg-[var(--status-danger-soft)] border border-danger/40 text-xs font-semibold text-danger select-none ${
          confirming ? 'pointer-events-none opacity-90' : ''
        } ${className}`}
      >
        <span
          style={{
            transform: holding || confirming ? 'scaleX(1)' : 'scaleX(0)',
            transitionDuration: holding ? `${holdMs}ms` : confirming ? '0ms' : '120ms',
          }}
          className="absolute inset-0 bg-danger/35 origin-left transition-transform ease-linear pointer-events-none"
        />
        <span className="relative z-10 inline-flex items-center justify-center gap-1.5 whitespace-nowrap truncate max-w-full">
          {confirming && <Loader2 className="w-3.5 h-3.5 shrink-0 animate-spin" />}
          <span className="truncate">{confirming ? confirmingLabel : holding ? holdingLabel : label}</span>
        </span>
      </button>
      <span id={hintId} className="sr-only">
        Press and hold for {(holdMs / 1000).toFixed(1)} seconds, or activate directly to confirm in a dialog.
      </span>
      <ResponsiveSheet open={dialogOpen} onOpenChange={setDialogOpen} title={label} maxWidthClass="sm:max-w-sm">
        <div className="space-y-4">
          <p className="text-xs text-ink-2">This action cannot be undone. Confirm to continue?</p>
          <div className="flex items-center justify-end gap-2">
            <button type="button" onClick={() => setDialogOpen(false)} className="min-h-[44px] sm:min-h-[36px] px-3 rounded-lg border border-[var(--border-subtle)] bg-elevated text-xs font-medium text-ink">Cancel</button>
            <button type="button" onClick={() => { setDialogOpen(false); runConfirmed(); }} className="min-h-[44px] sm:min-h-[36px] px-3 rounded-lg bg-danger-bg text-white text-xs font-semibold">Confirm</button>
          </div>
        </div>
      </ResponsiveSheet>
    </>
  );
}
