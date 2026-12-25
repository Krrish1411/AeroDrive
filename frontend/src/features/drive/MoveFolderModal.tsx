import { useEffect, useState } from 'react';
import { Folder, X } from 'lucide-react';
import { apiRequest } from '../../lib/api';
import type { DriveType, NodeDTO } from '../../lib/types';

interface MoveFolderModalProps {
  drive: DriveType;
  nodeIds: string[];
  onClose: () => void;
  onMoved: () => void;
  onError: (msg: string) => void;
}

export function MoveFolderModal({ drive, nodeIds, onClose, onMoved, onError }: MoveFolderModalProps) {
  const rootId = drive === 'vault' ? 'vault_root' : 'root';
  const [folders, setFolders] = useState<NodeDTO[]>([]);
  const [targetId, setTargetId] = useState(rootId);
  const [loading, setLoading] = useState(true);
  const [moving, setMoving] = useState(false);

  useEffect(() => {
    let active = true;
    setLoading(true);
    apiRequest<{ items: NodeDTO[] }>(`/api/v1/nodes?drive=${drive}&limit=500`)
      .then((res) => {
        if (!active) return;
        const allItems = res.items ?? [];
        const excluded = new Set([rootId, 'root', 'vault_root', ...nodeIds]);
        // Finding #9: Exclude all descendants of any moving folder to prevent folder cycles.
        const childrenByParent = new Map<string, string[]>();
        for (const item of allItems) {
          if (item.parent_id) {
            const list = childrenByParent.get(item.parent_id) ?? [];
            list.push(item.id);
            childrenByParent.set(item.parent_id, list);
          }
        }
        const queue = [...nodeIds];
        while (queue.length > 0) {
          const cur = queue.shift()!;
          for (const childId of childrenByParent.get(cur) ?? []) {
            if (!excluded.has(childId)) {
              excluded.add(childId);
              queue.push(childId);
            }
          }
        }
        setFolders(
          allItems.filter((n) => n.node_type === 'folder' && !excluded.has(n.id))
        );
      })
      .catch(() => {
        if (active) setFolders([]);
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [drive, nodeIds, rootId]);

  const handleMove = async () => {
    setMoving(true);
    try {
      for (const id of nodeIds) {
        await apiRequest(`/api/v1/nodes/${encodeURIComponent(id)}`, {
          method: 'PATCH',
          body: JSON.stringify({ drive, parent_id: targetId }),
        });
      }
      onMoved();
      onClose();
    } catch (err) {
      onError(err instanceof Error ? err.message : 'Move failed');
    } finally {
      setMoving(false);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/60 aero-modal-backdrop"
      onClick={onClose}
      role="presentation"
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-sm rounded-2xl bg-surface border border-[var(--border-subtle)] p-5 space-y-4 shadow-2xl"
      >
        <div className="flex items-center justify-between">
          <h3 className="text-base font-semibold text-ink">
            Move {nodeIds.length} {nodeIds.length === 1 ? 'item' : 'items'}
          </h3>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close"
            className="min-h-[32px] min-w-[32px] rounded-lg hover:bg-hover inline-flex items-center justify-center text-ink-2"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="max-h-60 overflow-y-auto space-y-1">
          <button
            type="button"
            onClick={() => setTargetId(rootId)}
            className={`w-full px-3 py-2.5 rounded-xl flex items-center gap-2.5 text-sm text-left ${
              targetId === rootId
                ? 'bg-[var(--accent-drive-soft)] text-drive border border-[var(--accent-drive-border)]'
                : 'bg-elevated text-ink hover:bg-hover'
            }`}
          >
            <Folder className="w-4 h-4 shrink-0" />
            <span>{drive === 'vault' ? 'Encrypted Vault (Root)' : 'Normal Drive (Root)'}</span>
          </button>

          {loading ? (
            <p className="text-xs text-ink-muted py-4 text-center">Loading folders...</p>
          ) : (
            folders.map((f) => (
              <button
                key={f.id}
                type="button"
                onClick={() => setTargetId(f.id)}
                className={`w-full px-3 py-2.5 rounded-xl flex items-center gap-2.5 text-sm text-left ${
                  targetId === f.id
                    ? 'bg-[var(--accent-drive-soft)] text-drive border border-[var(--accent-drive-border)]'
                    : 'bg-elevated text-ink hover:bg-hover'
                }`}
              >
                <Folder className="w-4 h-4 shrink-0" />
                <span className="truncate">{f.name}</span>
              </button>
            ))
          )}
        </div>

        <div className="flex justify-end gap-2">
          <button
            type="button"
            onClick={onClose}
            className="min-h-[40px] px-4 rounded-xl bg-elevated text-xs font-medium text-ink-2 hover:bg-hover"
          >
            Cancel
          </button>
          <button
            type="button"
            disabled={moving}
            onClick={handleMove}
            className="min-h-[40px] px-4 rounded-xl bg-drive text-canvas text-xs font-semibold disabled:opacity-50"
          >
            {moving ? 'Moving...' : 'Move Here'}
          </button>
        </div>
      </div>
    </div>
  );
}
