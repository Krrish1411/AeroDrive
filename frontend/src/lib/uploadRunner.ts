import { blake3 } from '@noble/hashes/blake3.js';
import { bytesToHex } from '@noble/hashes/utils.js';
import { apiRequest, formatBytes } from './api';
import { extractImageThumbWebP, extractPdfThumbWebP, extractVideoThumbWebP } from './clientThumb';
import { isAndroidNative } from './platform';
import { useTransferStore } from '../stores/useTransferStore';

const activeUploadJobIds = new Set<string>();
const cancelledUploadJobIds = new Set<string>();

export function markUploadJobCancelled(id: string): void {
  if (id) cancelledUploadJobIds.add(id);
}

async function computeFileBlake3Hex(file: File): Promise<string> {
  const hasher = blake3.create({});
  const chunkSize = 1024 * 1024;
  for (let offset = 0; offset < file.size; offset += chunkSize) {
    const slice = file.slice(offset, Math.min(offset + chunkSize, file.size));
    const buf = new Uint8Array(await slice.arrayBuffer());
    hasher.update(buf);
  }
  return bytesToHex(hasher.digest());
}

export interface UploadBatchParams {
  mode: 'individual' | 'zip_folder';
  files: File[];
  drive: 'normal' | 'vault';
  parentId: string;
  showToast: (msg: string) => void;
  refreshAfter: () => Promise<void>;
}

export async function runUploadBatch({
  mode,
  files,
  drive,
  parentId,
  showToast,
  refreshAfter,
}: UploadBatchParams): Promise<void> {
  if (mode === 'zip_folder' && files.length >= 1) {
    const jobId = `zip-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
    const firstRel = (files[0] as File & { webkitRelativePath?: string }).webkitRelativePath || '';
    const relRoot = firstRel.includes('/') ? firstRel.split('/')[0].trim().replace(/\.zip$/i, '') : '';
    const bundleName = relRoot || `Folder_${files.length}_files`;
    useTransferStore.getState().addJob({
      id: jobId,
      name: bundleName,
      drive,
      direction: 'upload',
      bytes_done: 0,
      bytes_total: files.reduce((a, f) => a + f.size, 0),
      speed_bps: 0,
      parts_done: 0,
      parts_total: 1,
      status: 'running',
    });
    activeUploadJobIds.add(jobId);
    try {
      const form = new FormData();
      files.forEach((f) => {
        const rawRel = (f as File & { webkitRelativePath?: string }).webkitRelativePath || f.name;
        const innerRel = relRoot && rawRel.includes('/') ? rawRel.split('/').slice(1).join('/') : rawRel;
        form.append('rel_path', innerRel || f.name);
        form.append('file', f, f.name);
      });
      await apiRequest(
        `/api/v1/transfers/upload-zip?${new URLSearchParams({ drive, parent_id: parentId, bundle_name: bundleName, client_job_id: jobId }).toString()}`,
        { method: 'POST', body: form }
      );
      useTransferStore.getState().updateJobStatus(jobId, 'completed');
    } catch (err) {
      if (useTransferStore.getState().jobs.find((j) => j.id === jobId)?.status !== 'cancelled') {
        const msg = err instanceof Error ? err.message : 'Bundle upload failed';
        useTransferStore.getState().updateJobStatus(jobId, 'failed', msg);
        showToast(msg);
      }
    } finally {
      activeUploadJobIds.delete(jobId);
    }
    await refreshAfter();
    return;
  }

  const apiMode = mode === 'zip_folder' ? 'zip' : 'individual';
  const folderCache = new Map<string, Promise<string | null>>();
  const ensureSubfolders = async (relPath: string): Promise<string> => {
    const parts = relPath.split('/').filter(Boolean);
    if (parts.length <= 1) return parentId;
    let curParent = parentId;
    let acc = '';
    for (let i = 0; i < parts.length - 1; i++) {
      acc = acc ? `${acc}/${parts[i]}` : parts[i];
      let pending = folderCache.get(acc);
      if (!pending) {
        const parentForCreate = curParent;
        const nameForCreate = parts[i];
        pending = apiRequest<{ id?: string; node?: { id?: string } }>('/api/v1/nodes/folder', {
          method: 'POST',
          body: JSON.stringify({ drive, parent_id: parentForCreate, name: nameForCreate }),
        })
          .then((created) => created?.node?.id ?? created?.id ?? null)
          .catch(() => null);
        folderCache.set(acc, pending);
      }
      const nextId = await pending;
      if (!nextId) {
        folderCache.delete(acc);
        break;
      }
      curParent = nextId;
    }
    return curParent;
  };

  // On Android WebView, snapshot small multi-file selections upfront so content:// handles do not expire mid-batch.
  const preparedFiles: File[] = isAndroidNative() && files.length > 1
    ? await Promise.all(files.map(async (f) => {
        if (f.size > 0 && f.size <= 25 * 1024 * 1024) {
          try {
            return new File([await f.arrayBuffer()], f.name, { type: f.type, lastModified: f.lastModified });
          } catch {
            return f;
          }
        }
        return f;
      }))
    : files;

  // Enqueue ALL selected files upfront so the full queue is visible immediately.
  const queueEntries = preparedFiles.map((file, idx) => {
    const jobId = `up-${Date.now()}-${idx}-${Math.random().toString(36).slice(2, 7)}`;
    useTransferStore.getState().addJob({
      id: jobId,
      name: file.name,
      drive,
      direction: 'upload',
      bytes_done: 0,
      bytes_total: file.size,
      speed_bps: 0,
      parts_done: 0,
      parts_total: 1,
      status: 'queued',
    });
    return { file, jobId };
  });

  for (const { file, jobId } of queueEntries) {
    // Wait while globally paused or while this specific job is paused; allow Cancel while paused.
    while (true) {
      const state = useTransferStore.getState();
      const job = state.jobs.find((j) => j.id === jobId);
      if (!job || job.status === 'cancelled' || cancelledUploadJobIds.has(jobId)) break;
      if (!state.queuePaused && job.status !== 'paused') break;
      await new Promise((r) => window.setTimeout(r, 300));
    }
    const postWaitJob = useTransferStore.getState().jobs.find((j) => j.id === jobId);
    if (!postWaitJob || postWaitJob.status === 'cancelled' || cancelledUploadJobIds.has(jobId)) {
      cancelledUploadJobIds.delete(jobId);
      continue;
    }

    if (activeUploadJobIds.has(jobId)) {
      continue;
    }
    const rel = (file as File & { webkitRelativePath?: string }).webkitRelativePath ?? '';
    const targetParentId = rel.includes('/') ? await ensureSubfolders(rel) : parentId;
    activeUploadJobIds.add(jobId);
    useTransferStore.getState().updateJobStatus(jobId, 'running');
    try {
      // 2-step zero-bandwidth pre-upload dedup (Normal Drive only, <= 50 MB).
      if (drive === 'normal' && file.size > 0 && file.size <= 50 * 1024 * 1024) {
        const sizeProbe = await apiRequest<{ deduped?: boolean; size_match?: boolean }>(
          '/api/v1/transfers/check-dedup',
          {
            method: 'POST',
            body: JSON.stringify({
              drive,
              parent_id: targetParentId,
              name: file.name,
              size_bytes: file.size,
            }),
          }
        ).catch(() => ({ size_match: false }));

        if (sizeProbe.size_match) {
          const blake3Hash = await computeFileBlake3Hex(file);
          const hashRes = await apiRequest<{ deduped?: boolean }>(
            '/api/v1/transfers/check-dedup',
            {
              method: 'POST',
              body: JSON.stringify({
                drive,
                parent_id: targetParentId,
                name: file.name,
                mime_type: file.type || undefined,
                size_bytes: file.size,
                blake3_hash: blake3Hash,
              }),
            }
          ).catch(() => ({ deduped: false }));
          if (hashRes.deduped) {
            useTransferStore.getState().updateJobStatus(jobId, 'deduped');
            showToast(`Saved ${formatBytes(file.size)} — instant dedup (zero upload)`);
            await refreshAfter();
            continue;
          }
        }
      }

      const form = new FormData();
      const isVideo =
        file.type.startsWith('video/') || /\.(mp4|mkv|mov|webm|avi)$/i.test(file.name);
      const isImage =
        file.type.startsWith('image/') || /\.(jpe?g|png|webp|gif|bmp|avif)$/i.test(file.name);
      const isPdf = file.type === 'application/pdf' || /\.pdf$/i.test(file.name);
      if (isVideo) {
        const thumb = await extractVideoThumbWebP(file).catch(() => null);
        if (thumb) form.append('thumb_webp', thumb, 'thumb.webp');
      } else if (isImage) {
        const thumb = await extractImageThumbWebP(file).catch(() => null);
        if (thumb) form.append('thumb_webp', thumb, 'thumb.webp');
      } else if (isPdf) {
        const thumb = await extractPdfThumbWebP(file).catch(() => null);
        if (thumb) form.append('thumb_webp', thumb, 'thumb.webp');
      }
      form.append('file', file, file.name);
      const qs = new URLSearchParams({
        drive,
        parent_id: targetParentId,
        mode: apiMode,
        name: file.name,
        size_bytes: String(file.size),
        job_id: jobId,
        client_job_id: jobId,
      });
      const res = await apiRequest<{ deduped?: boolean }>(
        `/api/v1/transfers/upload?${qs.toString()}`,
        { method: 'POST', body: form }
      );
      useTransferStore.getState().updateJobStatus(jobId, res.deduped ? 'deduped' : 'completed');
      await refreshAfter();
    } catch (err) {
      const cur = useTransferStore.getState().jobs.find((j) => j.id === jobId);
      if (cur && cur.status !== 'cancelled' && !cancelledUploadJobIds.has(jobId)) {
        const msg = err instanceof Error ? err.message : `Upload failed: ${file.name}`;
        useTransferStore.getState().updateJobStatus(jobId, 'failed', msg);
        showToast(msg);
      }
      cancelledUploadJobIds.delete(jobId);
    } finally {
      activeUploadJobIds.delete(jobId);
    }
  }
  await refreshAfter();
}
