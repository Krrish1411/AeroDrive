import { apiRequest, buildStreamUrl, getLaunchToken } from './api';
import type { DriveType } from './types';

function isDesktopShell(): boolean {
  if (typeof window === 'undefined') return false;
  const w = window as unknown as Record<string, unknown>;
  return Boolean(w.__TAURI_INTERNALS__ || w.__TAURI__);
}

/**
 * Downloads a drive file reliably across Desktop (native engine save to ~/Downloads),
 * Android Capacitor, and Web browsers (Finding #19).
 */
export async function downloadDriveFile(
  drive: DriveType,
  nodeId: string,
  fileName: string
): Promise<string> {
  if (isDesktopShell()) {
    const res = await apiRequest<{ saved_path: string; name: string }>('/api/v1/transfers/download', {
      method: 'POST',
      body: JSON.stringify({ drive, node_id: nodeId }),
    });
    return `Saved to Downloads: ${res.name || fileName}`;
  }

  const streamUrl = buildStreamUrl(drive, nodeId);
  const res = await fetch(streamUrl, {
    headers: { Authorization: `Bearer ${getLaunchToken()}` },
  });
  if (!res.ok) {
    throw new Error(`Download failed (HTTP ${res.status})`);
  }
  const blob = await res.blob();
  const objUrl = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = objUrl;
  a.download = fileName;
  document.body.appendChild(a);
  a.click();
  a.remove();
  window.setTimeout(() => URL.revokeObjectURL(objUrl), 15000);
  return `Downloading ${fileName}`;
}
