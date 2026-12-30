import { registerPlugin } from '@capacitor/core';
import { apiRequest, buildStreamUrl, getLaunchToken } from './api';
import { isAndroidNative, isDesktopPlatform } from './platform';
import { useDriveStore } from '../stores/useDriveStore';
import { useTransferStore } from '../stores/useTransferStore';
import { useUiStore } from '../stores/useUiStore';
import type { DriveType, NodeDTO } from './types';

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
    event: 'safUploadProgress' | 'safDownloadProgress',
    cb: (data: Record<string, unknown>) => void
  ): Promise<{ remove: () => Promise<void> }>;
}

async function subscribeSafDownloadProgress(jobId: string): Promise<{ remove: () => Promise<void> } | null> {
  return SafTransfer.addListener('safDownloadProgress', (data) => {
    if (String(data?.jobId ?? data?.job_id ?? '') !== jobId) return;
    const cur = useTransferStore.getState().jobs.find((j) => j.id === jobId);
    if (cur?.status === 'cancelled') return;
    const phase = typeof data?.phase === 'string' ? data.phase : undefined;
    const nextStatus = phase === 'waiting_network' ? 'paused' : (cur?.status === 'paused' ? 'paused' : 'running');
    useTransferStore.getState().upsertProgress({
      job_id: jobId,
      bytes_done: Number(data?.bytesDone ?? data?.bytes_done ?? 0),
      bytes_total: Number(data?.bytesTotal ?? data?.bytes_total ?? 0),
      speed_bps: phase === 'waiting_network' ? 0 : Number(data?.speedBps ?? data?.speed_bps ?? 0),
      phase,
      status: nextStatus,
    });
  }).catch(() => null);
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
      id: jobId, name: fileName, drive, direction: 'download',
      bytes_done: 0, bytes_total: 0, speed_bps: 0, parts_done: 0, parts_total: 1, status: 'running',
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
    const sizeBytes = useDriveStore.getState().items.find((n) => n.id === nodeId)?.size_bytes ?? 0;
    useTransferStore.getState().addJob({
      id: jobId, name: fileName, drive, direction: 'download',
      bytes_done: 0, bytes_total: sizeBytes, speed_bps: 0, parts_done: 0, parts_total: 1, status: 'running',
    });
    useUiStore.getState().setTransferWidgetOpen(true);
    const dlListener = await subscribeSafDownloadProgress(jobId);
    try {
      const res = await SafTransfer.downloadToMediaStore({
        streamPath: `/api/v1/stream/${drive}/${encodeURIComponent(nodeId)}?job_id=${encodeURIComponent(jobId)}`,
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
    } finally {
      if (dlListener) await dlListener.remove().catch(() => undefined);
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
    id: jobId, name: mode === 'zip' ? `${label}.zip` : label, drive, direction: 'download',
    bytes_done: 0, bytes_total: 0, speed_bps: 0, parts_done: 0, parts_total: nodeIds.length, status: 'running',
  });
  useUiStore.getState().setTransferWidgetOpen(true);
  if (isAndroidNative()) {
    let dlListener: { remove: () => Promise<void> } | null = null;
    try {
      if (mode === 'zip') {
        dlListener = await subscribeSafDownloadProgress(jobId);
        const zipFileName = label.toLowerCase().endsWith('.zip') ? label : `${label}.zip`;
        const qs = new URLSearchParams({ drive, ids: nodeIds.join(','), name: zipFileName, job_id: jobId });
        const res = await SafTransfer.downloadToMediaStore({
          streamPath: `/api/v1/transfers/download-batch-zip?${qs.toString()}`,
          fileName: zipFileName, mimeType: 'application/zip', jobId,
        });
        useTransferStore.getState().updateJobStatus(jobId, 'completed');
        return `Saved ZIP to Downloads: ${res.file_name || zipFileName}`;
      }
      const byId = new Map<string, NodeDTO>(useDriveStore.getState().items.map((n) => [n.id, n]));
      if (nodeIds.some((id) => !byId.has(id))) {
        const pId = useDriveStore.getState().parentId;
        const res = await apiRequest<{ items: NodeDTO[] }>(
          `/api/v1/nodes?drive=${encodeURIComponent(drive)}&parent_id=${encodeURIComponent(pId)}&limit=500`
        ).catch(() => ({ items: [] as NodeDTO[] }));
        for (const n of res.items ?? []) byId.set(n.id, n);
      }
      const files = nodeIds
        .map((id) => byId.get(id))
        .filter((n): n is NodeDTO => !!n && n.node_type !== 'folder' && n.node_type !== 'zip_folder');
      const totalBatchBytes = files.reduce((acc, f) => acc + (f.size_bytes || 0), 0);
      let completedBytes = 0;
      let saved = 0;
      useTransferStore.getState().upsertProgress({
        job_id: jobId, bytes_done: 0, bytes_total: totalBatchBytes, speed_bps: 0,
        parts_done: 0, parts_total: files.length, status: 'running',
      });
      dlListener = await SafTransfer.addListener('safDownloadProgress', (data) => {
        if (String(data?.jobId ?? data?.job_id ?? '') !== jobId) return;
        const cur = useTransferStore.getState().jobs.find((j) => j.id === jobId);
        if (cur?.status === 'cancelled') return;
        const nextStatus = cur?.status === 'paused' ? 'paused' : 'running';
        const curDone = Number(data?.bytesDone ?? data?.bytes_done ?? 0);
        const curTotal = Number(data?.bytesTotal ?? data?.bytes_total ?? 0);
        useTransferStore.getState().upsertProgress({
          job_id: jobId, bytes_done: completedBytes + curDone,
          bytes_total: Math.max(totalBatchBytes, completedBytes + curTotal),
          speed_bps: Number(data?.speedBps ?? data?.speed_bps ?? 0),
          parts_done: saved, parts_total: files.length, status: nextStatus,
        });
      }).catch(() => null);
      for (const item of files) {
        while (useTransferStore.getState().queuePaused) {
          if (useTransferStore.getState().jobs.find((j) => j.id === jobId)?.status === 'cancelled') return 'Download cancelled';
          await new Promise((r) => window.setTimeout(r, 300));
        }
        if (useTransferStore.getState().jobs.find((j) => j.id === jobId)?.status === 'cancelled') return 'Download cancelled';
        await SafTransfer.downloadToMediaStore({
          streamPath: `/api/v1/stream/${drive}/${encodeURIComponent(item.id)}?job_id=${encodeURIComponent(jobId)}`, fileName: item.name, jobId,
        });
        completedBytes += item.size_bytes || 0;
        saved++;
        useTransferStore.getState().upsertProgress({
          job_id: jobId, bytes_done: completedBytes, bytes_total: Math.max(totalBatchBytes, completedBytes),
          parts_done: saved, parts_total: files.length, status: 'running',
        });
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
    } finally {
      if (dlListener) await dlListener.remove().catch(() => undefined);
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
