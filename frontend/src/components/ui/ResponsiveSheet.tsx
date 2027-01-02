/* eslint-disable react-refresh/only-export-components */
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { X } from 'lucide-react';
import { Drawer } from 'vaul';
import { registerOverlayCloseHandler } from '../../lib/androidBackNav';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from './dialog';

export function useIsMobile(breakpointPx = 767): boolean {
  const [isMobile, setIsMobile] = useState(() =>
    typeof window !== 'undefined' ? window.innerWidth <= breakpointPx : false
  );

  useEffect(() => {
    const mq = window.matchMedia(`(max-width: ${breakpointPx}px)`);
    const update = () => setIsMobile(mq.matches);
    update();
    mq.addEventListener('change', update);
    return () => mq.removeEventListener('change', update);
  }, [breakpointPx]);

  return isMobile;
}

interface ResponsiveSheetProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  children: ReactNode;
  maxWidthClass?: string;
  isDirty?: boolean;
}

export function ResponsiveSheet({
  open,
  onOpenChange,
  title,
  children,
  maxWidthClass = 'sm:max-w-md',
  isDirty = false,
}: ResponsiveSheetProps) {
  const isMobile = useIsMobile();
  const [confirmDiscard, setConfirmDiscard] = useState(false);

  useEffect(() => {
    if (!open || !isDirty) setConfirmDiscard(false);
  }, [open, isDirty]);

  const handleOpenChange = (next: boolean) => {
    if (!next && isDirty) {
      setConfirmDiscard(true);
      return;
    }
    setConfirmDiscard(false);
    onOpenChange(next);
  };

  const discardBar = confirmDiscard ? (
    <div role="alert" className="mb-3 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-warn/40 bg-elevated px-3 py-2 text-xs">
      <span className="text-ink">Discard unsaved changes?</span>
      <div className="flex items-center gap-1.5">
        <button type="button" onClick={() => setConfirmDiscard(false)} className="min-h-[36px] px-2.5 rounded-lg bg-surface border border-[var(--border-subtle)] text-ink-2">Keep editing</button>
        <button type="button" onClick={() => { setConfirmDiscard(false); onOpenChange(false); }} className="min-h-[36px] px-2.5 rounded-lg bg-danger-bg text-white font-semibold">Discard</button>
      </div>
    </div>
  ) : null;

  const handleOpenChangeRef = useRef(handleOpenChange);
  handleOpenChangeRef.current = handleOpenChange;
  useEffect(() => {
    if (!open) return;
    return registerOverlayCloseHandler(() => handleOpenChangeRef.current(false));
  }, [open]);

  if (isMobile) {
    return (
      <Drawer.Root open={open} onOpenChange={handleOpenChange} dismissible={!isDirty} repositionInputs={false}>
        <Drawer.Portal>
          <Drawer.Overlay className="fixed inset-0 z-[var(--z-modal)] bg-[var(--bg-backdrop)] backdrop-blur-[3px]" />
          <Drawer.Content
            style={{
              bottom: 'var(--aero-kb-inset, 0px)',
              maxHeight: 'calc(100svh - var(--aero-kb-inset, 0px) - env(safe-area-inset-top, 0px))',
            }}
            className="fixed inset-x-0 z-[var(--z-modal)] flex flex-col rounded-t-2xl bg-surface border-t border-[var(--border-subtle)] outline-none pl-[env(safe-area-inset-left,0px)] pr-[env(safe-area-inset-right,0px)] pb-[max(16px,calc(env(safe-area-inset-bottom,0px)-var(--aero-kb-inset,0px)))]"
          >
            <div className="mx-auto my-2.5 h-1.5 w-10 shrink-0 rounded-full bg-ink-muted/35" />
            <div className="flex items-center justify-between gap-2 px-5 pb-3 border-b border-[var(--border-subtle)]">
              <Drawer.Title className="text-base font-semibold text-ink truncate">
                {title}
              </Drawer.Title>
              <button type="button" onClick={() => handleOpenChange(false)} aria-label="Close" className="min-h-[44px] min-w-[44px] rounded-lg hover:bg-hover inline-flex items-center justify-center text-ink-2 shrink-0">
                <X className="w-4 h-4" />
              </button>
            </div>
            <div className="flex-1 overflow-y-auto overscroll-contain p-4">{discardBar}{children}</div>
          </Drawer.Content>
        </Drawer.Portal>
      </Drawer.Root>
    );
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent className={`min-w-0 z-[var(--z-modal)] overflow-hidden bg-surface border border-[var(--border-strong)] text-ink rounded-2xl p-5 shadow-2xl ${maxWidthClass}`}>
        <DialogHeader className="min-w-0 pb-2 border-b border-[var(--border-subtle)]">
          <DialogTitle className="text-base font-semibold text-ink truncate">{title}</DialogTitle>
        </DialogHeader>
        <div className="min-w-0 pt-2">{discardBar}{children}</div>
      </DialogContent>
    </Dialog>
  );
}
