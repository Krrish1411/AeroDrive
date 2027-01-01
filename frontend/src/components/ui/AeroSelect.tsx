import { useEffect, useRef, useState } from 'react';
import { Check, ChevronDown } from 'lucide-react';

export interface AeroSelectOption<T extends string> {
  value: T;
  label: string;
  description?: string;
}

interface AeroSelectProps<T extends string> {
  value: T;
  options: AeroSelectOption<T>[];
  onChange: (value: T) => void;
  ariaLabel?: string;
  className?: string;
}

export function AeroSelect<T extends string>({
  value,
  options,
  onChange,
  ariaLabel,
  className = '',
}: AeroSelectProps<T>) {
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement | null>(null);
  const selected = options.find((o) => o.value === value) ?? options[0];

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false);
    };
    window.addEventListener('mousedown', onPointerDown);
    window.addEventListener('keydown', onKeyDown);
    return () => {
      window.removeEventListener('mousedown', onPointerDown);
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [open]);

  return (
    <div ref={rootRef} className={`relative ${className}`}>
      <button
        type="button"
        aria-label={ariaLabel}
        aria-haspopup="listbox"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className="w-full min-h-[44px] md:min-h-[40px] px-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs text-ink flex items-center justify-between gap-2 aero-press focus:outline-none focus:border-drive"
      >
        <span className="truncate font-medium">{selected?.label}</span>
        <ChevronDown
          className={`w-4 h-4 text-ink-muted shrink-0 transition-transform duration-150 ${
            open ? 'rotate-180 text-drive' : ''
          }`}
        />
      </button>

      {open && (
        <div
          role="listbox"
          className="aero-dropdown absolute right-0 left-0 mt-1.5 z-[70] rounded-xl bg-elevated border border-[var(--border-strong)] shadow-xl p-1 space-y-0.5"
        >
          {options.map((opt) => {
            const active = opt.value === value;
            return (
              <button
                key={opt.value}
                type="button"
                role="option"
                aria-selected={active}
                onClick={() => {
                  onChange(opt.value);
                  setOpen(false);
                }}
                className={`w-full min-h-[44px] md:min-h-[36px] px-2.5 py-1.5 rounded-lg text-left text-xs flex items-center justify-between gap-2 ${
                  active
                    ? 'bg-[var(--accent-drive-soft)] text-drive font-medium'
                    : 'text-ink hover:bg-hover'
                }`}
              >
                <span className="min-w-0">
                  <span className="block truncate">{opt.label}</span>
                  {opt.description && (
                    <span className="block text-[10px] text-ink-muted truncate">{opt.description}</span>
                  )}
                </span>
                {active && <Check className="w-3.5 h-3.5 shrink-0 text-drive" />}
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}
