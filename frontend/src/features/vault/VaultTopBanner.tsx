import { useEffect } from 'react';
import { Lock, ShieldCheck } from 'lucide-react';
import { formatDuration } from '../../lib/api';
import { useVaultStore } from '../../stores/useVaultStore';

export function VaultTopBanner() {
  const unlocked = useVaultStore((s) => s.unlocked);
  const autoLockSec = useVaultStore((s) => s.autoLockSec);
  const remainingSec = useVaultStore((s) => s.remainingSec);
  const tickCountdown = useVaultStore((s) => s.tickCountdown);
  const lockNow = useVaultStore((s) => s.lockNow);

  useEffect(() => {
    if (!unlocked || autoLockSec <= 0) return;
    const id = window.setInterval(tickCountdown, 1000);
    return () => window.clearInterval(id);
  }, [unlocked, autoLockSec, tickCountdown]);

  if (!unlocked) return null;

  return (
    <div className="px-3 md:px-5 py-2 bg-[var(--accent-vault-soft)] border-b border-[var(--accent-vault-border)] flex items-center justify-between gap-2">
      <div className="flex items-center gap-2 text-xs text-vault font-medium">
        <ShieldCheck className="w-4 h-4 shrink-0" />
        <span className="tabular-nums inline-flex items-center gap-1.5">
          Vault Unlocked
          <span className="px-1.5 py-0.5 rounded text-[9px] font-mono font-semibold uppercase tracking-wider bg-[var(--accent-vault-soft)] text-vault border border-[var(--accent-vault-border)]">
            Beta
          </span>
          {autoLockSec > 0 ? ` • Auto-lock ${formatDuration(remainingSec)}` : ' • Auto-lock: Off'}
        </span>
      </div>
      <button
        type="button"
        onClick={() => void lockNow()}
        className="min-h-[32px] px-2.5 rounded-lg bg-surface border border-[var(--accent-vault-border)] text-xs font-medium text-vault inline-flex items-center gap-1.5 hover:bg-hover"
      >
        <Lock className="w-3.5 h-3.5" /> Lock Now
      </button>
    </div>
  );
}
