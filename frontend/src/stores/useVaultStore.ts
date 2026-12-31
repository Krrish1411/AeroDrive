import { create } from 'zustand';
import { apiRequest } from '../lib/api';
import { useTransferStore } from './useTransferStore';
import { clearVaultPdfThumbFallbacks } from '../hooks/usePdfThumbFallback';
import { clearVaultAuthedMediaCache } from '../hooks/useAuthedMediaUrl';

interface VaultState {
  initialized: boolean;
  unlocked: boolean;
  autoLockSec: number;
  remainingSec: number;
  lockOnBlur: boolean;
  isFilePickerOpen: boolean;
  pendingLockAfterTransfers: boolean;
  markInitialized: (initialized: boolean) => void;
  markUnlocked: (autoLockSec: number) => void;
  markLocked: () => void;
  setLockOnBlur: (enabled: boolean) => void;
  setAutoLockSec: (sec: number) => void;
  setPendingLockAfterTransfers: (pending: boolean) => void;
  tickCountdown: () => void;
  markFilePickerOpened: () => void;
  markFilePickerClosed: () => void;
  lockNow: (forceCancel?: boolean) => Promise<void>;
}

function hasActiveVaultTransfers(): boolean {
  return useTransferStore
    .getState()
    .jobs.some((j) => j.drive === 'vault' && (j.status === 'running' || j.status === 'queued' || j.status === 'paused'));
}

export const useVaultStore = create<VaultState>((set, get) => ({
  initialized: false,
  unlocked: false,
  autoLockSec: 120,
  remainingSec: 120,
  lockOnBlur: true,
  isFilePickerOpen: false,
  pendingLockAfterTransfers: false,

  markInitialized: (initialized) => set({ initialized }),
  markUnlocked: (autoLockSec) =>
    set({ initialized: true, unlocked: true, autoLockSec, remainingSec: autoLockSec, pendingLockAfterTransfers: false }),
  markLocked: () => {
    clearVaultPdfThumbFallbacks();
    clearVaultAuthedMediaCache();
    set({ unlocked: false, remainingSec: 0, pendingLockAfterTransfers: false });
  },
  setLockOnBlur: (lockOnBlur) => set({ lockOnBlur }),
  setAutoLockSec: (autoLockSec) =>
    set((s) => ({ autoLockSec, remainingSec: s.unlocked ? autoLockSec : s.remainingSec })),
  setPendingLockAfterTransfers: (pendingLockAfterTransfers) => set({ pendingLockAfterTransfers }),

  tickCountdown: () => {
    const { unlocked, remainingSec, autoLockSec } = get();
    if (!unlocked || autoLockSec <= 0) return;
    if (remainingSec <= 1) {
      void get().lockNow(false);
      return;
    }
    set({ remainingSec: remainingSec - 1 });
  },

  markFilePickerOpened: () => set({ isFilePickerOpen: true }),
  markFilePickerClosed: () => set({ isFilePickerOpen: false }),

  lockNow: async (forceCancel = false) => {
    if (forceCancel) {
      const ts = useTransferStore.getState();
      for (const j of ts.jobs) {
        if (j.drive === 'vault' && (j.status === 'running' || j.status === 'queued' || j.status === 'paused')) {
          ts.updateJobStatus(j.id, 'cancelled');
        }
      }
      clearVaultPdfThumbFallbacks();
      clearVaultAuthedMediaCache();
      set({ unlocked: false, remainingSec: 0, pendingLockAfterTransfers: false });
    }
    try {
      await apiRequest('/api/v1/vault/lock', {
        method: 'POST',
        body: JSON.stringify({ force_cancel: Boolean(forceCancel) }),
      });
      clearVaultPdfThumbFallbacks();
      clearVaultAuthedMediaCache();
      set({ unlocked: false, remainingSec: 0, pendingLockAfterTransfers: false });
    } catch (err) {
      const msg = err instanceof Error ? err.message : '';
      if (!forceCancel && /transfer|in progress|VAULT_TRANSFER_ACTIVE/i.test(msg)) {
        return; // Keep UI unlocked to stay in sync with backend.
      }
      clearVaultPdfThumbFallbacks();
      clearVaultAuthedMediaCache();
      set({ unlocked: false, remainingSec: 0, pendingLockAfterTransfers: false });
    }
  },
}));

let blurHookBound = false;

export function bindVaultBlurAutoLock(): () => void {
  if (blurHookBound || typeof window === 'undefined') {
    return () => undefined;
  }
  blurHookBound = true;

  const maybeLock = () => {
    const st = useVaultStore.getState();
    if (st.unlocked && st.lockOnBlur && !st.isFilePickerOpen && !hasActiveVaultTransfers()) {
      void st.lockNow(false);
    }
  };

  const onVisibility = () => {
    if (document.visibilityState === 'hidden') maybeLock();
  };

  window.addEventListener('blur', maybeLock);
  document.addEventListener('visibilitychange', onVisibility);
  return () => {
    blurHookBound = false;
    window.removeEventListener('blur', maybeLock);
    document.removeEventListener('visibilitychange', onVisibility);
  };
}
