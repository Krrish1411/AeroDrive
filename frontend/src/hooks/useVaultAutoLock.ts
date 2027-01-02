import { useEffect } from 'react';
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
  const tickCountdown = useVaultStore((s) => s.tickCountdown);
  const setAutoLockSec = useVaultStore((s) => s.setAutoLockSec);
  const hasActiveVaultTransfer = useTransferStore((s) => s.activeOrPausedVaultCount > 0);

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
    if (!unlocked || autoLockSec <= 0 || hasActiveVaultTransfer) return;
    let lastMediaTouch = 0;
    const id = window.setInterval(() => {
      if (isMediaActivelyPlaying() || isExternalVaultMediaActive()) {
        const now = Date.now();
        if (now - lastMediaTouch >= 45_000) {
          lastMediaTouch = now;
          void apiRequest('/api/v1/vault/keepalive', { method: 'POST' }).catch(() => undefined);
        }
        return;
      }
      tickCountdown();
    }, 1000);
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
}
