import { apiRequest } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';
import { useDriveStore } from '../../stores/useDriveStore';
import type { DriveType } from '../../lib/types';

export interface DriveClipboard {
  mode: 'cut' | 'copy';
  ids: string[];
  drive: DriveType;
  sourceParentId?: string;
}

interface PasteOpts {
  clipboard: DriveClipboard;
  clearClipboard: () => void;
  updateClipboard?: (next: DriveClipboard | null) => void;
  clearSelection: () => void;
  showToast: (msg: string) => void;
  refresh: () => Promise<void>;
  onProgress?: (done: number, total: number) => void;
}

/**
 * Pastes cut/copied items using live Zustand drive/parentId state (avoids stale closures).
 */
export async function pasteClipboardNodes({
  clipboard,
  clearClipboard,
  updateClipboard,
  clearSelection,
  showToast,
  refresh,
  onProgress,
}: PasteOpts): Promise<void> {
  if (!clipboard || clipboard.ids.length === 0) return;

  const { parentId: targetParentId, drive: currentDrive, items: currentItems } = useDriveStore.getState();

  if (clipboard.drive !== currentDrive) {
    showToast('Cannot move items between Normal Drive and Vault');
    return;
  }

  try {
    if (clipboard.mode === 'copy') {
      await apiRequest('/api/v1/nodes/copy', {
        method: 'POST',
        body: JSON.stringify({
          drive: clipboard.drive,
          node_ids: clipboard.ids,
          target_parent_id: targetParentId,
        }),
      });
      clearSelection();
      showToast(`Copied ${clipboard.ids.length} item${clipboard.ids.length === 1 ? '' : 's'}`);
      await refresh();
      return;
    }

    const currentById = new Map(currentItems.map((n) => [n.id, n]));
    const candidates = clipboard.ids.filter((id) => {
      if (clipboard.sourceParentId && clipboard.sourceParentId === targetParentId) return false;
      const existing = currentById.get(id);
      if (existing && existing.parent_id === targetParentId) return false;
      return true;
    });

    if (candidates.length === 0) {
      clearClipboard();
      showToast('Already in this folder');
      return;
    }

    let movedCount = 0;
    let invalidMoveHit = false;
    let lastError = '';
    const failedIds: string[] = [];

    for (let i = 0; i < candidates.length; i++) {
      const id = candidates[i];
      if (id === targetParentId) {
        invalidMoveHit = true;
        failedIds.push(id);
        continue;
      }
      if (candidates.length > 3 && (i === 0 || (i + 1) % 5 === 0)) {
        onProgress?.(i + 1, candidates.length);
        showToast(`Moving ${i + 1} / ${candidates.length}...`);
      }
      try {
        await apiRequest(`/api/v1/nodes/${encodeURIComponent(id)}`, {
          method: 'PATCH',
          body: JSON.stringify({ drive: clipboard.drive, parent_id: targetParentId }),
        });
        movedCount++;
      } catch (err) {
        failedIds.push(id);
        const msg = formatUserError(err, 'Move failed');
        if (msg.includes('ERR_INVALID_MOVE') || msg.toLowerCase().includes('itself') || msg.toLowerCase().includes('descendant')) {
          invalidMoveHit = true;
        } else {
          lastError = msg;
        }
      }
    }

    if (movedCount > 0) {
      if (failedIds.length > 0) {
        updateClipboard?.({ ...clipboard, ids: failedIds });
        showToast(
          `Moved ${movedCount} of ${candidates.length} items — some failed: ${invalidMoveHit ? 'cannot move folder into itself' : lastError}`
        );
      } else {
        clearClipboard();
        showToast(`Moved ${movedCount} item${movedCount === 1 ? '' : 's'}`);
      }
      clearSelection();
      await refresh();
      return;
    }
    if (invalidMoveHit) {
      showToast('Cannot move a folder into itself');
      return;
    }
    if (lastError) {
      showToast(lastError);
    }
  } catch (err) {
    showToast(formatUserError(err, 'Paste failed'));
  }
}

export async function moveDroppedNodes(
  drive: DriveType,
  target: { id: string; name: string },
  ids: string[],
  clearSelection: () => void,
  refresh: () => Promise<void>,
  showToast: (msg: string) => void
): Promise<void> {
  const filtered = ids.filter((id) => id !== target.id);
  if (!filtered.length) return;
  const results = await Promise.allSettled(
    filtered.map((id) => apiRequest(`/api/v1/nodes/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify({ drive, parent_id: target.id }) }))
  );
  const movedCount = results.filter((r) => r.status === 'fulfilled').length;
  const failedCount = results.length - movedCount;
  if (movedCount > 0) { clearSelection(); await refresh(); }
  if (failedCount === 0) showToast(`Moved ${movedCount} item${movedCount === 1 ? '' : 's'} to "${target.name}"`);
  else if (movedCount > 0) showToast(`Moved ${movedCount} of ${results.length} items to "${target.name}" (${failedCount} failed)`);
  else {
    const firstErr = results.find((r): r is PromiseRejectedResult => r.status === 'rejected')?.reason;
    showToast(formatUserError(firstErr, 'Move failed'));
  }
}
