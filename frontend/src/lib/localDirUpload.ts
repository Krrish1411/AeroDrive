import { apiRequest } from './api';
import { runAndroidSafFolderUpload } from './download';
import { isAndroidNative } from './platform';
import type { DriveType } from './types';
import type { PendingLocalDir } from '../stores/useUiStore';

export async function runLocalDirsUpload(
  dirs: PendingLocalDir[],
  looseFiles: string[],
  drive: DriveType,
  parentId: string,
  mode: 'individual' | 'zip_folder',
  showToast: (msg: string) => void
): Promise<void> {
  if (dirs.length === 1 && dirs[0].path.startsWith('content://') && isAndroidNative()) {
    await runAndroidSafFolderUpload(dirs[0], drive, parentId, mode, showToast);
    return;
  }
  const results = await Promise.allSettled(
    dirs.map((d) =>
      apiRequest('/api/v1/transfers/upload-local-dir', {
        method: 'POST',
        body: JSON.stringify({ drive, parent_id: parentId, dir_path: d.path, mode }),
      })
    )
  );
  const okDirs = results.filter((r) => r.status === 'fulfilled').length;
  const failedDirs = results.length - okDirs;
  if (looseFiles.length > 0) {
    await apiRequest('/api/v1/transfers/upload-local-paths', {
      method: 'POST',
      body: JSON.stringify({ drive, parent_id: parentId, paths: looseFiles }),
    });
  }
  const extra = looseFiles.length > 0 ? ` + ${looseFiles.length} file${looseFiles.length === 1 ? '' : 's'}` : '';
  if (failedDirs > 0) {
    showToast(`Queued ${okDirs}/${dirs.length} folder${dirs.length === 1 ? '' : 's'}${extra} (${failedDirs} failed).`);
  } else if (mode === 'zip_folder') {
    showToast(`Bundling ${okDirs} folder${okDirs === 1 ? '' : 's'}${extra} as Virtual ZIP...`);
  } else {
    showToast(`Uploading ${okDirs} folder${okDirs === 1 ? '' : 's'}${extra} individually...`);
  }
}
