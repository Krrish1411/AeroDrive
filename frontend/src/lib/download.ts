import { registerPlugin } from '@capacitor/core';
import { apiRequest, buildStreamUrl, getLaunchToken } from './api';
import { isAndroidNative, isDesktopPlatform } from './platform';
import { useTransferStore } from '../stores/useTransferStore';
import { useUiStore } from '../stores/useUiStore';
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
    const jobId = `dl-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
    useTransferStore.getState().addJob({
      id: jobId,
      name: fileName,
      drive,
      direction: 'download',
      bytes_done: 0,
      bytes_total: 0,
      speed_bps: 0,
      parts_done: 0,
      parts_total: 1,
      status: 'running',
    });
    useUiStore.getState().setTransferWidgetOpen(true);
    try {
      const res = await apiRequest<{ saved_path: string; name: string }>('/api/v1/transfers/download', {
        method: 'POST',
        body: JSON.stringify({ drive, node_id: nodeId, job_id: jobId }),
      });
      useTransferStore.getState().updateJobStatus(jobId, 'completed');
      return `Saved to Downloads: ${res.name || fileName}`;
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Download failed';
      useTransferStore.getState().updateJobStatus(jobId, 'failed', msg);
      throw err;
    }
  }

  if (isAndroidNative()) {
    const jobId = `dl-a-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
    useTransferStore.getState().addJob({
      id: jobId,
      name: fileName,
      drive,
      direction: 'download',
      bytes_done: 0,
      bytes_total: 0,
      speed_bps: 0,
      parts_done: 0,
      parts_total: 1,
      status: 'running',
    });
    try {
      const res = await SafTransfer.downloadToMediaStore({
        streamPath: `/api/v1/stream/${drive}/${encodeURIComponent(nodeId)}`,
        fileName,
      });
      useTransferStore.getState().updateJobStatus(jobId, 'completed');
      return `Saved to Downloads: ${res.file_name || fileName}`;
    } catch (err) {
      const msg = err instanceof Error ? err.message : '';
      if (!msg.includes('mediastore_requires_android_10_plus')) {
        useTransferStore.getState().updateJobStatus(jobId, 'failed', msg || 'Download failed');
        throw err;
      }
      useTransferStore.getState().updateJobStatus(jobId, 'completed');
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

export async function downloadBatch(
  drive: DriveType,
  nodeIds: string[],
  mode: 'zip' | 'individual',
  label: string
): Promise<string> {
  if (nodeIds.length === 0) throw new Error('No items selected');
  const jobId = `dlb-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
  useTransferStore.getState().addJob({
    id: jobId,
    name: mode === 'zip' ? `${label}.zip` : label,
    drive,
    direction: 'download',
    bytes_done: 0,
    bytes_total: 0,
    speed_bps: 0,
    parts_done: 0,
    parts_total: nodeIds.length,
    status: 'running',
  });
  useUiStore.getState().setTransferWidgetOpen(true);
  if (isAndroidNative()) {
    try {
      if (mode === 'zip') {
        const zipFileName = label.toLowerCase().endsWith('.zip') ? label : `${label}.zip`;
        const qs = new URLSearchParams({
          drive,
          ids: nodeIds.join(','),
          name: zipFileName,
          job_id: jobId,
        });
        const res = await SafTransfer.downloadToMediaStore({
          streamPath: `/api/v1/transfers/download-batch-zip?${qs.toString()}`,
          fileName: zipFileName,
          mimeType: 'application/zip',
        });
        useTransferStore.getState().updateJobStatus(jobId, 'completed');
        return `Saved ZIP to Downloads: ${res.file_name || zipFileName}`;
      }
      const listRes = await apiRequest<{ items: { id: string; name: string; node_type: string }[] }>(
        `/api/v1/nodes?drive=${drive}&limit=500`
      );
      const byId = new Map((listRes.items ?? []).map((n) => [n.id, n]));
      let saved = 0;
      for (const id of nodeIds) {
        const item = byId.get(id);
        if (!item || item.node_type === 'folder' || item.node_type === 'zip_folder') continue;
        await SafTransfer.downloadToMediaStore({
          streamPath: `/api/v1/stream/${drive}/${encodeURIComponent(id)}`,
          fileName: item.name,
        });
        saved++;
      }
      useTransferStore.getState().updateJobStatus(jobId, 'completed');
      return `Saved ${saved} file(s) to Downloads`;
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Batch download failed';
      useTransferStore.getState().updateJobStatus(jobId, 'failed', msg);
      throw err;
    }
  }
  try {
    const res = await apiRequest<{ saved_path: string; name: string; files: number }>(
      '/api/v1/transfers/download-batch',
      {
        method: 'POST',
        body: JSON.stringify({ drive, node_ids: nodeIds, mode, job_id: jobId }),
      }
    );
    useTransferStore.getState().updateJobStatus(jobId, 'completed');
    return mode === 'zip'
      ? `Saved ZIP to Downloads: ${res.name}`
      : `Saved ${res.files} file(s) to Downloads/${res.name}`;
  } catch (err) {
    const msg = err instanceof Error ? err.message : 'Batch download failed';
    useTransferStore.getState().updateJobStatus(jobId, 'failed', msg);
    throw err;
  }
}
