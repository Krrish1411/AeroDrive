import { registerPlugin } from '@capacitor/core';
import { apiRequest, buildStreamUrl, getLaunchToken } from './api';
import { isAndroidNative, isDesktopPlatform } from './platform';
import type { DriveType } from './types';

interface SafTransferNative {
  downloadToMediaStore(opts: {
    streamPath: string;
    fileName: string;
    mimeType?: string;
  }): Promise<{ saved_uri?: string; file_name?: string }>;
}

const SafTransfer = registerPlugin<SafTransferNative>('SafTransfer');

/**
 * Downloads a drive file without WebView RAM bloat:
 * - Desktop (Wails): streams directly to ~/Downloads via Go backend
 * - Android 10+ (Capacitor): streams directly to MediaStore Downloads via SafTransferPlugin
 * - Web / Android <10 fallback: authenticated fetch + blob anchor
 */
export async function downloadDriveFile(
  drive: DriveType,
  nodeId: string,
  fileName: string
): Promise<string> {
  if (isDesktopPlatform()) {
    const res = await apiRequest<{ saved_path: string; name: string }>('/api/v1/transfers/download', {
      method: 'POST',
      body: JSON.stringify({ drive, node_id: nodeId }),
    });
    return `Saved to Downloads: ${res.name || fileName}`;
  }

  if (isAndroidNative()) {
    try {
      const res = await SafTransfer.downloadToMediaStore({
        streamPath: `/api/v1/stream/${drive}/${encodeURIComponent(nodeId)}`,
        fileName,
      });
      return `Saved to Downloads: ${res.file_name || fileName}`;
    } catch (err) {
      const msg = err instanceof Error ? err.message : '';
      if (!msg.includes('mediastore_requires_android_10_plus')) {
        throw err;
      }
      // Fall through to browser blob download on Android 9 and below.
    }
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
