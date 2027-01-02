import { useState } from 'react';
import { Lock, ShieldCheck } from 'lucide-react';
import { ResponsiveSheet } from '../../components/ui/ResponsiveSheet';
import { formatDuration } from '../../lib/api';
import { useTransferStore } from '../../stores/useTransferStore';
import { useUiStore } from '../../stores/useUiStore';
import { useVaultStore } from '../../stores/useVaultStore';

const VAULT_DEV_NOTICE_KEY = 'aerodrive_vault_dev_notice_ignored';

export function VaultTopBanner() {
  const unlocked = useVaultStore((s) => s.unlocked);
  const autoLockSec = useVaultStore((s) => s.autoLockSec);
  const remainingSec = useVaultStore((s) => s.remainingSec);
  const pendingLockAfterTransfers = useVaultStore((s) => s.pendingLockAfterTransfers);
  const setPendingLockAfterTransfers = useVaultStore((s) => s.setPendingLockAfterTransfers);
  const lockNow = useVaultStore((s) => s.lockNow);
  const showToast = useUiStore((s) => s.showToast);
  const hasActiveVaultTransfer = useTransferStore((s) =>
    s.jobs.some((j) => j.drive === 'vault' && (j.status === 'running' || j.status === 'queued' || j.status === 'paused'))
  );

  const [confirmLockOpen, setConfirmLockOpen] = useState(false);
  const [noticeDismissed, setNoticeDismissed] = useState<boolean>(() => {
    try {
      return window.sessionStorage.getItem(VAULT_DEV_NOTICE_KEY) === '1';
    } catch {
      return false;
    }
  });

  const handleIgnoreNotice = () => {
    setNoticeDismissed(true);
    try {
      window.sessionStorage.setItem(VAULT_DEV_NOTICE_KEY, '1');
    } catch {
      /* ignore storage errors */
    }
  };

  const handleLockClick = () => {
    if (!hasActiveVaultTransfer) {
      void lockNow(false);
      return;
    }
    setConfirmLockOpen(true);
  };

  return (
    <>
      <ResponsiveSheet
        open={!noticeDismissed}
        onOpenChange={(open) => { if (!open) handleIgnoreNotice(); }}
        title="Vault is Currently in Development"
      >
        <div className="space-y-3">
          <p className="text-xs leading-relaxed text-ink-2">
            Please don&apos;t risk your private or important files here as of now. Use Vault only for testing and reporting bugs until the stable release.
          </p>
          <div className="flex justify-end pt-1">
            <button
              type="button"
              onClick={handleIgnoreNotice}
              className="min-h-[44px] sm:min-h-[36px] px-4 rounded-xl bg-elevated hover:bg-hover border border-[var(--border-subtle)] text-xs font-semibold text-ink"
            >
              Ignore
            </button>
          </div>
        </div>
      </ResponsiveSheet>

      <ResponsiveSheet
        open={confirmLockOpen}
        onOpenChange={setConfirmLockOpen}
        title="Vault Transfer in Progress"
      >
        <div className="space-y-3">
          <p className="text-xs leading-relaxed text-ink-2">
            Locking now will cancel active Vault uploads so no incomplete files are left in Telegram.
          </p>
          <div className="flex flex-wrap justify-end gap-2 pt-1">
            <button
              type="button"
              onClick={() => {
                setPendingLockAfterTransfers(true);
                setConfirmLockOpen(false);
                showToast('Vault will lock automatically when transfers finish.');
              }}
              className="min-h-[44px] sm:min-h-[36px] px-3.5 rounded-xl bg-vault text-canvas text-xs font-semibold"
            >
              Lock After Finish
            </button>
            <button
              type="button"
              onClick={() => {
                setConfirmLockOpen(false);
                void lockNow(true);
              }}
              className="min-h-[44px] sm:min-h-[36px] px-3.5 rounded-xl bg-[var(--status-danger-bg)] text-white hover:opacity-95 text-xs font-semibold"
            >
              Cancel Upload &amp; Lock Now
            </button>
          </div>
        </div>
      </ResponsiveSheet>

      {unlocked && (
        <div className="px-3 md:px-5 py-2 bg-[var(--accent-vault-soft)] border-b border-[var(--accent-vault-border)] flex items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-xs text-vault font-medium">
            <ShieldCheck className="w-4 h-4 shrink-0" />
            <span className="tabular-nums inline-flex flex-wrap items-center gap-1.5">
              Vault Unlocked
              <span className="px-1.5 py-0.5 rounded text-[11px] font-mono font-semibold uppercase tracking-wider bg-[var(--accent-vault-soft)] text-vault border border-[var(--accent-vault-border)]">
                Beta
              </span>
              {pendingLockAfterTransfers && (
                <span className="px-1.5 py-0.5 rounded text-[11px] font-medium bg-warn/15 text-warn border border-warn/35">
                  Locking after transfer...
                </span>
              )}
              {autoLockSec > 0 ? ` • Auto-lock ${formatDuration(remainingSec)}` : ' • Auto-lock: Off'}
            </span>
          </div>
          <button
            type="button"
            onClick={handleLockClick}
            className="min-h-[44px] sm:min-h-[36px] px-2.5 rounded-lg bg-surface border border-[var(--accent-vault-border)] text-xs font-medium text-vault inline-flex items-center gap-1.5 hover:bg-hover shrink-0"
          >
            <Lock className="w-3.5 h-3.5" /> Lock Now
          </button>
        </div>
      )}
    </>
  );
}
