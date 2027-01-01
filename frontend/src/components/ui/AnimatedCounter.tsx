import { useEffect, useState } from 'react';
import NumberFlow, { type Format } from '@number-flow/react';

interface AnimatedCounterProps {
  value: number;
  format?: Format;
  suffix?: string;
  className?: string;
}

const getReducedMotion = () =>
  typeof window !== 'undefined' &&
  Boolean(window.matchMedia?.('(prefers-reduced-motion: reduce)').matches);

export function AnimatedCounter({ value, format, suffix = '', className = '' }: AnimatedCounterProps) {
  const [reduced, setReduced] = useState(getReducedMotion);
  useEffect(() => {
    const mq = window.matchMedia?.('(prefers-reduced-motion: reduce)');
    if (!mq) return;
    const onChange = (e: MediaQueryListEvent) => setReduced(e.matches);
    mq.addEventListener('change', onChange);
    return () => mq.removeEventListener('change', onChange);
  }, []);

  const safeVal = Number.isFinite(value) ? value : 0;
  if (reduced) {
    const text = format
      ? new Intl.NumberFormat(undefined, format).format(safeVal)
      : String(safeVal);
    return (
      <span className={`tabular-nums ${className}`}>
        {text}
        {suffix}
      </span>
    );
  }
  return (
    <span className={`tabular-nums inline-flex items-baseline ${className}`}>
      <NumberFlow value={safeVal} format={format} />
      {suffix ? <span>{suffix}</span> : null}
    </span>
  );
}
