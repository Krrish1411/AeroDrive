import { useVaultStore } from '../../stores/useVaultStore';
import type { DriveType } from '../../lib/types';

interface OpenExternalOptions {
  drive: DriveType;
  url: string;
  mime?: string;
  showToast: (msg: string) => void;
}

const EXTERNAL_PLAYER_BLUR_GRACE_MS = 120_000;

export async function openExternalMedia({ drive, url, mime, showToast }: OpenExternalOptions): Promise<void> {
  const closePicker = () => {
    if (drive === 'vault') useVaultStore.getState().markFilePickerClosed();
  };
  const grantBlurGrace = () => {
    if (drive === 'vault') useVaultStore.getState().suppressBlurFor(EXTERNAL_PLAYER_BLUR_GRACE_MS);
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
      showToast(err instanceof Error ? err.message : 'No external player found (install VLC or mpv)');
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
      showToast(err instanceof Error ? err.message : 'No external video player installed');
    } finally {
      closePicker();
    }
    return;
  }

  grantBlurGrace();
  closePicker();
  window.open(url, '_blank', 'noopener,noreferrer');
}
