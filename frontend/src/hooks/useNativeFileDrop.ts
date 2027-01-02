import { useEffect, useRef, useState } from 'react';
import { apiRequest } from '../lib/api';
import { formatUserError } from '../lib/formatUserError';
import type { DriveType } from '../lib/types';

interface UseNativeFileDropOpts {
  drive: DriveType;
  parentId: string;
  canDrop: boolean;
  showToast: (msg: string) => void;
  refreshAfter: () => void;
  onDropFolder?: (dir: { path: string; name: string; fileCount: number; totalBytes: number }) => void;
  onDropFolders?: (dirs: Array<{ path: string; name: string; fileCount: number; totalBytes: number }>, looseFiles: string[]) => void;
}

export function isExternalFileDrag(dt: DataTransfer | null): boolean {
  if (!dt) return false;
  const types = Array.from(dt.types ?? []);
  if (types.includes('application/x-aerodrive-nodes')) return false;
  return (
    types.includes('Files') ||
    types.includes('text/uri-list') ||
    types.includes('application/x-moz-file') ||
    types.length === 0
  );
}

/**
 * Prevents WebKitGTK/browser navigation on arbitrary dropped files (.html, .pdf, images),
 * tracks window-level external drag overlay state (including Wails/GTK empty dataTransfer.types),
 * and forwards Wails native OS file drops directly to /api/v1/transfers/upload-local-paths.
 */
export function useNativeFileDrop({
  drive,
  parentId,
  canDrop,
  showToast,
  refreshAfter,
  onDropFolder,
  onDropFolders,
}: UseNativeFileDropOpts): boolean {
  const [fileDropActive, setFileDropActive] = useState(false);
  const depthRef = useRef(0);

  useEffect(() => {
    const syncWailsClass = () => {
      const hasActive = Boolean(document.querySelector('.wails-drop-target-active'));
      if (hasActive && canDrop) setFileDropActive(true);
      else if (!hasActive && depthRef.current === 0) setFileDropActive(false);
    };
    const obs = new MutationObserver(syncWailsClass);
    obs.observe(document.documentElement, { attributes: true, attributeFilter: ['class'], subtree: true });
    return () => obs.disconnect();
  }, [canDrop]);

  useEffect(() => {
    let safetyTimer: number | null = null;
    const clearSafety = () => {
      if (safetyTimer !== null) {
        window.clearTimeout(safetyTimer);
        safetyTimer = null;
      }
    };
    const resetOverlay = () => {
      clearSafety();
      depthRef.current = 0;
      setFileDropActive(false);
    };
    const bumpSafety = () => {
      clearSafety();
      safetyTimer = window.setTimeout(() => {
        if (!document.querySelector('.wails-drop-target-active')) {
          depthRef.current = 0;
          setFileDropActive(false);
        }
      }, 2500);
    };
    const onEnter = (e: DragEvent) => {
      if (!canDrop || !isExternalFileDrag(e.dataTransfer)) return;
      e.preventDefault();
      depthRef.current += 1;
      setFileDropActive(true);
      bumpSafety();
    };
    const onOver = (e: DragEvent) => {
      e.preventDefault();
      if (canDrop && isExternalFileDrag(e.dataTransfer) && e.dataTransfer) {
        e.dataTransfer.dropEffect = 'copy';
        setFileDropActive(true);
        bumpSafety();
      }
    };
    const onLeave = (e: DragEvent) => {
      if (!canDrop || !isExternalFileDrag(e.dataTransfer)) return;
      if (e.relatedTarget === null) {
        resetOverlay();
        return;
      }
      depthRef.current = Math.max(0, depthRef.current - 1);
      if (depthRef.current === 0) resetOverlay();
    };
    const onDrop = (e: DragEvent) => {
      e.preventDefault();
      resetOverlay();
    };
    window.addEventListener('dragenter', onEnter);
    window.addEventListener('dragover', onOver);
    window.addEventListener('dragleave', onLeave);
    window.addEventListener('drop', onDrop);
    window.addEventListener('dragend', resetOverlay);
    window.addEventListener('blur', resetOverlay);
    return () => {
      clearSafety();
      window.removeEventListener('dragenter', onEnter);
      window.removeEventListener('dragover', onOver);
      window.removeEventListener('dragleave', onLeave);
      window.removeEventListener('drop', onDrop);
      window.removeEventListener('dragend', resetOverlay);
      window.removeEventListener('blur', resetOverlay);
    };
  }, [canDrop]);

  useEffect(() => {
    const rt = (window as unknown as {
      runtime?: {
        EventsOn?: (event: string, cb: (data: unknown) => void) => () => void;
      };
    }).runtime;
    if (typeof rt?.EventsOn !== 'function') return;

    return rt.EventsOn('aerodrive:native-file-drop', (payload) => {
      depthRef.current = 0;
      setFileDropActive(false);
      if (!canDrop) return;
      const paths = Array.isArray(payload)
        ? payload.filter((p): p is string => typeof p === 'string' && p.length > 0)
        : [];
      if (paths.length === 0) return;
      void apiRequest<{
        has_dirs?: boolean;
        first_dir_path?: string;
        first_dir_name?: string;
        file_count: number;
        total_bytes: number;
        dirs?: Array<{ path: string; name: string; file_count: number; total_bytes: number }>;
        loose_files?: string[];
      }>('/api/v1/transfers/inspect-local-paths', {
        method: 'POST',
        body: JSON.stringify({ paths }),
      })
        .then(async (insp) => {
          const dirs = insp.dirs ?? [];
          const looseFiles = insp.loose_files ?? [];
          if (dirs.length === 1 && looseFiles.length === 0 && onDropFolder) {
            onDropFolder({
              path: dirs[0].path,
              name: dirs[0].name || dirs[0].path,
              fileCount: dirs[0].file_count,
              totalBytes: dirs[0].total_bytes,
            });
            return;
          }
          if (dirs.length > 1 || (dirs.length >= 1 && looseFiles.length > 0)) {
            const mapped = dirs.map((d) => ({
              path: d.path,
              name: d.name || d.path,
              fileCount: d.file_count,
              totalBytes: d.total_bytes,
            }));
            if (onDropFolders) {
              onDropFolders(mapped, looseFiles);
              return;
            }
            if (onDropFolder && mapped[0]) {
              const skippedCount = Math.max(0, mapped.length - 1) + looseFiles.length;
              if (skippedCount > 0) {
                showToast(`Opened "${mapped[0].name}" — ${skippedCount} extra dropped item${skippedCount === 1 ? '' : 's'} skipped.`);
              }
              onDropFolder(mapped[0]);
              return;
            }
          }
          if (insp.has_dirs && insp.first_dir_path && onDropFolder) {
            onDropFolder({
              path: insp.first_dir_path,
              name: insp.first_dir_name || insp.first_dir_path,
              fileCount: insp.file_count,
              totalBytes: insp.total_bytes,
            });
            return;
          }
          const res = await apiRequest<{ queued_files: number }>('/api/v1/transfers/upload-local-paths', {
            method: 'POST',
            body: JSON.stringify({ drive, parent_id: parentId, paths }),
          });
          showToast(`Queued ${res.queued_files} dropped file${res.queued_files === 1 ? '' : 's'} for upload`);
          refreshAfter();
        })
        .catch((err) => {
          showToast(formatUserError(err, 'Native file drop upload failed'));
        });
    });
  }, [drive, parentId, canDrop, showToast, refreshAfter, onDropFolder, onDropFolders]);

  return fileDropActive;
}
