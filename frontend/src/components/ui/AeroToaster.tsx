import { Toaster } from 'sonner';
import { useUiStore } from '../../stores/useUiStore';

export function AeroToaster() {
  const theme = useUiStore((s) => s.theme);
  return (
    <Toaster
      position="bottom-right"
      richColors
      closeButton
      theme={theme === 'light' ? 'light' : 'dark'}
      toastOptions={{
        style: {
          background: 'var(--bg-surface)',
          border: '1px solid var(--border-subtle)',
          color: 'var(--text-primary)',
        },
      }}
    />
  );
}
