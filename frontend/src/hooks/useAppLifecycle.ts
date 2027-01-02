import { useEffect, useRef } from 'react';
import { apiRequest, registerEngineReconnect } from '../lib/api';
import { reconnectAndroidEngine } from '../lib/androidBridge';
import { bindAndroidBackNavigation } from '../lib/androidBackNav';
import { useDriveStore } from '../stores/useDriveStore';
import { useUiStore } from '../stores/useUiStore';

interface AppLifecycleOptions {
  authStateRef: React.MutableRefObject<'checking' | 'unauthenticated' | 'authenticated'>;
  newFolderOpenRef: React.MutableRefObject<boolean>;
  closeNewFolder: () => void;
  onSessionExpired: () => void;
}

export function useAppLifecycle({
  authStateRef,
  newFolderOpenRef,
  closeNewFolder,
  onSessionExpired,
}: AppLifecycleOptions): void {
  const lastResumePullRef = useRef(0);

  useEffect(() => {
    registerEngineReconnect(reconnectAndroidEngine);
    const unbindBack = bindAndroidBackNavigation({
      closeLocalModals: () => (newFolderOpenRef.current ? (closeNewFolder(), true) : false),
    });
    const triggerResumePull = () => {
      if (authStateRef.current !== 'authenticated') return;
      if (Date.now() - lastResumePullRef.current > 30000) {
        lastResumePullRef.current = Date.now();
        void apiRequest<{ restored_nodes?: number; vault_restored?: boolean; pulled?: boolean }>(
          '/api/v1/sync/pull',
          { method: 'POST' }
        )
          .then((res) => {
            const changed =
              Boolean(res?.pulled) || (res?.restored_nodes ?? 0) > 0 || Boolean(res?.vault_restored);
            if (changed || useDriveStore.getState().items.length === 0) {
              void useDriveStore.getState().fetchNodes();
            }
          })
          .catch(() => undefined);
      }
    };
    let blurPurgeTimer: number | null = null;
    const purgeRAM = () => {
      void apiRequest('/api/v1/system/purge-ram', { method: 'POST' }).catch(() => undefined);
    };
    const onVisibility = () => {
      if (document.visibilityState === 'visible') {
        if (blurPurgeTimer !== null) {
          window.clearTimeout(blurPurgeTimer);
          blurPurgeTimer = null;
        }
        void reconnectAndroidEngine();
        triggerResumePull();
      } else {
        purgeRAM();
      }
    };
    const onWindowBlur = () => {
      if (blurPurgeTimer !== null) window.clearTimeout(blurPurgeTimer);
      blurPurgeTimer = window.setTimeout(() => {
        blurPurgeTimer = null;
        purgeRAM();
      }, 2000);
    };
    const onWindowFocus = () => {
      if (blurPurgeTimer !== null) {
        window.clearTimeout(blurPurgeTimer);
        blurPurgeTimer = null;
      }
    };
    const handleSessionExpired = () => {
      useUiStore.getState().setChannelModalOpen(false);
      onSessionExpired();
    };
    document.addEventListener('visibilitychange', onVisibility);
    window.addEventListener('blur', onWindowBlur);
    window.addEventListener('focus', onWindowFocus);
    window.addEventListener('aerodrive:session-expired', handleSessionExpired);
    return () => {
      if (blurPurgeTimer !== null) window.clearTimeout(blurPurgeTimer);
      unbindBack();
      document.removeEventListener('visibilitychange', onVisibility);
      window.removeEventListener('blur', onWindowBlur);
      window.removeEventListener('focus', onWindowFocus);
      window.removeEventListener('aerodrive:session-expired', handleSessionExpired);
    };
  }, [authStateRef, newFolderOpenRef, closeNewFolder, onSessionExpired]);
}
