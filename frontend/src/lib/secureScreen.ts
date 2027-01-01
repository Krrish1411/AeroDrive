const activeReasons = new Set<string>();

function syncSecureScreen(): void {
  const cap = (
    window as unknown as {
      Capacitor?: {
        Plugins?: {
          EngineBridge?: {
            setSecureScreen?: (opts: { enabled: boolean }) => Promise<void>;
          };
        };
      };
    }
  ).Capacitor?.Plugins?.EngineBridge;

  if (cap?.setSecureScreen) {
    void cap.setSecureScreen({ enabled: activeReasons.size > 0 }).catch(() => undefined);
  }
}

export function acquireSecureScreen(reason: string): void {
  if (typeof window === 'undefined') return;
  const before = activeReasons.size > 0;
  activeReasons.add(reason);
  if (!before) syncSecureScreen();
}

export function releaseSecureScreen(reason: string): void {
  if (typeof window === 'undefined') return;
  const deleted = activeReasons.delete(reason);
  if (deleted && activeReasons.size === 0) syncSecureScreen();
}
