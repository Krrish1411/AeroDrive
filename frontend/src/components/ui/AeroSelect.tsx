import { useEffect, useRef, useState } from 'react';
import { Check, ChevronDown } from 'lucide-react';
import { useAnimatedPresence } from '../../hooks/useAnimatedPresence';
import { scrollIntoViewRespectingMotion } from '../../lib/scrollIntoViewRespectingMotion';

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
  const [openUp, setOpenUp] = useState(false);
  const [activeIdx, setActiveIdx] = useState(0);
  const rootRef = useRef<HTMLDivElement | null>(null);
  const triggerRef = useRef<HTMLButtonElement | null>(null);
  const listRef = useRef<HTMLDivElement | null>(null);
  const selected = options.find((o) => o.value === value) ?? options[0];
  const { rendered, exiting } = useAnimatedPresence(open, 100);

  const toggleOpen = () => {
    setOpen((prev) => {
      if (!prev && rootRef.current) {
        const rect = rootRef.current.getBoundingClientRect();
        setOpenUp(window.innerHeight - rect.bottom < 260 && rect.top > 260);
        const cur = options.findIndex((o) => o.value === value);
        setActiveIdx(cur >= 0 ? cur : 0);
      }
      return !prev;
    });
  };

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) setOpen(false);
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') { e.preventDefault(); setOpen(false); triggerRef.current?.focus(); }
      else if (e.key === 'ArrowDown') { e.preventDefault(); setActiveIdx((i) => Math.min(options.length - 1, i + 1)); }
      else if (e.key === 'ArrowUp') { e.preventDefault(); setActiveIdx((i) => Math.max(0, i - 1)); }
      else if (e.key === 'Home') { e.preventDefault(); setActiveIdx(0); }
      else if (e.key === 'End') { e.preventDefault(); setActiveIdx(Math.max(0, options.length - 1)); }
      else if (e.key === 'Enter' || e.key === ' ') {
        const opt = options[activeIdx];
        if (opt) { e.preventDefault(); onChange(opt.value); setOpen(false); triggerRef.current?.focus(); }
      }
    };
    const onCloseOverlays = (e: Event) => {
      if (e.defaultPrevented) return;
      e.preventDefault();
      setOpen(false);
      triggerRef.current?.focus();
    };
    window.addEventListener('mousedown', onPointerDown);
    window.addEventListener('keydown', onKeyDown);
    window.addEventListener('aerodrive:close-local-overlays', onCloseOverlays);
    return () => {
      window.removeEventListener('mousedown', onPointerDown);
      window.removeEventListener('keydown', onKeyDown);
      window.removeEventListener('aerodrive:close-local-overlays', onCloseOverlays);
    };
  }, [open, activeIdx, options, onChange]);

  useEffect(() => {
    if (!open || !listRef.current) return;
    const el = listRef.current.querySelectorAll<HTMLElement>('[role="option"]')[activeIdx];
    scrollIntoViewRespectingMotion(el, { block: 'nearest', behavior: 'auto' });
  }, [open, activeIdx]);

  return (
    <div ref={rootRef} className={`relative ${className}`}>
      <button
        ref={triggerRef}
        type="button"
        aria-label={ariaLabel}
        aria-haspopup="listbox"
        aria-expanded={open}
        onClick={toggleOpen}
        className="w-full min-h-[44px] md:min-h-[40px] px-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs text-ink flex items-center justify-between gap-2 aero-press focus:border-drive focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-drive/50"
      >
        <span className="truncate font-medium">{selected?.label}</span>
        <ChevronDown
          className={`w-4 h-4 text-ink-muted shrink-0 transition-transform duration-150 ${
            open ? 'rotate-180 text-drive' : ''
          }`}
        />
      </button>

      {rendered && (
        <div
          ref={listRef}
          role="listbox"
          className={`${exiting ? 'aero-exit pointer-events-none' : 'aero-dropdown'} absolute right-0 left-0 ${openUp ? 'bottom-full mb-1.5 origin-bottom' : 'mt-1.5 origin-top'} max-h-60 overflow-y-auto z-[var(--z-menu)] rounded-xl bg-elevated border border-[var(--border-strong)] shadow-xl p-1 space-y-0.5`}
        >
          {options.map((opt, idx) => {
            const active = opt.value === value;
            const highlighted = idx === activeIdx;
            return (
              <button
                key={opt.value}
                type="button"
                role="option"
                aria-selected={active}
                onMouseEnter={() => setActiveIdx(idx)}
                onClick={() => {
                  onChange(opt.value);
                  setOpen(false);
                  triggerRef.current?.focus();
                }}
                className={`w-full min-h-[44px] md:min-h-[36px] px-2.5 py-1.5 rounded-lg text-left text-xs flex items-center justify-between gap-2 ${
                  active
                    ? 'bg-[var(--accent-drive-soft)] text-drive font-medium'
                    : highlighted
                      ? 'bg-hover text-ink'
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
