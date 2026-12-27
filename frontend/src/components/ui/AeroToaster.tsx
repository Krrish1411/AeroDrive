import { Toaster } from 'sonner';
import { useIsMobile } from './ResponsiveSheet';
import { useUiStore } from '../../stores/useUiStore';

export function AeroToaster() {
  const theme = useUiStore((s) => s.theme);
  const isMobile = useIsMobile();
  return (
    <Toaster
      position={isMobile ? 'bottom-center' : 'bottom-right'}
      offset={isMobile ? { bottom: 76 } : { bottom: 16, right: 16 }}
      swipeDirections={['right', 'left', 'bottom']}
      visibleToasts={3}
      duration={3500}
      closeButton={false}
      theme={theme === 'light' ? 'light' : 'dark'}
      toastOptions={{
        classNames: {
          toast:
            'rounded-xl bg-surface/95 backdrop-blur-md border border-[var(--border-strong)] text-ink shadow-xl px-3.5 py-3 text-xs font-medium flex items-center gap-2.5 touch-pan-x cursor-grab active:cursor-grabbing',
          actionButton:
            'rounded-lg bg-drive text-canvas px-2.5 py-1 text-[11px] font-semibold shrink-0',
          cancelButton:
            'rounded-lg bg-elevated text-ink-2 px-2 py-1 text-[11px] shrink-0',
        },
      }}
    />
  );
}
