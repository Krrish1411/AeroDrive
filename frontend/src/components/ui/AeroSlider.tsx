import { useId } from 'react';

interface AeroSliderProps {
  label: string;
  value: number;
  min: number;
  max: number;
  step?: number;
  unit?: string;
  hint?: string;
  formatValue?: (v: number) => string;
  onChange: (value: number) => void;
}

export function AeroSlider({
  label,
  value,
  min,
  max,
  step = 1,
  unit = '',
  hint,
  formatValue,
  onChange,
}: AeroSliderProps) {
  const id = useId();
  const pct = max > min ? Math.min(100, Math.max(0, ((value - min) / (max - min)) * 100)) : 0;
  const display = formatValue ? formatValue(value) : `${value}${unit ? ` ${unit}` : ''}`;

  return (
    <div className="space-y-1.5">
      <div className="flex items-center justify-between gap-2 text-xs">
        <label htmlFor={id} className="text-ink font-medium">{label}</label>
        <span className="px-2 py-0.5 rounded-md bg-elevated border border-[var(--border-subtle)] font-mono text-[11px] tabular-nums text-drive">
          {display}
        </span>
      </div>

      <input
        id={id}
        type="range"
        min={min}
        max={max}
        step={step}
        value={value}
        onChange={(e) => onChange(Number(e.target.value))}
        style={{
          background: `linear-gradient(to right, var(--accent-drive) 0%, var(--accent-drive) ${pct}%, var(--bg-surface-hover) ${pct}%, var(--bg-surface-hover) 100%)`,
          backgroundSize: '100% 8px',
          backgroundRepeat: 'no-repeat',
          backgroundPosition: 'center',
        }}
        className="w-full min-h-[44px] py-4 bg-transparent rounded-full appearance-none cursor-pointer accent-[var(--accent-drive)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-drive focus-visible:ring-offset-2 focus-visible:ring-offset-surface"
      />

      <div className="flex items-center justify-between text-xs font-mono text-ink-muted tabular-nums">
        <span>{min}{unit ? ` ${unit}` : ''}</span>
        {hint && <span className="font-sans text-ink-2 truncate px-2">{hint}</span>}
        <span>{max}{unit ? ` ${unit}` : ''}</span>
      </div>
    </div>
  );
}
