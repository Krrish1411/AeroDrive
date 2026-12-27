import { useEffect } from 'react';
import { apiRequest } from '../lib/api';
import type { DriveType } from '../lib/types';

interface UseNativeFileDropOpts {
  drive: DriveType;
  parentId: string;
  canDrop: boolean;
  showToast: (msg: string) => void;
  refreshAfter: () => void;
}

/**
 * Prevents WebKitGTK/browser navigation on arbitrary dropped files (.html, .pdf, images)
 * and forwards Wails native OS file drops directly to /api/v1/transfers/upload-local-paths.
 */
export function useNativeFileDrop({
  drive,
  parentId,
  canDrop,
  showToast,
  refreshAfter,
}: UseNativeFileDropOpts): void {
  useEffect(() => {
    const prevent = (e: DragEvent) => {
      e.preventDefault();
    };
    window.addEventListener('dragover', prevent);
    window.addEventListener('drop', prevent);
    return () => {
      window.removeEventListener('dragover', prevent);
      window.removeEventListener('drop', prevent);
    };
  }, []);

  useEffect(() => {
    const rt = (window as unknown as {
      runtime?: {
        EventsOn?: (event: string, cb: (data: unknown) => void) => () => void;
      };
    }).runtime;
    if (typeof rt?.EventsOn !== 'function') return;

    return rt.EventsOn('aerodrive:native-file-drop', (payload) => {
      if (!canDrop) return;
      const paths = Array.isArray(payload)
        ? payload.filter((p): p is string => typeof p === 'string' && p.length > 0)
        : [];
      if (paths.length === 0) return;
      void apiRequest<{ queued_files: number }>('/api/v1/transfers/upload-local-paths', {
        method: 'POST',
        body: JSON.stringify({ drive, parent_id: parentId, paths }),
      })
        .then((res) => {
          showToast(`Queued ${res.queued_files} dropped file${res.queued_files === 1 ? '' : 's'} for upload`);
          refreshAfter();
        })
        .catch((err) => {
          showToast(err instanceof Error ? err.message : 'Native file drop upload failed');
        });
    });
  }, [drive, parentId, canDrop, showToast, refreshAfter]);
}
