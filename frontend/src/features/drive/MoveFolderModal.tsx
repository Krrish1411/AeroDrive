import { useEffect, useState } from 'react';
import { ArrowLeft, ChevronRight, Folder } from 'lucide-react';
import { ResponsiveSheet } from '../../components/ui/ResponsiveSheet';
import { apiRequest } from '../../lib/api';
import type { DriveType, NodeDTO } from '../../lib/types';

interface MoveFolderModalProps {
  drive: DriveType;
  nodeIds: string[];
  onClose: () => void;
  onMoved: () => void;
  onError: (msg: string) => void;
}

interface Crumb {
  id: string;
  name: string;
}

export function MoveFolderModal({ drive, nodeIds, onClose, onMoved, onError }: MoveFolderModalProps) {
  const rootId = drive === 'vault' ? 'vault_root' : 'root';
  const rootName = drive === 'vault' ? 'Encrypted Vault' : 'Normal Drive';
  const [pathStack, setPathStack] = useState<Crumb[]>([{ id: rootId, name: rootName }]);
  const [folders, setFolders] = useState<NodeDTO[]>([]);
  const [loading, setLoading] = useState(true);
  const [moving, setMoving] = useState(false);

  const current = pathStack[pathStack.length - 1];
  const excluded = new Set(nodeIds);

  useEffect(() => {
    let active = true;
    setLoading(true);
    apiRequest<{ items: NodeDTO[] }>(
      `/api/v1/nodes?drive=${drive}&parent_id=${encodeURIComponent(current.id)}&limit=200`
    )
      .then((res) => {
        if (!active) return;
        const list = (res.items ?? []).filter(
          (n) => (n.node_type === 'folder' || n.node_type === 'zip_folder') && !excluded.has(n.id)
        );
        setFolders(list);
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
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [drive, current.id]);

  const handleMove = async () => {
    setMoving(true);
    try {
      for (const id of nodeIds) {
        await apiRequest(`/api/v1/nodes/${encodeURIComponent(id)}`, {
          method: 'PATCH',
          body: JSON.stringify({ drive, parent_id: current.id }),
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
    <ResponsiveSheet
      open
      onOpenChange={(v) => { if (!v) onClose(); }}
      title={`Move ${nodeIds.length} ${nodeIds.length === 1 ? 'item' : 'items'}`}
      maxWidthClass="sm:max-w-md"
    >
      <div className="space-y-3">
        <div className="flex items-center gap-1.5 overflow-x-auto no-scrollbar pb-1 border-b border-[var(--border-subtle)]">
          {pathStack.length > 1 && (
            <button
              type="button"
              onClick={() => setPathStack((s) => s.slice(0, -1))}
              aria-label="Go back"
              className="min-h-[30px] min-w-[30px] rounded-lg bg-elevated hover:bg-hover inline-flex items-center justify-center text-ink-2 shrink-0 aero-press"
            >
              <ArrowLeft className="w-3.5 h-3.5" />
            </button>
          )}
          {pathStack.map((crumb, idx) => (
            <div key={crumb.id} className="inline-flex items-center gap-1 shrink-0">
              {idx > 0 && <ChevronRight className="w-3 h-3 text-ink-muted" />}
              <button
                type="button"
                onClick={() => setPathStack((s) => s.slice(0, idx + 1))}
                className={`px-2 py-1 rounded-md text-xs font-medium truncate max-w-[140px] ${
                  idx === pathStack.length - 1
                    ? 'bg-[var(--accent-drive-soft)] text-drive'
                    : 'text-ink-2 hover:bg-hover'
                }`}
              >
                {crumb.name}
              </button>
            </div>
          ))}
        </div>

        <div className="max-h-60 overflow-y-auto space-y-1">
          {loading ? (
            <p className="text-xs text-ink-muted py-6 text-center">Loading folders...</p>
          ) : folders.length === 0 ? (
            <p className="text-xs text-ink-muted py-6 text-center">
              No subfolders here — move directly into &ldquo;{current.name}&rdquo;.
            </p>
          ) : (
            folders.map((f) => (
              <button
                key={f.id}
                type="button"
                onClick={() => setPathStack((s) => [...s, { id: f.id, name: f.name }])}
                className="w-full min-h-[44px] px-3 py-2 rounded-xl bg-elevated hover:bg-hover flex items-center justify-between gap-2 text-sm text-left text-ink aero-press"
              >
                <span className="flex items-center gap-2.5 min-w-0">
                  <Folder className="w-4 h-4 text-drive shrink-0" />
                  <span className="truncate">{f.name}</span>
                </span>
                <ChevronRight className="w-4 h-4 text-ink-muted shrink-0" />
              </button>
            ))
          )}
        </div>

        <div className="flex flex-wrap justify-end gap-2 pt-1">
          <button
            type="button"
            onClick={onClose}
            className="min-h-[40px] px-4 rounded-xl bg-elevated text-xs font-medium text-ink-2 hover:bg-hover aero-press"
          >
            Cancel
          </button>
          <button
            type="button"
            disabled={moving}
            onClick={() => void handleMove()}
            className="min-h-[40px] px-4 rounded-xl bg-drive text-canvas text-xs font-semibold disabled:opacity-50 aero-press max-w-[220px] truncate"
          >
            {moving ? 'Moving...' : `Move to "${current.name}"`}
          </button>
        </div>
      </div>
    </ResponsiveSheet>
  );
}
