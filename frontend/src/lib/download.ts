import { registerPlugin } from '@capacitor/core';
import { apiRequest } from './api';
import { buildTicketedStreamUrl, fetchStreamTicket } from './streamTickets';
import { isAndroidNative, isDesktopPlatform } from './platform';
import { formatNativeTransferError } from './nativeErrorMap';
import { formatUserError } from './formatUserError';
import { useDriveStore } from '../stores/useDriveStore';
import { useTransferStore } from '../stores/useTransferStore';
import { useUiStore } from '../stores/useUiStore';
import type { DriveType } from './types';

export { downloadBatch } from './downloadBatch';

export interface SafTransferNative {
  downloadToMediaStore(opts: {
    streamPath: string;
    fileName: string;
    mimeType?: string;
    jobId?: string;
  }): Promise<{ saved_uri?: string; file_name?: string }>;
  cancelUpload(opts: { jobId: string }): Promise<{ cancelled: boolean }>;
  cancelDownload(opts: { jobId: string }): Promise<{ cancelled: boolean }>;
  pickFolderWithSummary(): Promise<{ treeUri: string; name: string; fileCount: number; totalBytes: number }>;
  releaseTreeUri(opts: { treeUri: string }): Promise<{ released: boolean }>;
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

export const SafTransfer = registerPlugin<SafTransferNative>('SafTransfer');

export async function subscribeSafDownloadProgress(jobId: string): Promise<{ remove: () => Promise<void> } | null> {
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

export function isCancelError(err: unknown): boolean {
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
    const rawMsg = err instanceof Error ? err.message : '';
    const isCancel = /cancel/i.test(rawMsg);
    useTransferStore.getState().updateJobStatus(jobId, isCancel ? 'cancelled' : 'failed', isCancel ? undefined : formatUserError(err, 'Folder upload failed'));
    throw err;
  } finally {
    if (listener) await listener.remove().catch(() => undefined);
  }
}

export async function cancelNativeUpload(jobId: string): Promise<void> {
  if (!isAndroidNative()) return;
  try {
    await SafTransfer.cancelUpload({ jobId });
  } catch {
    /* ignore */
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
 * - Desktop (Wails): streams directly to ~/Downloads via Go backend (async 202)
 * - Android 10+ (Capacitor): streams directly to MediaStore Downloads via SafTransferPlugin
 * - Web / Android <10 fallback: authenticated fetch + blob anchor
 */
const activeDownloadKeys = new Set<string>();

export async function downloadDriveFile(
  drive: DriveType,
  nodeId: string,
  fileName: string
): Promise<string> {
  const dlKey = `${drive}:${nodeId}`;
  const hasActiveJob = useTransferStore
    .getState()
    .jobs.some(
      (j) =>
        j.direction === 'download' &&
        j.drive === drive &&
        j.node_id === nodeId &&
        (j.status === 'running' || j.status === 'queued' || j.status === 'paused')
    );
  if (activeDownloadKeys.has(dlKey) || hasActiveJob) {
    return `Already downloading ${fileName}...`;
  }
  activeDownloadKeys.add(dlKey);
  let delayCooldown = false;
  try {
  if (isDesktopPlatform()) {
    const jobId = `dl-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
    useTransferStore.getState().addJob({
      id: jobId, node_id: nodeId, name: fileName, drive, direction: 'download',
      bytes_done: 0, bytes_total: 0, speed_bps: 0, parts_done: 0, parts_total: 1, status: 'running',
    });
    useUiStore.getState().setTransferWidgetOpen(true);
    try {
      const res = await apiRequest<{ saved_path: string; name: string; queued?: boolean }>('/api/v1/transfers/download', {
        method: 'POST',
        body: JSON.stringify({ drive, node_id: nodeId, job_id: jobId }),
      });
      if (res.queued) {
        return `Downloading ${res.name || fileName}...`;
      }
      useTransferStore.getState().updateJobStatus(jobId, 'completed');
      return `Saved to Downloads: ${res.name || fileName}`;
    } catch (err) {
      if (isCancelError(err)) {
        useTransferStore.getState().updateJobStatus(jobId, 'cancelled');
        return 'Download cancelled';
      }
      const msg = formatUserError(err, 'Download failed');
      useTransferStore.getState().updateJobStatus(jobId, 'failed', msg);
      throw err;
    }
  }

  if (isAndroidNative()) {
    const jobId = `dl-a-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
    const sizeBytes = useDriveStore.getState().items.find((n) => n.id === nodeId)?.size_bytes ?? 0;
    useTransferStore.getState().addJob({
      id: jobId, node_id: nodeId, name: fileName, drive, direction: 'download',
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
      const msg = formatNativeTransferError(err, 'Download failed');
      useTransferStore.getState().updateJobStatus(jobId, 'failed', msg);
      throw new Error(msg);
    } finally {
      if (dlListener) await dlListener.remove().catch(() => undefined);
    }
  }

  const ticket = await fetchStreamTicket(drive, nodeId, 'external');
  const ticketUrl = buildTicketedStreamUrl(drive, nodeId, ticket);
  const a = document.createElement('a');
  a.href = ticketUrl;
  a.download = fileName;
  a.rel = 'noopener noreferrer';
  document.body.appendChild(a);
  a.click();
  a.remove();
  delayCooldown = true;
  setTimeout(() => activeDownloadKeys.delete(dlKey), 1500);
  return `Downloading ${fileName}`;
  } finally {
    if (!delayCooldown) activeDownloadKeys.delete(dlKey);
  }
}
