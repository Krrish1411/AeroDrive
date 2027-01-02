import { create } from 'zustand';
import { apiRequest, ApiError } from '../lib/api';
import { formatUserError } from '../lib/formatUserError';
import { useDriveStore } from './useDriveStore';
import { useTransferStore } from './useTransferStore';
import { useUiStore } from './useUiStore';
import { clearVaultPdfThumbFallbacks } from '../hooks/usePdfThumbFallback';
import { clearVaultAuthedMediaCache } from '../hooks/useAuthedMediaUrl';
import { clearStreamTicketCache } from '../lib/streamTickets';
import { clearExternalVaultMediaActive, isExternalVaultMediaActive } from '../features/player/openExternalMedia';

interface VaultState {
  initialized: boolean;
  unlocked: boolean;
  autoLockSec: number;
  remainingSec: number;
  lockDeadlineMs: number;
  lockOnBlur: boolean;
  suppressBlurUntil: number;
  isFilePickerOpen: boolean;
  pendingLockAfterTransfers: boolean;
  markInitialized: (initialized: boolean) => void;
  markUnlocked: (autoLockSec: number) => void;
  markLocked: () => void;
  setLockOnBlur: (enabled: boolean) => void;
  setAutoLockSec: (sec: number) => void;
  suppressBlurFor: (ms: number) => void;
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

function clearVaultClientCaches() {
  clearExternalVaultMediaActive();
  clearVaultPdfThumbFallbacks();
  clearVaultAuthedMediaCache();
  clearStreamTicketCache();
  useDriveStore.getState().clearVaultNodes();
  if (typeof window !== 'undefined') {
    window.dispatchEvent(new CustomEvent('aerodrive:vault-locked'));
  }
}

let activeLockPromise: Promise<void> | null = null;
let activeLockForce = false;

export const useVaultStore = create<VaultState>((set, get) => ({
  initialized: false,
  unlocked: false,
  autoLockSec: 120,
  remainingSec: 120,
  lockDeadlineMs: 0,
  lockOnBlur: true,
  suppressBlurUntil: 0,
  isFilePickerOpen: false,
  pendingLockAfterTransfers: false,

  markInitialized: (initialized) => set({ initialized }),
  markUnlocked: (autoLockSec) => {
    clearStreamTicketCache();
    set({
      initialized: true,
      unlocked: true,
      autoLockSec,
      remainingSec: autoLockSec,
      lockDeadlineMs: autoLockSec > 0 ? Date.now() + autoLockSec * 1000 : 0,
      pendingLockAfterTransfers: false,
    });
  },
  markLocked: () => {
    clearVaultClientCaches();
    set({ unlocked: false, remainingSec: 0, lockDeadlineMs: 0, pendingLockAfterTransfers: false });
  },
  setLockOnBlur: (lockOnBlur) => set({ lockOnBlur }),
  setAutoLockSec: (autoLockSec) =>
    set((s) => ({
      autoLockSec,
      remainingSec: s.unlocked ? autoLockSec : s.remainingSec,
      lockDeadlineMs: s.unlocked && autoLockSec > 0 ? Date.now() + autoLockSec * 1000 : 0,
    })),
  suppressBlurFor: (ms) => set({ suppressBlurUntil: Date.now() + ms }),
  setPendingLockAfterTransfers: (pendingLockAfterTransfers) => set({ pendingLockAfterTransfers }),

  tickCountdown: () => {
    const { unlocked, remainingSec, autoLockSec, lockDeadlineMs } = get();
    if (!unlocked || autoLockSec <= 0) return;
    const nextRemaining = lockDeadlineMs > 0
      ? Math.max(0, Math.ceil((lockDeadlineMs - Date.now()) / 1000))
      : Math.max(0, remainingSec - 1);
    if (nextRemaining <= 0) {
      void get().lockNow(false);
      return;
    }
    if (nextRemaining !== remainingSec) {
      set({ remainingSec: nextRemaining });
    }
  },

  markFilePickerOpened: () => set({ isFilePickerOpen: true }),
  markFilePickerClosed: () => set({ isFilePickerOpen: false }),

  lockNow: (forceCancel = false) => {
    if (activeLockPromise) {
      if (forceCancel && !activeLockForce) {
        return activeLockPromise.then(() => get().lockNow(true));
      }
      return activeLockPromise;
    }
    activeLockForce = Boolean(forceCancel);
    activeLockPromise = (async () => {
      try {
        await apiRequest('/api/v1/vault/lock', {
          method: 'POST',
          body: JSON.stringify({ force_cancel: Boolean(forceCancel) }),
        });
        if (forceCancel) {
          const ts = useTransferStore.getState();
          for (const j of ts.jobs) {
            if (j.drive === 'vault' && (j.status === 'running' || j.status === 'queued' || j.status === 'paused')) {
              ts.updateJobStatus(j.id, 'cancelled');
            }
          }
        }
        clearVaultClientCaches();
        set({ unlocked: false, remainingSec: 0, pendingLockAfterTransfers: false });
      } catch (err) {
        if (err instanceof ApiError && err.status === 409 && err.code === 'VAULT_TRANSFER_ACTIVE') {
          set({ pendingLockAfterTransfers: true });
          return;
        }
        // Never fake-lock the UI when backend lock fails; stay in sync with RAM key state.
        useUiStore.getState().showToast(formatUserError(err, 'Could not lock Vault — please retry.'));
      } finally {
        activeLockPromise = null;
        activeLockForce = false;
      }
    })();
    return activeLockPromise;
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
    if (
      st.unlocked &&
      st.lockOnBlur &&
      !st.isFilePickerOpen &&
      Date.now() >= st.suppressBlurUntil &&
      !hasActiveVaultTransfers() &&
      !isExternalVaultMediaActive()
    ) {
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
