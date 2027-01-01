import { apiRequest } from '../../lib/api';
import type { DriveType, NodeDTO } from '../../lib/types';

export async function fetchAllNodesPaginated(
  baseQuery: string,
  pageSize = 500
): Promise<NodeDTO[]> {
  const all: NodeDTO[] = [];
  const seen = new Set<string>();
  let offset = 0;
  for (;;) {
    const sep = baseQuery.includes('?') ? '&' : '?';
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
    const total = res.total_count ?? all.length;
    if (batch.length < pageSize || all.length >= total) break;
    offset += batch.length;
  }
  return all;
}

export function buildTrashTree(items: NodeDTO[], currentFolderId: string | null) {
  const byId = new Map(items.map((n) => [n.id, n]));
  const map = new Map<string, NodeDTO[]>();
  const top: NodeDTO[] = [];
  for (const n of items) {
    if (n.parent_id && byId.has(n.parent_id)) {
      const list = map.get(n.parent_id) ?? [];
      list.push(n);
      map.set(n.parent_id, list);
    } else {
      top.push(n);
    }
  }
  const crumbs: NodeDTO[] = [];
  const visited = new Set<string>();
  let curId = currentFolderId;
  while (curId && !visited.has(curId)) {
    visited.add(curId);
    const node = byId.get(curId);
    if (!node) break;
    crumbs.unshift(node);
    curId = node.parent_id && byId.has(node.parent_id) ? node.parent_id : null;
  }
  return { topLevelTrashed: top, childrenByParent: map, breadcrumbs: crumbs };
}

export async function emptyAllTrashedNodes(drive: DriveType, items: NodeDTO[]): Promise<void> {
  if (items.length === 0) return;
  const CHUNK = 200;
  for (let i = 0; i < items.length; i += CHUNK) {
    const chunk = items.slice(i, i + CHUNK).map((n) => n.id);
    await apiRequest('/api/v1/nodes/delete', {
      method: 'POST',
      body: JSON.stringify({ drive, node_ids: chunk }),
    });
  }
}
