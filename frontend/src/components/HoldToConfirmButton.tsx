import { useEffect, useRef, useState } from 'react';
import { Loader2 } from 'lucide-react';
import { useUiStore } from '../stores/useUiStore';
import { formatUserError } from '../lib/formatUserError';

interface HoldToConfirmButtonProps {
  label: string;
  holdingLabel?: string;
  confirmingLabel?: string;
  onConfirmed: () => void | Promise<void>;
  holdMs?: number;
  className?: string;
}

export function HoldToConfirmButton({
  label,
  holdingLabel = 'Keep holding...',
  confirmingLabel = 'Deleting...',
  onConfirmed,
  holdMs = 1100,
  className = '',
}: HoldToConfirmButtonProps) {
  const [holding, setHolding] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const timerRef = useRef<number | null>(null);

  useEffect(() => () => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
  }, []);

  const startHold = () => {
    if (confirming) return;
    setHolding(true);
    timerRef.current = window.setTimeout(() => {
      timerRef.current = null;
      navigator.vibrate?.(12);
      setHolding(false);
      setConfirming(true);
      void Promise.resolve()
        .then(() => onConfirmed())
        .catch((err) => {
          useUiStore.getState().showToast(formatUserError(err, 'Action failed. Please try again.'), { type: 'error' });
        })
        .finally(() => {
          setConfirming(false);
        });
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

  return (
    <button
      type="button"
      aria-label={label}
      disabled={confirming}
      onPointerDown={startHold}
      onPointerUp={cancelHold}
      onPointerLeave={cancelHold}
      onPointerCancel={cancelHold}
      onBlur={cancelHold}
      onKeyDown={(e) => {
        if ((e.key === 'Enter' || e.key === ' ') && !e.repeat) {
          e.preventDefault();
          startHold();
        }
      }}
      onKeyUp={(e) => {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault();
          cancelHold();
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
        className="absolute inset-0 bg-danger/35 origin-left transition-transform ease-linear motion-reduce:transition-none pointer-events-none"
      />
      <span className="relative z-10 inline-flex items-center justify-center gap-1.5 whitespace-nowrap truncate max-w-full">
        {confirming && <Loader2 className="w-3.5 h-3.5 shrink-0 animate-spin" />}
        <span className="truncate">{confirming ? confirmingLabel : holding ? holdingLabel : label}</span>
      </span>
    </button>
  );
}
