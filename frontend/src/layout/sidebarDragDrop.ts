import { apiRequest } from '../lib/api';
import { formatUserError } from '../lib/formatUserError';
import { useDriveStore } from '../stores/useDriveStore';
import { useUiStore } from '../stores/useUiStore';

export const NODE_DRAG_MIME = 'application/x-aerodrive-nodes';

export function hasNodeDragType(dt: DataTransfer): boolean {
  return Array.from(dt.types).includes(NODE_DRAG_MIME);
}

export function readDraggedNodeIds(dt: DataTransfer): string[] {
  const raw = dt.getData(NODE_DRAG_MIME);
  if (!raw) return [];
  try {
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed) ? parsed.filter((x): x is string => typeof x === 'string' && x.length > 0) : [];
  } catch {
    return [];
  }
}

export async function dropNodesToRoot(dt: DataTransfer, targetDrive: 'normal' | 'vault'): Promise<void> {
  const ids = readDraggedNodeIds(dt);
  if (ids.length === 0) return;
  const { drive, fetchNodes, clearSelection } = useDriveStore.getState();
  const { showToast } = useUiStore.getState();
  if (drive !== targetDrive) {
    showToast('Cannot move items between Normal Drive and Vault.');
    return;
  }
  const rootParentId = targetDrive === 'vault' ? 'vault_root' : 'root';
  try {
    const results = await Promise.allSettled(
      ids.map((id) =>
        apiRequest(`/api/v1/nodes/${encodeURIComponent(id)}`, {
          method: 'PATCH',
          body: JSON.stringify({ drive: targetDrive, parent_id: rootParentId }),
        })
      )
    );
    const failed = results.filter((r): r is PromiseRejectedResult => r.status === 'rejected');
    const moved = ids.length - failed.length;
    if (moved > 0) {
      clearSelection();
      await fetchNodes();
    }
    if (failed.length > 0 && moved === 0) {
      showToast(formatUserError(failed[0].reason, 'Move to root failed'));
      return;
    }
    if (failed.length > 0) {
      showToast(`Moved ${moved} of ${ids.length} items to root; ${failed.length} failed.`);
      return;
    }
    showToast(`Moved ${moved} item${moved === 1 ? '' : 's'} to root`);
  } catch (err) {
    showToast(formatUserError(err, 'Move to root failed'));
  }
}

export async function dropNodesToTrash(dt: DataTransfer): Promise<void> {
  const ids = readDraggedNodeIds(dt);
  if (ids.length === 0) return;
  const { drive, fetchNodes, fetchStats, clearSelection } = useDriveStore.getState();
  const { showToast } = useUiStore.getState();
  try {
    await apiRequest('/api/v1/nodes/trash', {
      method: 'POST',
      body: JSON.stringify({ drive, node_ids: ids }),
    });
    clearSelection();
    showToast(`Moved ${ids.length} item${ids.length === 1 ? '' : 's'} to Trash`);
    await Promise.all([fetchNodes(), fetchStats()]);
  } catch (err) {
    showToast(formatUserError(err, 'Move to Trash failed'));
  }
}
