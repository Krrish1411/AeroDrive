import { useVaultStore } from '../../stores/useVaultStore';
import { formatUserError } from '../../lib/formatUserError';
import type { DriveType } from '../../lib/types';

interface OpenExternalOptions {
  drive: DriveType;
  url: string;
  mime?: string;
  showToast: (msg: string) => void;
}

const EXTERNAL_PLAYER_BLUR_GRACE_MS = 120_000;
const EXTERNAL_VAULT_KEEPALIVE_MS = 2 * 60 * 60 * 1000; // matches 2h+ ticket window

let externalVaultMediaUntilMs = 0;

function emitExternalVaultMediaChange(): void {
  if (typeof window !== 'undefined') {
    window.dispatchEvent(new CustomEvent('aerodrive:external-vault-media-change'));
  }
}

export function markExternalVaultMediaActive(untilMs: number = Date.now() + EXTERNAL_VAULT_KEEPALIVE_MS): void {
  externalVaultMediaUntilMs = Math.max(externalVaultMediaUntilMs, untilMs);
  emitExternalVaultMediaChange();
}

export function isExternalVaultMediaActive(): boolean {
  return externalVaultMediaUntilMs > Date.now();
}

export function clearExternalVaultMediaActive(): void {
  if (externalVaultMediaUntilMs === 0) return;
  externalVaultMediaUntilMs = 0;
  emitExternalVaultMediaChange();
}

export async function openExternalMedia({ drive, url, mime, showToast }: OpenExternalOptions): Promise<void> {
  const closePicker = () => {
    if (drive === 'vault') useVaultStore.getState().markFilePickerClosed();
  };
  const grantBlurGrace = () => {
    if (drive === 'vault') {
      useVaultStore.getState().suppressBlurFor(EXTERNAL_PLAYER_BLUR_GRACE_MS);
      markExternalVaultMediaActive();
    }
  };
  if (drive === 'vault') useVaultStore.getState().markFilePickerOpened();

  const wailsOpen = (
    window as unknown as {
      go?: { main?: { DesktopBridge?: { OpenExternalPlayer?: (u: string) => Promise<void> } } };
    }
  ).go?.main?.DesktopBridge?.OpenExternalPlayer;

  if (typeof wailsOpen === 'function') {
    try {
      await wailsOpen(url);
      grantBlurGrace();
      showToast('Opened in external player');
    } catch (err) {
      showToast(formatUserError(err, 'No external player found (install VLC or mpv)'));
    } finally {
      closePicker();
    }
    return;
  }

  const capEB = (
    window as unknown as {
      Capacitor?: {
        Plugins?: {
          EngineBridge?: {
            openExternalMedia?: (opts: { url: string; mime?: string }) => Promise<void>;
          };
        };
      };
    }
  ).Capacitor?.Plugins?.EngineBridge?.openExternalMedia;

  if (typeof capEB === 'function') {
    try {
      await capEB({ url, mime: mime || 'video/*' });
      grantBlurGrace();
    } catch (err) {
      showToast(formatUserError(err, 'No external video player installed'));
    } finally {
      closePicker();
    }
    return;
  }

  grantBlurGrace();
  closePicker();
  window.open(url, '_blank', 'noopener,noreferrer');
}
