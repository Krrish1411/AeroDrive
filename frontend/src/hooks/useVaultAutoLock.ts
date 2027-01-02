import { useEffect, useRef } from 'react';
import { apiRequest } from '../lib/api';
import { isExternalVaultMediaActive } from '../features/player/openExternalMedia';
import { useTransferStore } from '../stores/useTransferStore';
import { useVaultStore } from '../stores/useVaultStore';

function isMediaActivelyPlaying(): boolean {
  const els = document.querySelectorAll('video, audio');
  for (const el of els) {
    const media = el as HTMLMediaElement;
    const isVaultMedia =
      el.getAttribute('data-aero-drive') === 'vault' ||
      media.currentSrc.includes('/api/v1/stream/vault/') ||
      media.src.includes('/api/v1/stream/vault/');
    if (isVaultMedia && !media.paused && !media.ended) return true;
  }
  return false;
}

export function useVaultAutoLock(): void {
  const unlocked = useVaultStore((s) => s.unlocked);
  const autoLockSec = useVaultStore((s) => s.autoLockSec);
  const hasAutoLock = useVaultStore((s) => s.autoLockSec > 0);
  const tickCountdown = useVaultStore((s) => s.tickCountdown);
  const setAutoLockSec = useVaultStore((s) => s.setAutoLockSec);
  const hasActiveVaultTransfer = useTransferStore((s) => s.activeOrPausedVaultCount > 0);

  const autoLockSecRef = useRef(autoLockSec);
  autoLockSecRef.current = autoLockSec;
  const lastMediaTouchRef = useRef(0);
  const lastResetRef = useRef(0);
  const lastBackendTouchRef = useRef(0);

  useEffect(() => {
    if (!unlocked || (!hasActiveVaultTransfer && !isExternalVaultMediaActive())) return;
    const sendKeepalive = () => {
      if (!hasActiveVaultTransfer && !isExternalVaultMediaActive()) return;
      void apiRequest('/api/v1/vault/keepalive', { method: 'POST' }).catch(() => undefined);
    };
    sendKeepalive();
    const id = window.setInterval(sendKeepalive, 45_000);
    return () => window.clearInterval(id);
  }, [unlocked, hasActiveVaultTransfer]);

  useEffect(() => {
    if (!unlocked || !hasAutoLock || hasActiveVaultTransfer) return;
    const id = window.setInterval(() => {
      if (isMediaActivelyPlaying() || isExternalVaultMediaActive()) {
        const now = Date.now();
        if (now - lastMediaTouchRef.current >= 45_000) {
          lastMediaTouchRef.current = now;
          void apiRequest('/api/v1/vault/keepalive', { method: 'POST' }).catch(() => undefined);
        }
        return;
      }
      tickCountdown();
    }, 1000);
    return () => window.clearInterval(id);
  }, [unlocked, hasAutoLock, hasActiveVaultTransfer, tickCountdown]);

  useEffect(() => {
    if (!unlocked || !hasAutoLock) return;
    const onActivity = () => {
      const now = Date.now();
      if (now - lastResetRef.current < 1000) return;
      lastResetRef.current = now;
      if (autoLockSecRef.current > 0) setAutoLockSec(autoLockSecRef.current);
      if (now - lastBackendTouchRef.current >= 30_000) {
        lastBackendTouchRef.current = now;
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
  }, [unlocked, hasAutoLock, setAutoLockSec]);
}
