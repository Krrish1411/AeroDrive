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
  const category = useDriveStore((s) => s.category);
  const setCategory = useDriveStore((s) => s.setCategory);
  const fetchNodes = useDriveStore((s) => s.fetchNodes);

  const active = FILTER_OPTIONS.find((o) => o.id === category) ?? FILTER_OPTIONS[0];
  const isFiltered = category !== 'all';

  useEffect(() => {
    if (!open) return;
    const onPointer = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false);
    };
    const onCloseOverlays = (e: Event) => {
      e.preventDefault();
      setOpen(false);
    };
    document.addEventListener('mousedown', onPointer);
    window.addEventListener('keydown', onKey);
    window.addEventListener('aerodrive:close-local-overlays', onCloseOverlays);
    return () => {
      document.removeEventListener('mousedown', onPointer);
      window.removeEventListener('keydown', onKey);
      window.removeEventListener('aerodrive:close-local-overlays', onCloseOverlays);
    };
  }, [open]);

  const handleSelect = (next: FileCategory) => {
    setOpen(false);
    if (next === category) return;
    setCategory(next);
    void fetchNodes();
  };

  return (
    <div ref={rootRef} className="relative md:hidden shrink-0">
      <button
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
          role="menu"
          className="absolute right-0 top-[calc(100%+6px)] z-50 w-44 rounded-xl border border-[var(--border-subtle)] bg-surface shadow-xl p-1 origin-top-right aero-dropdown"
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
