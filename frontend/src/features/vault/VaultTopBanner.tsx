import { useEffect, useRef, useState } from 'react';
import { useAnimatedPresence } from '../../hooks/useAnimatedPresence';
import { useFocusTrap } from '../../hooks/useFocusTrap';
import { AlertTriangle, Lock, ShieldCheck } from 'lucide-react';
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
  const devNoticeRef = useRef<HTMLDivElement | null>(null);
  const lockConfirmRef = useRef<HTMLDivElement | null>(null);
  const devPresence = useAnimatedPresence(!noticeDismissed);
  const lockPresence = useAnimatedPresence(confirmLockOpen);
  useFocusTrap(devNoticeRef, !noticeDismissed);
  useFocusTrap(lockConfirmRef, confirmLockOpen);

  const handleIgnoreNotice = () => {
    setNoticeDismissed(true);
    try {
      window.sessionStorage.setItem(VAULT_DEV_NOTICE_KEY, '1');
    } catch {
      /* ignore storage errors */
    }
  };

  useEffect(() => {
    if (!confirmLockOpen && noticeDismissed) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      if (confirmLockOpen) setConfirmLockOpen(false);
      else if (!noticeDismissed) handleIgnoreNotice();
    };
    const onBack = (e: Event) => {
      e.preventDefault();
      if (confirmLockOpen) setConfirmLockOpen(false);
      else if (!noticeDismissed) handleIgnoreNotice();
    };
    window.addEventListener('keydown', onKey);
    window.addEventListener('aerodrive:close-local-overlays', onBack);
    return () => {
      window.removeEventListener('keydown', onKey);
      window.removeEventListener('aerodrive:close-local-overlays', onBack);
    };
  }, [confirmLockOpen, noticeDismissed]);

  const handleLockClick = () => {
    if (!hasActiveVaultTransfer) {
      void lockNow(false);
      return;
    }
    setConfirmLockOpen(true);
  };

  const devNoticeModal = devPresence.rendered ? (
    <div
      className={`fixed inset-0 z-50 flex items-center justify-center aero-modal-backdrop p-4 ${devPresence.exiting ? 'aero-exit pointer-events-none' : ''}`}
      role="dialog"
      aria-modal="true"
      aria-labelledby="vault-dev-notice-title"
    >
      <div ref={devNoticeRef} className={`w-full max-w-md rounded-2xl bg-surface border border-warn/40 shadow-2xl p-5 space-y-3 ${devPresence.exiting ? 'aero-exit pointer-events-none' : 'aero-modal-pop'}`}>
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

  const lockConfirmModal = lockPresence.rendered ? (
    <div
      className={`fixed inset-0 z-[60] flex items-center justify-center aero-modal-backdrop p-4 ${lockPresence.exiting ? 'aero-exit pointer-events-none' : ''}`}
      role="dialog"
      aria-modal="true"
      aria-labelledby="vault-lock-confirm-title"
      onClick={() => setConfirmLockOpen(false)}
    >
      <div
        ref={lockConfirmRef}
        onClick={(e) => e.stopPropagation()}
        className={`w-full max-w-md rounded-2xl bg-surface border border-[var(--accent-vault-border)] shadow-2xl p-5 space-y-3 ${lockPresence.exiting ? 'aero-exit pointer-events-none' : 'aero-modal-pop'}`}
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
            className="min-h-[38px] px-3.5 rounded-xl bg-[var(--status-danger-bg)] text-white hover:opacity-95 text-xs font-semibold"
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
              <span className="px-1.5 py-0.5 rounded text-[10px] font-mono font-semibold uppercase tracking-wider bg-[var(--accent-vault-soft)] text-vault border border-[var(--accent-vault-border)]">
                Beta
              </span>
              {pendingLockAfterTransfers && (
                <span className="px-1.5 py-0.5 rounded text-[10px] font-medium bg-warn/15 text-warn border border-warn/35">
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
