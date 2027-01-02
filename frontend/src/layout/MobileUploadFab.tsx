import { useEffect, useState } from 'react';
import { FileUp, FolderPlus, FolderUp, Plus } from 'lucide-react';
import { useAnimatedPresence } from '../hooks/useAnimatedPresence';
import { registerOverlayCloseHandler } from '../lib/androidBackNav';
import { useDriveStore } from '../stores/useDriveStore';

interface MobileUploadFabProps {
  onUploadFiles: () => void;
  onUploadFolder: () => void;
  onNewFolder: () => void;
}

export function MobileUploadFab({
  onUploadFiles,
  onUploadFolder,
  onNewFolder,
}: MobileUploadFabProps) {
  const [open, setOpen] = useState(false);
  const { rendered, exiting } = useAnimatedPresence(open);
  const hasSelection = useDriveStore((s) => s.selectedIds.length > 0);

  useEffect(() => {
    if (hasSelection && open) setOpen(false);
  }, [hasSelection, open]);

  useEffect(() => {
    if (!open) return;
    const unregisterOverlay = registerOverlayCloseHandler(() => setOpen(false));
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false);
    };
    window.addEventListener('keydown', onKeyDown);
    return () => {
      unregisterOverlay();
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [open]);

  const run = (fn: () => void) => {
    setOpen(false);
    fn();
  };

  if (hasSelection) return null;

  return (
    <>
      {rendered && (
        <div
          className={`md:hidden fixed inset-0 z-[var(--z-backdrop)] bg-black/25 ${exiting ? 'aero-backdrop-exit pointer-events-none' : 'aero-backdrop-in'}`}
          onClick={() => setOpen(false)}
          role="presentation"
        />
      )}

      <div className="md:hidden fixed bottom-[calc(4.5rem+env(safe-area-inset-bottom,0px))] right-4 z-[var(--z-fab)] flex flex-col items-end gap-2.5 pointer-events-none">
        {rendered && (
          <div
            className={`pointer-events-auto origin-bottom-right rounded-2xl bg-surface border border-[var(--border-subtle)] shadow-2xl p-1.5 min-w-[180px] ${exiting ? 'aero-exit pointer-events-none' : 'aero-enter'}`}
            role="menu"
          >
            <button
              type="button"
              onClick={() => run(onUploadFiles)}
              className="w-full min-h-[44px] px-3 rounded-xl flex items-center gap-2.5 text-sm font-medium text-ink hover:bg-hover active:scale-[0.98]"
            >
              <FileUp className="w-4 h-4 text-drive" />
              Upload Files
            </button>
            <button
              type="button"
              onClick={() => run(onUploadFolder)}
              className="w-full min-h-[44px] px-3 rounded-xl flex items-center gap-2.5 text-sm font-medium text-ink hover:bg-hover active:scale-[0.98]"
            >
              <FolderUp className="w-4 h-4 text-drive" />
              Upload Folder
            </button>
            <button
              type="button"
              onClick={() => run(onNewFolder)}
              className="w-full min-h-[44px] px-3 rounded-xl flex items-center gap-2.5 text-sm font-medium text-ink hover:bg-hover active:scale-[0.98]"
            >
              <FolderPlus className="w-4 h-4 text-vault" />
              New Folder
            </button>
          </div>
        )}

        <button
          type="button"
          onClick={() => setOpen((v) => !v)}
          aria-label={open ? 'Close upload menu' : 'Open upload menu'}
          className="pointer-events-auto w-14 h-14 rounded-2xl bg-drive text-canvas shadow-xl flex items-center justify-center active:scale-[0.94] transition-transform"
        >
          <Plus
            className={`w-6 h-6 transition-transform duration-[180ms] ease-[cubic-bezier(0.23,1,0.32,1)] ${
              open ? 'rotate-45' : 'rotate-0'
            }`}
          />
        </button>
      </div>
    </>
  );
}
