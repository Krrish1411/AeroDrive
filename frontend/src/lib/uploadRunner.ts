import { apiRequest } from './api';
import { extractImageThumbWebP, extractVideoThumbWebP } from './clientThumb';
import { useTransferStore } from '../stores/useTransferStore';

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
      const msg = err instanceof Error ? err.message : 'Bundle upload failed';
      useTransferStore.getState().updateJobStatus(jobId, 'failed', msg);
      showToast(msg);
    }
    await refreshAfter();
    return;
  }

  const apiMode = mode === 'zip_folder' ? 'zip' : 'individual';
  const folderCache = new Map<string, string>();
  const ensureSubfolders = async (relPath: string): Promise<string> => {
    const parts = relPath.split('/').filter(Boolean);
    if (parts.length <= 1) return parentId;
    let curParent = parentId;
    let acc = '';
    for (let i = 0; i < parts.length - 1; i++) {
      acc = acc ? `${acc}/${parts[i]}` : parts[i];
      const cached = folderCache.get(acc);
      if (cached) {
        curParent = cached;
        continue;
      }
      try {
        const created = await apiRequest<{ id: string }>('/api/v1/nodes/folder', {
          method: 'POST',
          body: JSON.stringify({ drive, parent_id: curParent, name: parts[i] }),
        });
        if (created?.id) {
          folderCache.set(acc, created.id);
          curParent = created.id;
        }
      } catch {
        break;
      }
    }
    return curParent;
  };

  for (const file of files) {
    while (useTransferStore.getState().queuePaused) {
      await new Promise((r) => window.setTimeout(r, 400));
    }
    const rel = (file as File & { webkitRelativePath?: string }).webkitRelativePath ?? '';
    const targetParentId = rel.includes('/') ? await ensureSubfolders(rel) : parentId;
    const jobId = `up-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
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
      status: 'running',
    });
    try {
      const form = new FormData();
      const isVideo =
        file.type.startsWith('video/') || /\.(mp4|mkv|mov|webm|avi)$/i.test(file.name);
      const isImage =
        file.type.startsWith('image/') || /\.(jpe?g|png|webp|gif|bmp|avif)$/i.test(file.name);
      if (isVideo) {
        const thumb = await extractVideoThumbWebP(file).catch(() => null);
        if (thumb) form.append('thumb_webp', thumb, 'thumb.webp');
      } else if (isImage) {
        const thumb = await extractImageThumbWebP(file).catch(() => null);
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
    } catch (err) {
      const msg = err instanceof Error ? err.message : `Upload failed: ${file.name}`;
      useTransferStore.getState().updateJobStatus(jobId, 'failed', msg);
      showToast(msg);
    }
  }
  await refreshAfter();
}
