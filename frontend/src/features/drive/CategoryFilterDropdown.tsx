import { useEffect, useRef, useState } from 'react';
import { Archive, Check, ChevronDown, FileText, Film, Image, Layers, MoreHorizontal, Music, SlidersHorizontal } from 'lucide-react';
import { useDriveStore } from '../../stores/useDriveStore';
import type { FileCategory } from '../../lib/types';

const FILTER_OPTIONS: { id: FileCategory; label: string; shortLabel: string; Icon: typeof Layers }[] = [
  { id: 'all', label: 'All Files', shortLabel: 'All', Icon: Layers },
  { id: 'photo', label: 'Photos', shortLabel: 'Photos', Icon: Image },
  { id: 'video', label: 'Videos', shortLabel: 'Videos', Icon: Film },
  { id: 'doc', label: 'Documents', shortLabel: 'Docs', Icon: FileText },
  { id: 'audio', label: 'Audio', shortLabel: 'Audio', Icon: Music },
  { id: 'archive', label: 'Archives', shortLabel: 'Archives', Icon: Archive },
  { id: 'other', label: 'Others', shortLabel: 'Others', Icon: MoreHorizontal },
];

export function CategoryFilterDropdown() {
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement | null>(null);
  const triggerRef = useRef<HTMLButtonElement | null>(null);
  const menuRef = useRef<HTMLDivElement | null>(null);
  const category = useDriveStore((s) => s.category);
  const setCategory = useDriveStore((s) => s.setCategory);
  const fetchNodes = useDriveStore((s) => s.fetchNodes);

  const active = FILTER_OPTIONS.find((o) => o.id === category) ?? FILTER_OPTIONS[0];
  const isFiltered = category !== 'all';

  useEffect(() => {
    if (!open) return;
    const raf = window.requestAnimationFrame(() => {
      const items = menuRef.current?.querySelectorAll<HTMLButtonElement>('[role="menuitem"]');
      if (!items?.length) return;
      const selectedIdx = FILTER_OPTIONS.findIndex((o) => o.id === category);
      items[selectedIdx >= 0 ? selectedIdx : 0]?.focus();
    });
    const onPointer = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOpen(false);
        triggerRef.current?.focus();
        return;
      }
      const items = Array.from(menuRef.current?.querySelectorAll<HTMLButtonElement>('[role="menuitem"]') ?? []);
      if (!items.length) return;
      const idx = items.indexOf(document.activeElement as HTMLButtonElement);
      if (e.key === 'ArrowDown') { e.preventDefault(); items[(idx + 1) % items.length]?.focus(); }
      else if (e.key === 'ArrowUp') { e.preventDefault(); items[(idx - 1 + items.length) % items.length]?.focus(); }
      else if (e.key === 'Home') { e.preventDefault(); items[0]?.focus(); }
      else if (e.key === 'End') { e.preventDefault(); items[items.length - 1]?.focus(); }
    };
    const onCloseOverlays = (e: Event) => {
      e.preventDefault();
      setOpen(false);
      triggerRef.current?.focus();
    };
    document.addEventListener('mousedown', onPointer);
    window.addEventListener('keydown', onKey);
    window.addEventListener('aerodrive:close-local-overlays', onCloseOverlays);
    return () => {
      window.cancelAnimationFrame(raf);
      document.removeEventListener('mousedown', onPointer);
      window.removeEventListener('keydown', onKey);
      window.removeEventListener('aerodrive:close-local-overlays', onCloseOverlays);
    };
  }, [open, category]);

  const handleSelect = (next: FileCategory) => {
    setOpen(false);
    if (next === category) return;
    setCategory(next);
    void fetchNodes();
  };

  return (
    <div ref={rootRef} className="relative md:hidden shrink-0">
      <button
        ref={triggerRef}
        type="button"
        onClick={() => setOpen((v) => !v)}
        aria-haspopup="menu"
        aria-expanded={open}
        className={`min-h-[44px] min-w-[44px] sm:min-h-[34px] px-2.5 rounded-lg border text-xs font-medium inline-flex items-center gap-1.5 whitespace-nowrap shrink-0 transition-colors ${
          isFiltered
            ? 'border-drive/60 bg-drive/15 text-drive'
            : 'border-[var(--border-subtle)] bg-surface text-ink-2 hover:text-ink'
        }`}
      >
        <SlidersHorizontal className="w-3.5 h-3.5" />
        <span>{active.shortLabel}</span>
        <ChevronDown className={`w-3 h-3 transition-transform duration-200 motion-reduce:transition-none ${open ? 'rotate-180' : ''}`} />
      </button>

      {open && (
        <div
          ref={menuRef}
          role="menu"
          className="absolute right-0 top-[calc(100%+6px)] z-[var(--z-menu)] w-44 rounded-xl border border-[var(--border-subtle)] bg-surface shadow-xl p-1 origin-top-right aero-dropdown"
        >
          {FILTER_OPTIONS.map(({ id, label, Icon }) => {
            const selected = id === category;
            return (
              <button
                key={id}
                type="button"
                role="menuitem"
                onClick={() => handleSelect(id)}
                className={`w-full min-h-[44px] sm:min-h-[36px] px-2.5 rounded-lg text-xs font-medium flex items-center justify-between gap-2 transition-colors ${
                  selected ? 'bg-drive/15 text-drive' : 'text-ink-2 hover:bg-hover hover:text-ink'
                }`}
              >
              <span className="inline-flex items-center gap-2">
                <Icon className="w-3.5 h-3.5" />
                {label}
              </span>
              {selected && <Check className="w-3.5 h-3.5 text-drive shrink-0" />}
            </button>
          );
        })}
      </div>
      )}
    </div>
  );
}
