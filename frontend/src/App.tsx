import { useEffect } from 'react';
import { bindVaultBlurAutoLock } from './stores/useVaultStore';
import { useTransferStore } from './stores/useTransferStore';

export default function App() {
  const ramUsedMB = useTransferStore((s) => s.ramUsedMB);
  const ramCapMB = useTransferStore((s) => s.ramCapMB);

  useEffect(() => {
    return bindVaultBlurAutoLock();
  }, []);

  return (
    <div className="min-h-screen bg-canvas text-ink flex items-center justify-center p-6">
      <div className="aero-glass rounded-2xl p-6 max-w-md w-full text-center aero-enter">
        <div className="inline-flex items-center gap-2 px-3 py-1 rounded-full bg-elevated text-xs font-mono text-drive mb-4">
          <span>AeroDrive v2.0</span>
          <span className="text-ink-muted">•</span>
          <span className="tabular-nums">
            RAM {ramUsedMB} / {ramCapMB} MB
          </span>
        </div>
        <h1 className="text-xl font-semibold">Obsidian Shell Ready</h1>
        <p className="text-sm text-ink-2 mt-2">
          Core design tokens, domain Zustand stores, and WebSocket telemetry initialized.
        </p>
      </div>
    </div>
  );
}
