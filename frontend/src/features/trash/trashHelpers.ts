import { apiRequest } from '../../lib/api';
import type { DriveType, NodeDTO } from '../../lib/types';

export async function fetchAllNodesPaginated(baseQuery: string, pageSize = 500): Promise<NodeDTO[]> {
  const all: NodeDTO[] = [];
  const seen = new Set<string>();
  let offset = 0;
  const sep = baseQuery.includes('?') ? '&' : '?';
  for (;;) {
    const res = await apiRequest<{ items: NodeDTO[]; total_count?: number }>(
      `${baseQuery}${sep}limit=${pageSize}&offset=${offset}`
    );
    const batch = res.items ?? [];
    for (const item of batch) {
      if (!seen.has(item.id)) {
        seen.add(item.id);
        all.push(item);
      }
    }
    if (batch.length < pageSize || (typeof res.total_count === 'number' && all.length >= res.total_count)) {
      break;
    }
    offset += batch.length;
  }
  return all;
}

export function buildTrashTree(items: NodeDTO[], currentFolderId: string | null) {
  const byId = new Map(items.map((n) => [n.id, n]));
  const childrenByParent = new Map<string, NodeDTO[]>();
  const sortNodes = (list: NodeDTO[]) =>
    list.sort((a, b) => {
      const aDir = a.node_type === 'folder' || a.node_type === 'zip_folder' ? 0 : 1;
      const bDir = b.node_type === 'folder' || b.node_type === 'zip_folder' ? 0 : 1;
      if (aDir !== bDir) return aDir - bDir;
      return a.name.localeCompare(b.name);
    });

  const topLevelTrashed: NodeDTO[] = [];
  for (const n of items) {
    if (n.parent_id && byId.has(n.parent_id)) {
      const arr = childrenByParent.get(n.parent_id) ?? [];
      arr.push(n);
      childrenByParent.set(n.parent_id, arr);
    } else {
      topLevelTrashed.push(n);
    }
  }
  sortNodes(topLevelTrashed);
  for (const arr of childrenByParent.values()) sortNodes(arr);

  const breadcrumbs: NodeDTO[] = [];
  const seen = new Set<string>();
  let cur = currentFolderId;
  while (cur && byId.has(cur) && !seen.has(cur)) {
    seen.add(cur);
    const node = byId.get(cur)!;
    breadcrumbs.unshift(node);
    cur = node.parent_id && byId.has(node.parent_id) ? node.parent_id : null;
  }
  return { topLevelTrashed, childrenByParent, breadcrumbs };
}

export async function emptyAllTrashedNodes(drive: DriveType, items: NodeDTO[]): Promise<void> {
  const ids = items.map((n) => n.id);
  for (let i = 0; i < ids.length; i += 200) {
    await apiRequest('/api/v1/nodes/delete', {
      method: 'POST',
      body: JSON.stringify({ drive, node_ids: ids.slice(i, i + 200) }),
    });
  }
}
