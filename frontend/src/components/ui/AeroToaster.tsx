import { useEffect } from 'react';
import { Toaster, toast } from 'sonner';
import { useIsMobile } from './ResponsiveSheet';
import { useTransferStore } from '../../stores/useTransferStore';
import { useUiStore } from '../../stores/useUiStore';

export function AeroToaster() {
  const theme = useUiStore((s) => s.theme);
  const hasActiveTransfer = useTransferStore((s) =>
    s.jobs.some((j) => j.status === 'running' || j.status === 'paused')
  );
  const isMobile = useIsMobile();

  useEffect(() => {
    const onToastTap = (e: MouseEvent) => {
      const target = e.target as HTMLElement | null;
      if (!target || target.closest('[data-button], button')) return;
      const toastEl = target.closest('[data-sonner-toast]');
      if (toastEl) {
        const id = toastEl.getAttribute('data-toast-id');
        if (id) {
          toast.dismiss(id);
          return;
        }
        toastEl.querySelector<HTMLButtonElement>('[data-close-button]')?.click();
      }
    };
    document.addEventListener('click', onToastTap);
    return () => document.removeEventListener('click', onToastTap);
  }, []);

  return (
    <Toaster
      position={isMobile ? 'bottom-center' : 'bottom-right'}
      offset={
        isMobile
          ? {
              bottom: hasActiveTransfer
                ? 'calc(8.5rem + env(safe-area-inset-bottom, 0px))'
                : 'calc(5rem + env(safe-area-inset-bottom, 0px))',
            }
          : { bottom: 16, right: 16 }
      }
      swipeDirections={['right', 'left', 'bottom']}
      visibleToasts={3}
      duration={2600}
      closeButton={true}
      theme={theme === 'light' ? 'light' : 'dark'}
      toastOptions={{
        className: 'cursor-pointer select-none',
        classNames: {
          toast:
            'rounded-2xl bg-surface/95 backdrop-blur-md border border-[var(--border-subtle)] ring-1 ring-[var(--border-strong)] text-ink shadow-xl px-4 py-3 text-xs font-medium flex items-center gap-2.5 touch-pan-x cursor-pointer select-none active:scale-[0.98]',
          actionButton:
            'rounded-lg bg-drive text-canvas px-2.5 py-1 text-[11px] font-semibold shrink-0',
          cancelButton:
            'rounded-lg bg-elevated text-ink-2 px-2 py-1 text-[11px] shrink-0',
          closeButton:
            'opacity-60 hover:opacity-100 bg-elevated border border-[var(--border-subtle)] text-ink-2 hover:bg-hover',
        },
      }}
    />
  );
}
