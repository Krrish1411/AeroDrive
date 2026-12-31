import { useEffect, useState } from 'react';
import { AlertTriangle, Lock, ShieldCheck } from 'lucide-react';
import { apiRequest, formatDuration } from '../../lib/api';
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
  const tickCountdown = useVaultStore((s) => s.tickCountdown);
  const setAutoLockSec = useVaultStore((s) => s.setAutoLockSec);
  const lockNow = useVaultStore((s) => s.lockNow);
  const showToast = useUiStore((s) => s.showToast);
  const hasActiveVaultTransfer = useTransferStore((s) =>
    s.jobs.some((j) => j.drive === 'vault' && (j.status === 'running' || j.status === 'queued'))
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

  useEffect(() => {
    if (!unlocked || autoLockSec <= 0 || hasActiveVaultTransfer) return;
    const id = window.setInterval(tickCountdown, 1000);
    return () => window.clearInterval(id);
  }, [unlocked, autoLockSec, hasActiveVaultTransfer, tickCountdown]);

  useEffect(() => {
    if (!unlocked || autoLockSec <= 0) return;
    let lastReset = 0;
    let lastBackendTouch = 0;
    const onActivity = () => {
      const now = Date.now();
      if (now - lastReset < 1000) return;
      lastReset = now;
      setAutoLockSec(autoLockSec);
      if (now - lastBackendTouch >= 30_000) {
        lastBackendTouch = now;
        void apiRequest('/api/v1/vault/touch', { method: 'POST' }).catch(() => undefined);
      }
    };
    window.addEventListener('pointerdown', onActivity, { passive: true });
    window.addEventListener('pointermove', onActivity, { passive: true });
    window.addEventListener('keydown', onActivity, { passive: true });
    window.addEventListener('touchstart', onActivity, { passive: true });
    window.addEventListener('scroll', onActivity, { passive: true, capture: true });
    return () => {
      window.removeEventListener('pointerdown', onActivity);
      window.removeEventListener('pointermove', onActivity);
      window.removeEventListener('keydown', onActivity);
      window.removeEventListener('touchstart', onActivity);
      window.removeEventListener('scroll', onActivity, { capture: true });
    };
  }, [unlocked, autoLockSec, setAutoLockSec]);

  const handleLockClick = () => {
    if (!hasActiveVaultTransfer) {
      void lockNow(false);
      return;
    }
    setConfirmLockOpen(true);
  };

  const devNoticeModal = !noticeDismissed ? (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 backdrop-blur-[3px] p-4"
      role="dialog"
      aria-modal="true"
      aria-labelledby="vault-dev-notice-title"
    >
      <div className="w-full max-w-md rounded-2xl bg-surface border border-warn/40 shadow-2xl p-5 space-y-3 aero-enter">
        <div className="flex items-center gap-2.5 text-warn">
          <AlertTriangle className="w-5 h-5 shrink-0" />
          <h2 id="vault-dev-notice-title" className="text-sm font-semibold text-ink">
            Vault is Currently in Development
          </h2>
        </div>
        <p className="text-xs leading-relaxed text-ink-2">
          Please don&apos;t risk your private or important files here as of now. Use Vault only for testing and reporting bugs until the stable release.
        </p>
        <div className="flex justify-end pt-1">
          <button
            type="button"
            onClick={handleIgnoreNotice}
            className="min-h-[38px] px-4 rounded-xl bg-elevated hover:bg-hover border border-[var(--border-subtle)] text-xs font-semibold text-ink"
          >
            Ignore
          </button>
        </div>
      </div>
    </div>
  ) : null;

  const lockConfirmModal = confirmLockOpen ? (
    <div
      className="fixed inset-0 z-[60] flex items-center justify-center bg-black/70 backdrop-blur-[3px] p-4"
      role="dialog"
      aria-modal="true"
      aria-labelledby="vault-lock-confirm-title"
      onClick={() => setConfirmLockOpen(false)}
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-md rounded-2xl bg-surface border border-[var(--accent-vault-border)] shadow-2xl p-5 space-y-3 aero-enter"
      >
        <div className="flex items-center gap-2.5 text-warn">
          <AlertTriangle className="w-5 h-5 shrink-0" />
          <h2 id="vault-lock-confirm-title" className="text-sm font-semibold text-ink">
            Vault Transfer in Progress
          </h2>
        </div>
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
            className="min-h-[38px] px-3.5 rounded-xl bg-vault text-canvas text-xs font-semibold"
          >
            Lock After Finish
          </button>
          <button
            type="button"
            onClick={() => {
              setConfirmLockOpen(false);
              void lockNow(true);
            }}
            className="min-h-[38px] px-3.5 rounded-xl bg-[var(--status-danger)] text-white text-xs font-semibold"
          >
            Cancel Upload &amp; Lock Now
          </button>
        </div>
      </div>
    </div>
  ) : null;

  return (
    <>
      {devNoticeModal}
      {lockConfirmModal}
      {unlocked && (
        <div className="px-3 md:px-5 py-2 bg-[var(--accent-vault-soft)] border-b border-[var(--accent-vault-border)] flex items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-xs text-vault font-medium">
            <ShieldCheck className="w-4 h-4 shrink-0" />
            <span className="tabular-nums inline-flex flex-wrap items-center gap-1.5">
              Vault Unlocked
              <span className="px-1.5 py-0.5 rounded text-[9px] font-mono font-semibold uppercase tracking-wider bg-[var(--accent-vault-soft)] text-vault border border-[var(--accent-vault-border)]">
                Beta
              </span>
              {pendingLockAfterTransfers && (
                <span className="px-1.5 py-0.5 rounded text-[10px] font-medium bg-amber-500/15 text-amber-500 border border-amber-500/30">
                  Locking after transfer...
                </span>
              )}
              {autoLockSec > 0 ? ` • Auto-lock ${formatDuration(remainingSec)}` : ' • Auto-lock: Off'}
            </span>
          </div>
          <button
            type="button"
            onClick={handleLockClick}
            className="min-h-[32px] px-2.5 rounded-lg bg-surface border border-[var(--accent-vault-border)] text-xs font-medium text-vault inline-flex items-center gap-1.5 hover:bg-hover shrink-0"
          >
            <Lock className="w-3.5 h-3.5" /> Lock Now
          </button>
        </div>
      )}
    </>
  );
}
