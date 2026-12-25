import { useRef, useState } from 'react';

interface HoldToConfirmButtonProps {
  label: string;
  onConfirmed: () => void;
  holdMs?: number;
  className?: string;
}

export function HoldToConfirmButton({
  label,
  onConfirmed,
  holdMs = 1100,
  className = '',
}: HoldToConfirmButtonProps) {
  const [holding, setHolding] = useState(false);
  const timerRef = useRef<number | null>(null);

  const startHold = () => {
    setHolding(true);
    timerRef.current = window.setTimeout(() => {
      setHolding(false);
      onConfirmed();
    }, holdMs);
  };

  const cancelHold = () => {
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
      className={`relative overflow-hidden min-h-[42px] px-4 rounded-xl bg-[var(--status-danger-soft)] border border-danger/40 text-xs font-semibold text-danger select-none ${className}`}
    >
      <span
        style={{
          transform: holding ? 'scaleX(1)' : 'scaleX(0)',
          transitionDuration: holding ? `${holdMs}ms` : '120ms',
        }}
        className="absolute inset-0 bg-danger/30 origin-left transition-transform ease-linear pointer-events-none"
      />
      <span className="relative z-10">{holding ? 'Keep holding...' : label}</span>
    </button>
  );
}
