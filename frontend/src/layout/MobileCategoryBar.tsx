import { useState } from 'react';
import {
  Archive,
  Database,
  FileText,
  Film,
  HardDrive,
  Image as ImageIcon,
  Layers,
  Music,
  Trash2,
  X,
} from 'lucide-react';
import { formatBytes } from '../lib/api';
import type { FileCategory } from '../lib/types';
import { useDriveStore } from '../stores/useDriveStore';
import { useUiStore } from '../stores/useUiStore';

const MOBILE_CATS: { id: FileCategory | 'all'; label: string; icon: typeof ImageIcon }[] = [
  { id: 'all', label: 'All', icon: Layers },
  { id: 'photo', label: 'Photos', icon: ImageIcon },
  { id: 'video', label: 'Videos', icon: Film },
  { id: 'doc', label: 'Docs', icon: FileText },
  { id: 'audio', label: 'Audio', icon: Music },
  { id: 'archive', label: 'Archives', icon: Archive },
];

export function MobileCategoryBar() {
  const [sheetOpen, setSheetOpen] = useState(false);
  const category = useDriveStore((s) => s.category);
  const stats = useDriveStore((s) => s.stats);
  const setCategory = useDriveStore((s) => s.setCategory);
  const fetchNodes = useDriveStore((s) => s.fetchNodes);
  const setActiveView = useUiStore((s) => s.setActiveView);

  const pick = (cat: FileCategory | 'all') => {
    setCategory(cat);
    void fetchNodes();
  };

  return (
    <>
      <div className="md:hidden flex items-center gap-2 min-w-0 px-3 py-2 bg-surface/85 border-b border-[var(--border-subtle)]">
        <div className="flex min-w-0 flex-1 items-center gap-1.5 overflow-x-auto no-scrollbar py-0.5">
          {MOBILE_CATS.map(({ id, label, icon: Icon }) => {
            const active = category === id;
            return (
              <button
                key={id}
                type="button"
                onClick={() => pick(id)}
                className={`shrink-0 whitespace-nowrap min-h-[32px] px-2.5 rounded-full text-[11px] font-medium inline-flex items-center gap-1 border aero-press ${
                  active
                    ? 'bg-[var(--accent-drive-soft)] text-drive border-[var(--accent-drive-border)]'
                    : 'bg-elevated text-ink-2 border-[var(--border-subtle)]'
                }`}
              >
                <Icon className="w-3.5 h-3.5" />
                {label}
              </button>
            );
          })}
        </div>

        <button
          type="button"
          onClick={() => setSheetOpen(true)}
          className="shrink-0 whitespace-nowrap min-h-[32px] px-2.5 rounded-full bg-elevated border border-[var(--border-subtle)] text-[11px] font-mono text-vault inline-flex items-center gap-1 aero-press"
        >
          <HardDrive className="w-3 h-3" />
          {formatBytes(stats?.total_bytes ?? 0)}
        </button>
      </div>

      {sheetOpen && (
        <div
          className="fixed inset-0 z-50 md:hidden flex items-end bg-black/70"
          onClick={() => setSheetOpen(false)}
        >
          <div
            onClick={(e) => e.stopPropagation()}
            className="aero-modal aero-sheet-up w-full rounded-t-2xl p-5 pb-[calc(1.25rem+env(safe-area-inset-bottom,0px))] space-y-4"
          >
            <div className="flex items-center justify-between">
              <div>
                <h3 className="text-sm font-semibold text-ink">Cloud Storage</h3>
                <p className="text-xs text-ink-2">Unlimited Telegram-backed storage</p>
              </div>
              <button
                type="button"
                onClick={() => setSheetOpen(false)}
                aria-label="Close"
                className="min-h-[36px] min-w-[36px] rounded-lg inline-flex items-center justify-center text-ink-2"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            <div className="grid grid-cols-2 gap-2.5 text-xs">
              <div className="rounded-xl bg-elevated border border-[var(--border-subtle)] p-3">
                <p className="text-ink-muted">Used</p>
                <p className="mt-0.5 font-mono font-semibold text-ink">{formatBytes(stats?.total_bytes ?? 0)}</p>
              </div>
              <div className="rounded-xl bg-elevated border border-[var(--border-subtle)] p-3">
                <p className="text-ink-muted">Files</p>
                <p className="mt-0.5 font-mono font-semibold text-ink">{stats?.total_files ?? 0}</p>
              </div>
              <div className="rounded-xl bg-elevated border border-[var(--border-subtle)] p-3 col-span-2 flex items-center justify-between">
                <span className="text-ink-muted">BLAKE3 Dedup Saved</span>
                <span className="font-mono font-semibold text-vault">{formatBytes(stats?.dedup_saved_bytes ?? 0)}</span>
              </div>
            </div>

            <div className="grid grid-cols-2 gap-2">
              <button
                type="button"
                onClick={() => {
                  setSheetOpen(false);
                  useUiStore.getState().setChannelModalOpen(true);
                }}
                className="min-h-[44px] rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-medium text-ink inline-flex items-center justify-center gap-1.5 aero-press"
              >
                <Database className="w-4 h-4 text-drive" /> Channel
              </button>
              <button
                type="button"
                onClick={() => {
                  setSheetOpen(false);
                  setActiveView('trash');
                }}
                className="min-h-[44px] rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-medium text-ink inline-flex items-center justify-center gap-1.5 aero-press"
              >
                <Trash2 className="w-4 h-4 text-warn" /> Trash &amp; Repack
              </button>
            </div>
          </div>
        </div>
      )}
    </>
  );
}
