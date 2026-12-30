import { registerPlugin } from '@capacitor/core';
import { isAndroidNative, isDesktopPlatform } from './platform';

interface EngineBridgeExt {
  openExternalUrl(opts: { url: string }): Promise<{ opened: boolean }>;
  downloadApkUpdate(opts: { url: string; fileName?: string }): Promise<{ enqueued: boolean; downloadId: number }>;
}
const EngineBridge = registerPlugin<EngineBridgeExt>('EngineBridge');

export async function openExternalUrl(url: string): Promise<void> {
  const clean = url.trim();
  if (!/^https?:\/\//i.test(clean)) return;
  if (isAndroidNative()) {
    try {
      await EngineBridge.openExternalUrl({ url: clean });
      return;
    } catch { /* fallback below */ }
  }
  if (isDesktopPlatform()) {
    const w = window as unknown as { go?: { main?: { DesktopBridge?: { OpenExternalURL?: (u: string) => Promise<void> } } } };
    if (w.go?.main?.DesktopBridge?.OpenExternalURL) {
      await w.go.main.DesktopBridge.OpenExternalURL(clean);
      return;
    }
  }
  window.open(clean, '_blank', 'noopener,noreferrer');
}

export async function downloadAndroidApkUpdate(url: string, fileName?: string): Promise<boolean> {
  const clean = url.trim();
  if (!isAndroidNative() || !/^https:\/\//i.test(clean)) return false;
  try {
    const res = await EngineBridge.downloadApkUpdate({ url: clean, fileName });
    return res?.enqueued === true;
  } catch {
    return false;
  }
}
