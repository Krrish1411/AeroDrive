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

let pasteInFlight = false;
let moveInFlight = false;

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
  if (pasteInFlight || !clipboard || clipboard.ids.length === 0) return;

  const { parentId: targetParentId, drive: currentDrive, items: currentItems } = useDriveStore.getState();

  if (clipboard.drive !== currentDrive) {
    showToast('Cannot move items between Normal Drive and Vault');
    return;
  }

  pasteInFlight = true;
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
  } finally {
    pasteInFlight = false;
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
  if (moveInFlight) return;
  const currentItems = useDriveStore.getState().items;
  const parentById = new Map(currentItems.map((n) => [n.id, n.parent_id]));
  const isLoadedDescendant = (ancestorId: string, candidateId: string): boolean => {
    let cur: string | null | undefined = candidateId;
    const seen = new Set<string>();
    while (cur && !seen.has(cur)) {
      if (cur === ancestorId) return true;
      seen.add(cur);
      cur = parentById.get(cur);
    }
    return false;
  };
  const filtered = Array.from(new Set(ids)).filter((id) => id !== target.id && !isLoadedDescendant(id, target.id));
  if (!filtered.length) return;
  moveInFlight = true;
  try {
    const movedIds: string[] = [];
    let firstErr: unknown = null;
    let failedCount = 0;
    for (const id of filtered) {
      try {
        await apiRequest(`/api/v1/nodes/${encodeURIComponent(id)}`, {
          method: 'PATCH',
          body: JSON.stringify({ drive, parent_id: target.id }),
        });
        movedIds.push(id);
      } catch (err) {
        failedCount++;
        if (firstErr === null) firstErr = err;
      }
    }
    const movedCount = movedIds.length;
    if (movedCount > 0) {
      const { clipboard, setClipboard } = useDriveStore.getState();
      if (clipboard && clipboard.mode === 'cut' && clipboard.drive === drive) {
        const movedSet = new Set(movedIds);
        const remaining = clipboard.ids.filter((cid) => !movedSet.has(cid));
        if (remaining.length !== clipboard.ids.length) {
          setClipboard(remaining.length > 0 ? { ...clipboard, ids: remaining } : null);
        }
      }
      clearSelection();
      await refresh();
    }
    if (failedCount === 0) showToast(`Moved ${movedCount} item${movedCount === 1 ? '' : 's'} to "${target.name}"`);
    else if (movedCount > 0) showToast(`Moved ${movedCount} of ${filtered.length} items to "${target.name}" (${failedCount} failed)`);
    else showToast(formatUserError(firstErr, 'Move failed'));
  } finally {
    moveInFlight = false;
  }
}
