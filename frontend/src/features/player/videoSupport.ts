export interface MediaSupportInfo {
  os: string;
  has_external_player: boolean;
  external_player: string;
  has_inline_h264: boolean;
  hint: string;
}

export const SPEEDS = [0.75, 1, 1.25, 1.5, 2];
export const EXT_PREF_KEY = 'aerodrive_desktop_external_video';
export const AUTO_EXT_KEY = 'aerodrive_desktop_auto_launch_video';

let cachedMediaSupport: MediaSupportInfo | null = null;

export function getCachedMediaSupport(): MediaSupportInfo | null {
  return cachedMediaSupport;
}

export function getDesktopMediaProbe(): (() => Promise<MediaSupportInfo>) | undefined {
  return (window as unknown as {
    go?: { main?: { DesktopBridge?: { ProbeMediaSupport?: () => Promise<MediaSupportInfo> } } };
  }).go?.main?.DesktopBridge?.ProbeMediaSupport;
}

export function hasDesktopBridge(): boolean {
  return typeof getDesktopMediaProbe() === 'function';
}

export async function probeMediaSupportOnce(): Promise<MediaSupportInfo | null> {
  if (cachedMediaSupport) return cachedMediaSupport;
  const probe = getDesktopMediaProbe();
  if (typeof probe !== 'function') return null;
  try {
    const info = await probe();
    cachedMediaSupport = info;
    return info;
  } catch {
    return null;
  }
}
