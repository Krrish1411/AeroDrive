import { registerPlugin } from '@capacitor/core';
import { apiRequest, buildStreamUrl, getLaunchToken } from './api';
import { isAndroidNative, isDesktopPlatform } from './platform';
import { useTransferStore } from '../stores/useTransferStore';
import { useUiStore } from '../stores/useUiStore';
import type { DriveType } from './types';

export interface SafTransferNative {
  downloadToMediaStore(opts: {
    streamPath: string;
    fileName: string;
    mimeType?: string;
    jobId?: string;
  }): Promise<{ saved_uri?: string; file_name?: string }>;
  cancelDownload(opts: { jobId: string }): Promise<{ cancelled: boolean }>;
  pickFolderWithSummary(): Promise<{ treeUri: string; name: string; fileCount: number; totalBytes: number }>;
  uploadFolderFromTreeUri(opts: {
    treeUri: string;
    drive: string;
    parentId: string;
    mode: string;
    jobId: string;
  }): Promise<{ ok: boolean }>;
  addListener(
    event: 'safUploadProgress',
    cb: (data: Record<string, unknown>) => void
  ): Promise<{ remove: () => Promise<void> }>;
}

export const SafTransfer = registerPlugin<SafTransferNative>('SafTransfer');

function isCancelError(err: unknown): boolean {
  if (!err) return false;
  if (err instanceof DOMException && err.name === 'AbortError') return true;
  const msg = err instanceof Error ? err.message : String(err);
  const code = (err as { code?: string })?.code ?? '';
  return /cancel/i.test(msg) || /cancel/i.test(code);
}

export async function runAndroidSafFolderUpload(
  dir: { path: string; name: string; fileCount: number; totalBytes: number },
  drive: DriveType,
  parentId: string,
  mode: 'individual' | 'zip_folder',
  showToast: (msg: string) => void
): Promise<void> {
  const jobId = `saf-dir-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
  useTransferStore.getState().addJob({
    id: jobId, name: dir.name, drive, direction: 'upload',
    bytes_done: 0, bytes_total: dir.totalBytes, speed_bps: 0,
    parts_done: 0, parts_total: dir.fileCount, status: 'running',
  });
  showToast(mode === 'zip_folder' ? `Packing "${dir.name}" as ZIP...` : `Uploading ${dir.fileCount} files from "${dir.name}"`);
  const listener = await SafTransfer.addListener('safUploadProgress', (data) => {
    if (String(data?.job_id ?? '') === jobId) {
      useTransferStore.getState().upsertProgress(data);
    }
  }).catch(() => null);
  try {
    await SafTransfer.uploadFolderFromTreeUri({ treeUri: dir.path, drive, parentId, mode, jobId });
    useTransferStore.getState().updateJobStatus(jobId, 'completed');
  } catch (err) {
    const msg = err instanceof Error ? err.message : 'Folder upload failed';
    useTransferStore.getState().updateJobStatus(jobId, 'failed', msg);
    throw err;
  } finally {
    if (listener) await listener.remove().catch(() => undefined);
  }
}

export async function cancelNativeDownload(jobId: string): Promise<void> {
  if (!isAndroidNative()) return;
  try {
    await SafTransfer.cancelDownload({ jobId });
  } catch {
    /* ignore */
  }
}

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
      if (isCancelError(err)) {
        useTransferStore.getState().updateJobStatus(jobId, 'cancelled');
        return 'Download cancelled';
      }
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
        jobId,
      });
      useTransferStore.getState().updateJobStatus(jobId, 'completed');
      return `Saved to Downloads: ${res.file_name || fileName}`;
    } catch (err) {
      if (isCancelError(err)) {
        useTransferStore.getState().updateJobStatus(jobId, 'cancelled');
        return 'Download cancelled';
      }
      const msg = err instanceof Error ? err.message : '';
      if (!msg.includes('mediastore_requires_android_10_plus')) {
        useTransferStore.getState().updateJobStatus(jobId, 'failed', msg || 'Download failed');
        throw err;
      }
      useTransferStore.getState().updateJobStatus(jobId, 'completed');
    }
  }

  const streamUrl = buildStreamUrl(drive, nodeId);
  const res = await fetch(streamUrl, {
    headers: { Authorization: `Bearer ${getLaunchToken()}` },
  });
  if (!res.ok) throw new Error(`Download failed (HTTP ${res.status})`);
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
        const qs = new URLSearchParams({ drive, ids: nodeIds.join(','), name: zipFileName, job_id: jobId });
        const res = await SafTransfer.downloadToMediaStore({
          streamPath: `/api/v1/transfers/download-batch-zip?${qs.toString()}`,
          fileName: zipFileName,
          mimeType: 'application/zip',
          jobId,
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
        if (useTransferStore.getState().jobs.find((j) => j.id === jobId)?.status === 'cancelled') {
          return 'Download cancelled';
        }
        const item = byId.get(id);
        if (!item || item.node_type === 'folder' || item.node_type === 'zip_folder') continue;
        await SafTransfer.downloadToMediaStore({
          streamPath: `/api/v1/stream/${drive}/${encodeURIComponent(id)}`,
          fileName: item.name,
          jobId,
        });
        saved++;
      }
      useTransferStore.getState().updateJobStatus(jobId, 'completed');
      return `Saved ${saved} file(s) to Downloads`;
    } catch (err) {
      if (isCancelError(err)) {
        useTransferStore.getState().updateJobStatus(jobId, 'cancelled');
        return 'Download cancelled';
      }
      const msg = err instanceof Error ? err.message : 'Batch download failed';
      useTransferStore.getState().updateJobStatus(jobId, 'failed', msg);
      throw err;
    }
  }
  try {
    const res = await apiRequest<{ saved_path: string; name: string; files: number }>(
      '/api/v1/transfers/download-batch',
      { method: 'POST', body: JSON.stringify({ drive, node_ids: nodeIds, mode, job_id: jobId }) }
    );
    if (useTransferStore.getState().jobs.find((j) => j.id === jobId)?.status === 'cancelled') {
      return 'Download cancelled';
    }
    useTransferStore.getState().updateJobStatus(jobId, 'completed');
    return mode === 'zip'
      ? `Saved ZIP to Downloads: ${res.name}`
      : `Saved ${res.files} file(s) to Downloads/${res.name}`;
  } catch (err) {
    if (isCancelError(err)) {
      useTransferStore.getState().updateJobStatus(jobId, 'cancelled');
      return 'Download cancelled';
    }
    const msg = err instanceof Error ? err.message : 'Batch download failed';
    useTransferStore.getState().updateJobStatus(jobId, 'failed', msg);
    throw err;
  }
}
