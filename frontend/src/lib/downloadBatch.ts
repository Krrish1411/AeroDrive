import { apiRequest } from './api';
import { fetchAllNodesPaginated } from '../features/trash/trashHelpers';
import { isAndroidNative } from './platform';
import { useDriveStore } from '../stores/useDriveStore';
import { useTransferStore } from '../stores/useTransferStore';
import { useUiStore } from '../stores/useUiStore';
import { SafTransfer, isCancelError, subscribeSafDownloadProgress } from './download';
import { formatUserError } from './formatUserError';
import { formatNativeTransferError } from './nativeErrorMap';
import type { DriveType, NodeDTO } from './types';

interface DesktopBatchJobSpec {
  job_id: string;
  name: string;
  size_bytes?: number;
  drive?: DriveType;
}

interface DesktopBatchResponse {
  job_id?: string;
  saved_path?: string;
  name: string;
  files: number;
  queued?: boolean;
  jobs?: DesktopBatchJobSpec[];
}

export const activeBatchChildIds = new Map<string, string>();
const inFlightBatchKeys = new Set<string>();
const desktopBatchControllers = new Map<string, AbortController>();

export function abortDesktopBatchDownload(jobId: string): boolean {
  const ctrl = desktopBatchControllers.get(jobId);
  if (!ctrl) return false;
  desktopBatchControllers.delete(jobId);
  ctrl.abort();
  return true;
}

export async function downloadBatch(
  drive: DriveType,
  nodeIds: string[],
  mode: 'zip' | 'individual',
  label: string
): Promise<string> {
  if (nodeIds.length === 0) throw new Error('No items selected');
  const activeNodeIds = new Set(
    useTransferStore
      .getState()
      .jobs.filter((j) => j.direction === 'download' && j.drive === drive && j.node_id && (j.status === 'running' || j.status === 'queued' || j.status === 'paused'))
      .map((j) => j.node_id!)
  );
  const filteredIds = nodeIds.filter((id) => !activeNodeIds.has(id));
  if (filteredIds.length === 0) {
    throw new Error('Selected items are already downloading or paused.');
  }
  const batchKey = `${drive}:${mode}:${[...filteredIds].sort().join(',')}`;
  if (inFlightBatchKeys.has(batchKey)) {
    throw new Error('This batch download is already in progress');
  }
  inFlightBatchKeys.add(batchKey);
  const effectiveNodeIds = filteredIds;
  const jobId = `dlb-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;

  if (isAndroidNative()) {
    useTransferStore.getState().addJob({
      id: jobId, name: mode === 'zip' ? `${label}.zip` : label, drive, direction: 'download',
      bytes_done: 0, bytes_total: 0, speed_bps: 0, parts_done: 0, parts_total: effectiveNodeIds.length, status: 'running',
    });
    useUiStore.getState().setTransferWidgetOpen(true);
    let dlListener: { remove: () => Promise<void> } | null = null;
    let saved = 0;
    let currentFileName = '';
    try {
      if (mode === 'zip') {
        dlListener = await subscribeSafDownloadProgress(jobId);
        const zipFileName = label.toLowerCase().endsWith('.zip') ? label : `${label}.zip`;
        const qs = new URLSearchParams({ drive, ids: effectiveNodeIds.join(','), name: zipFileName, job_id: jobId });
        const res = await SafTransfer.downloadToMediaStore({
          streamPath: `/api/v1/transfers/download-batch-zip?${qs.toString()}`,
          fileName: zipFileName, mimeType: 'application/zip', jobId,
        });
        useTransferStore.getState().updateJobStatus(jobId, 'completed');
        return `Saved ZIP to Downloads: ${res.file_name || zipFileName}`;
      }
      const byId = new Map<string, NodeDTO>(useDriveStore.getState().items.map((n) => [n.id, n]));
      if (effectiveNodeIds.some((id) => !byId.has(id))) {
        const pId = useDriveStore.getState().parentId;
        const items = await fetchAllNodesPaginated(
          `/api/v1/nodes?drive=${encodeURIComponent(drive)}&parent_id=${encodeURIComponent(pId)}`
        ).catch(() => [] as NodeDTO[]);
        for (const n of items) byId.set(n.id, n);
      }
      const selectedNodes = effectiveNodeIds.map((id) => byId.get(id)).filter((n): n is NodeDTO => !!n);
      const hasFolder = selectedNodes.some((n) => n.node_type === 'folder' || n.node_type === 'zip_folder');
      if (hasFolder) {
        throw new Error('Folders cannot be downloaded individually on Android — please choose ZIP download mode.');
      }
      const files = selectedNodes.filter((n) => n.node_type !== 'folder' && n.node_type !== 'zip_folder');
      if (files.length === 0) {
        throw new Error('No downloadable files found in selection.');
      }
      const totalBatchBytes = files.reduce((acc, f) => acc + (f.size_bytes || 0), 0);
      let completedBytes = 0;
      useTransferStore.getState().upsertProgress({
        job_id: jobId, bytes_done: 0, bytes_total: totalBatchBytes, speed_bps: 0,
        parts_done: 0, parts_total: files.length, status: 'running',
      });
      let activeFileJobId = jobId;
      dlListener = await SafTransfer.addListener('safDownloadProgress', (data) => {
        const evId = String(data?.jobId ?? data?.job_id ?? '');
        if (evId !== jobId && evId !== activeFileJobId) return;
        const cur = useTransferStore.getState().jobs.find((j) => j.id === jobId);
        if (cur?.status === 'cancelled') {
          if (activeFileJobId !== jobId) void SafTransfer.cancelDownload({ jobId: activeFileJobId }).catch(() => undefined);
          return;
        }
        const phase = typeof data?.phase === 'string' ? data.phase : undefined;
        const nextStatus = phase === 'waiting_network' ? 'paused' : (cur?.status === 'paused' ? 'paused' : 'running');
        const curDone = Number(data?.bytesDone ?? data?.bytes_done ?? 0);
        const curTotal = Number(data?.bytesTotal ?? data?.bytes_total ?? 0);
        useTransferStore.getState().upsertProgress({
          job_id: jobId, bytes_done: completedBytes + curDone,
          bytes_total: Math.max(totalBatchBytes, completedBytes + curTotal),
          speed_bps: phase === 'waiting_network' ? 0 : Number(data?.speedBps ?? data?.speed_bps ?? 0),
          phase, parts_done: saved, parts_total: files.length, status: nextStatus,
        });
      }).catch(() => null);
      for (const item of files) {
        while (
          useTransferStore.getState().queuePaused ||
          useTransferStore.getState().jobs.find((j) => j.id === jobId)?.status === 'paused'
        ) {
          if (useTransferStore.getState().jobs.find((j) => j.id === jobId)?.status === 'cancelled') return 'Download cancelled';
          await new Promise((r) => window.setTimeout(r, 300));
        }
        if (useTransferStore.getState().jobs.find((j) => j.id === jobId)?.status === 'cancelled') return 'Download cancelled';
        const fileJobId = `${jobId}-f${saved}`;
        activeFileJobId = fileJobId;
        currentFileName = item.name;
        activeBatchChildIds.set(jobId, fileJobId);
        await SafTransfer.downloadToMediaStore({
          streamPath: `/api/v1/stream/${drive}/${encodeURIComponent(item.id)}?job_id=${encodeURIComponent(fileJobId)}`, fileName: item.name, jobId: fileJobId,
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
      const rawMsg = formatNativeTransferError(err, 'Batch download failed');
      const msg = saved > 0 && currentFileName
        ? `Saved ${saved}/${effectiveNodeIds.length} files; failed on "${currentFileName}": ${rawMsg}`
        : rawMsg;
      useTransferStore.getState().updateJobStatus(jobId, 'failed', msg);
      throw new Error(msg);
    } finally {
      activeBatchChildIds.delete(jobId);
      inFlightBatchKeys.delete(batchKey);
      if (dlListener) await dlListener.remove().catch(() => undefined);
    }
  }

  if (mode === 'zip') {
    useTransferStore.getState().addJob({
      id: jobId, name: `${label}.zip`, drive, direction: 'download',
      bytes_done: 0, bytes_total: 0, speed_bps: 0, parts_done: 0, parts_total: effectiveNodeIds.length, status: 'running',
    });
    useUiStore.getState().setTransferWidgetOpen(true);
  }
  const desktopAbortCtrl = new AbortController();
  desktopBatchControllers.set(jobId, desktopAbortCtrl);
  try {
    if (useTransferStore.getState().jobs.find((j) => j.id === jobId)?.status === 'cancelled') {
      return 'Download cancelled';
    }
    const res = await apiRequest<DesktopBatchResponse>(
      '/api/v1/transfers/download-batch',
      { method: 'POST', body: JSON.stringify({ drive, node_ids: effectiveNodeIds, mode, job_id: jobId }), signal: desktopAbortCtrl.signal }
    );
    if (mode === 'individual') {
      if (res.queued && Array.isArray(res.jobs)) {
        for (const j of res.jobs) {
          useTransferStore.getState().addJob({
            id: j.job_id, name: j.name, drive: j.drive ?? drive, direction: 'download',
            bytes_done: 0, bytes_total: j.size_bytes ?? 0, speed_bps: 0,
            parts_done: 0, parts_total: 1, status: 'running',
          });
        }
        useUiStore.getState().setTransferWidgetOpen(true);
        return `Downloading ${res.jobs.length} file(s) to Downloads/AeroDrive...`;
      }
      return `Saved ${res.files} file(s) to Downloads/AeroDrive`;
    }
    if (useTransferStore.getState().jobs.find((j) => j.id === jobId)?.status === 'cancelled') {
      return 'Download cancelled';
    }
    if (res.queued) {
      return `Downloading ZIP: ${res.name}...`;
    }
    useTransferStore.getState().updateJobStatus(jobId, 'completed');
    return `Saved ZIP to Downloads/AeroDrive: ${res.name}`;
  } catch (err) {
    if (mode === 'zip') {
      if (isCancelError(err)) {
        useTransferStore.getState().updateJobStatus(jobId, 'cancelled');
        return 'Download cancelled';
      }
      const msg = formatUserError(err, 'Batch download failed');
      useTransferStore.getState().updateJobStatus(jobId, 'failed', msg);
    }
    throw err;
  } finally {
    desktopBatchControllers.delete(jobId);
    inFlightBatchKeys.delete(batchKey);
  }
}
