import NumberFlow, { type Format } from '@number-flow/react';

interface AnimatedCounterProps {
  value: number;
  format?: Format;
  suffix?: string;
  className?: string;
}

const prefersReducedMotion = () =>
  typeof window !== 'undefined' &&
  Boolean(window.matchMedia?.('(prefers-reduced-motion: reduce)').matches);

export function AnimatedCounter({ value, format, suffix = '', className = '' }: AnimatedCounterProps) {
  const safeVal = Number.isFinite(value) ? value : 0;
  if (prefersReducedMotion()) {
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
