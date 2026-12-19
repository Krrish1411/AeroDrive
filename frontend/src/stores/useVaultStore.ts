import { create } from 'zustand';
import { apiRequest } from '../lib/api';

interface VaultState {
  initialized: boolean;
  unlocked: boolean;
  autoLockSec: number;
  remainingSec: number;
  lockOnBlur: boolean;
  isFilePickerOpen: boolean;
  markInitialized: (initialized: boolean) => void;
  markUnlocked: (autoLockSec: number) => void;
  markLocked: () => void;
  setLockOnBlur: (enabled: boolean) => void;
  setAutoLockSec: (sec: number) => void;
  tickCountdown: () => void;
  markFilePickerOpened: () => void;
  markFilePickerClosed: () => void;
  lockNow: () => Promise<void>;
}

export const useVaultStore = create<VaultState>((set, get) => ({
  initialized: false,
  unlocked: false,
  autoLockSec: 120,
  remainingSec: 120,
  lockOnBlur: true,
  isFilePickerOpen: false,

  markInitialized: (initialized) => set({ initialized }),
  markUnlocked: (autoLockSec) =>
    set({ initialized: true, unlocked: true, autoLockSec, remainingSec: autoLockSec }),
  markLocked: () => set({ unlocked: false, remainingSec: 0 }),
  setLockOnBlur: (lockOnBlur) => set({ lockOnBlur }),
  setAutoLockSec: (autoLockSec) =>
    set((s) => ({ autoLockSec, remainingSec: s.unlocked ? autoLockSec : s.remainingSec })),

  tickCountdown: () => {
    const { unlocked, remainingSec, autoLockSec } = get();
    if (!unlocked || autoLockSec <= 0) return;
    if (remainingSec <= 1) {
      void get().lockNow();
      return;
    }
    set({ remainingSec: remainingSec - 1 });
  },

  markFilePickerOpened: () => set({ isFilePickerOpen: true }),
  markFilePickerClosed: () => set({ isFilePickerOpen: false }),

  lockNow: async () => {
    set({ unlocked: false, remainingSec: 0 });
    try {
      await apiRequest('/api/v1/vault/lock', { method: 'POST' });
    } catch {
      // Backend may already be locked or offline.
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
    if (st.unlocked && st.lockOnBlur && !st.isFilePickerOpen) {
      void st.lockNow();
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
