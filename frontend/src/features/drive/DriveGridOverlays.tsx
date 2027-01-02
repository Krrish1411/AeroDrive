import type { RefObject } from 'react';
import { apiRequest } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';
import type { DriveType, NodeDTO } from '../../lib/types';
import { FileActionMenu } from './FileActionMenu';
import { MoveFolderModal } from './MoveFolderModal';
import { RenameModal } from './RenameModal';
import { TouchDragGhost } from './TouchDragGhost';

interface DriveGridOverlaysProps {
  drive: DriveType;
  items: NodeDTO[];
  selectedIds: string[];
  menuState: { node: NodeDTO; x: number; y: number } | null;
  setMenuState: (next: { node: NodeDTO; x: number; y: number } | null) => void;
  hasClipboard: boolean;
  renameTarget: NodeDTO | null;
  setRenameTarget: (node: NodeDTO | null) => void;
  moveTargets: string[] | null;
  setMoveTargets: (ids: string[] | null) => void;
  handleOpenNode: (node: NodeDTO) => void;
  handleCut: (ids: string[]) => void;
  handleCopy: (ids: string[]) => void;
  handlePaste: () => Promise<void>;
  handleTrash: (ids: string[]) => Promise<void>;
  fetchNodes: () => Promise<void>;
  fetchStats: () => Promise<void>;
  clearSelection: () => void;
  showToast: (msg: string) => void;
  touchDrag: {
    drag: { active: boolean; label: string; ids: string[] };
    ghostRef: RefObject<HTMLDivElement | null>;
  };
}

export function DriveGridErrorState({ error, onRetry }: { error: string; onRetry: () => void }) {
  return (
    <div className="rounded-xl p-6 bg-[var(--status-danger-soft)] text-danger text-sm text-center space-y-2.5">
      <p>{error}</p>
      <button type="button" onClick={onRetry} className="min-h-[44px] md:min-h-[34px] px-4 rounded-lg bg-surface border border-[var(--border-subtle)] text-xs font-medium text-ink hover:bg-hover">Retry</button>
    </div>
  );
}

export function DriveGridLoadingGrid() {
  return (
    <div aria-busy="true" className="grid grid-cols-2 md:grid-cols-3 lg:grid-cols-4 gap-3 py-2">
      <span className="sr-only">Loading files...</span>
      {Array.from({ length: 8 }, (_, i) => (
        <div key={i} className="rounded-xl border border-[var(--border-subtle)] bg-surface overflow-hidden">
          <div className="aspect-[16/10] aero-skeleton aero-skeleton-delayed" />
          <div className="p-2.5 space-y-2">
            <div className="h-3 w-3/4 rounded aero-skeleton aero-skeleton-delayed" />
            <div className="h-2.5 w-1/3 rounded aero-skeleton aero-skeleton-delayed" />
          </div>
        </div>
      ))}
    </div>
  );
}

export function DriveGridOverlays({
  drive,
  items,
  selectedIds,
  menuState,
  setMenuState,
  hasClipboard,
  renameTarget,
  setRenameTarget,
  moveTargets,
  setMoveTargets,
  handleOpenNode,
  handleCut,
  handleCopy,
  handlePaste,
  handleTrash,
  fetchNodes,
  fetchStats,
  clearSelection,
  showToast,
  touchDrag,
}: DriveGridOverlaysProps) {
  return (
    <>
      {menuState && (
        <FileActionMenu
          node={menuState.node}
          selectedIds={selectedIds}
          drive={drive}
          x={menuState.x}
          y={menuState.y}
          hasClipboard={hasClipboard}
          onClose={() => setMenuState(null)}
          onOpen={handleOpenNode}
          onRename={(n) => setRenameTarget(n)}
          onMove={(ids) => setMoveTargets(ids)}
          onCut={handleCut}
          onCopy={handleCopy}
          onPaste={() => void handlePaste()}
          onColorChange={(n, color) => {
            void apiRequest(`/api/v1/nodes/${encodeURIComponent(n.id)}`, { method: 'PATCH', body: JSON.stringify({ drive, color }) })
              .then(() => { showToast('Folder color updated'); return fetchNodes(); })
              .catch((err) => showToast(formatUserError(err, 'Color update failed')));
          }}
          onTrash={(ids) => void handleTrash(ids)}
        />
      )}

      {renameTarget && (
        <RenameModal node={renameTarget} drive={drive} onClose={() => setRenameTarget(null)} onRenamed={() => { showToast('Renamed successfully'); void fetchNodes(); }} onError={(msg) => showToast(msg)} />
      )}
      {moveTargets && (
        <MoveFolderModal drive={drive} nodeIds={moveTargets} onClose={() => setMoveTargets(null)} onMoved={() => { clearSelection(); showToast('Moved successfully'); void Promise.all([fetchNodes(), fetchStats()]); }} onError={(msg) => showToast(msg)} />
      )}
      <TouchDragGhost active={touchDrag.drag.active} ghostRef={touchDrag.ghostRef} label={touchDrag.drag.label} count={touchDrag.drag.ids.length} isFolder={items.find((n) => n.id === touchDrag.drag.ids[0])?.node_type === 'folder'} />
    </>
  );
}
