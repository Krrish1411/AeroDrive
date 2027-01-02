import { useCallback, useEffect, useRef, useState } from 'react';
import { ArrowLeft, ChevronRight, Folder, HardDrive, Lock } from 'lucide-react';
import { ResponsiveSheet } from '../../components/ui/ResponsiveSheet';
import { apiRequest } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';
import { fetchAllNodesPaginated } from '../trash/trashHelpers';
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
  const [focusedIdx, setFocusedIdx] = useState(-1);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [reloadTick, setReloadTick] = useState(0);
  const [moving, setMoving] = useState(false);
  const [progress, setProgress] = useState<{ done: number; total: number } | null>(null);

  const current = pathStack[pathStack.length - 1];
  const excluded = new Set(nodeIds);
  const insideExcluded = pathStack.some((c) => excluded.has(c.id));
  const movingRef = useRef(false);
  const folderRefs = useRef<Array<HTMLButtonElement | null>>([]);

  useEffect(() => {
    if (focusedIdx >= 0) folderRefs.current[focusedIdx]?.scrollIntoView({ block: 'nearest' });
  }, [focusedIdx]);

  useEffect(() => {
    let active = true;
    setLoading(true);
    setLoadError(null);
    setFocusedIdx(-1);
    fetchAllNodesPaginated(`/api/v1/nodes?drive=${drive}&parent_id=${encodeURIComponent(current.id)}`)
      .then((items) => {
        if (!active) return;
        const list = items.filter(
          (n) => (n.node_type === 'folder' || n.node_type === 'zip_folder') && !excluded.has(n.id)
        );
        setFolders(list);
      })
      .catch((err: unknown) => {
        if (active) {
          setFolders([]);
          setLoadError(formatUserError(err, 'Could not load folders'));
        }
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [drive, current.id, reloadTick]);

  const handleMove = useCallback(async () => {
    if (movingRef.current || insideExcluded) return;
    movingRef.current = true;
    setMoving(true);
    setProgress({ done: 0, total: nodeIds.length });
    let movedCount = 0;
    let failedCount = 0;
    let lastErr = '';
    try {
      for (const id of nodeIds) {
        try {
          await apiRequest(`/api/v1/nodes/${encodeURIComponent(id)}`, {
            method: 'PATCH',
            body: JSON.stringify({ drive, parent_id: current.id }),
          });
          movedCount++;
        } catch (err) {
          failedCount++;
          lastErr = formatUserError(err, 'Move failed');
        }
        setProgress({ done: movedCount + failedCount, total: nodeIds.length });
      }
      if (movedCount > 0) onMoved();
      if (failedCount > 0) {
        onError(`Moved ${movedCount} of ${nodeIds.length} items (${failedCount} failed${lastErr ? `: ${lastErr}` : ''})`);
      } else {
        onClose();
      }
    } finally {
      movingRef.current = false;
      setMoving(false);
      setProgress(null);
    }
  }, [current.id, drive, insideExcluded, nodeIds, onClose, onError, onMoved]);

  const navStateRef = useRef({ moving, folders, pathStackLength: pathStack.length, focusedIdx, handleMove });
  navStateRef.current = { moving, folders, pathStackLength: pathStack.length, focusedIdx, handleMove };

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const s = navStateRef.current;
      if (s.moving || e.isComposing || e.keyCode === 229) return;
      if (e.key === 'ArrowDown') {
        e.preventDefault();
        setFocusedIdx((i) => (s.folders.length === 0 ? -1 : Math.min(s.folders.length - 1, i + 1)));
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        setFocusedIdx((i) => Math.max(-1, i - 1));
      } else if (e.key === 'Backspace' && s.pathStackLength > 1) {
        e.preventDefault();
        setPathStack((prev) => prev.slice(0, -1));
      } else if (e.key === 'Enter') {
        if (e.target instanceof HTMLElement && e.target.closest('button, a, input, textarea, select, [role="button"]')) return;
        e.preventDefault();
        if (!e.ctrlKey && !e.metaKey && s.focusedIdx >= 0 && s.folders[s.focusedIdx]) {
          const f = s.folders[s.focusedIdx];
          setPathStack((prev) => [...prev, { id: f.id, name: f.name }]);
        } else {
          void s.handleMove();
        }
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

  const RootIcon = drive === 'vault' ? Lock : HardDrive;

  return (
    <ResponsiveSheet
      open
      onOpenChange={(v) => { if (!v && !moving) onClose(); }}
      title={`Move ${nodeIds.length} ${nodeIds.length === 1 ? 'item' : 'items'}`}
      maxWidthClass="sm:max-w-md"
    >
      <div className="space-y-3 min-w-0 w-full">
        <div className="flex items-center gap-1 overflow-x-auto no-scrollbar pb-1.5 border-b border-[var(--border-subtle)]">
          {pathStack.length > 1 && (
            <button
              type="button"
              disabled={moving}
              onClick={() => setPathStack((s) => s.slice(0, -1))}
              aria-label="Go back"
              className="min-h-[44px] min-w-[44px] md:min-h-[30px] md:min-w-[30px] rounded-lg bg-elevated hover:bg-hover inline-flex items-center justify-center text-ink-2 shrink-0 aero-press mr-0.5 disabled:opacity-50"
            >
              <ArrowLeft className="w-3.5 h-3.5" />
            </button>
          )}
          {pathStack.map((crumb, idx) => (
            <div key={crumb.id} className="inline-flex items-center gap-1 shrink-0">
              {idx > 0 && <ChevronRight className="w-3 h-3 text-ink-muted" />}
              <button
                type="button"
                disabled={moving}
                onClick={() => setPathStack((s) => s.slice(0, idx + 1))}
                className={`min-h-[44px] md:min-h-[30px] px-2.5 py-1 rounded-full text-xs font-medium inline-flex items-center gap-1.5 truncate max-w-[150px] transition-colors disabled:opacity-50 ${
                  idx === pathStack.length - 1
                    ? 'bg-[var(--accent-drive-soft)] text-drive'
                    : 'text-ink-2 hover:bg-hover'
                }`}
              >
                {idx === 0 && <RootIcon className="w-3 h-3 shrink-0" />}
                <span className="truncate">{crumb.name}</span>
              </button>
            </div>
          ))}
        </div>

        <div className="max-h-60 overflow-y-auto space-y-1">
          {loading ? (
            <p className="text-xs text-ink-muted py-6 text-center">Loading folders...</p>
          ) : loadError ? (
            <div className="py-6 px-3 text-center space-y-2">
              <p role="alert" className="text-xs text-danger">{loadError}</p>
              <button
                type="button"
                onClick={() => setReloadTick((t) => t + 1)}
                className="min-h-[44px] md:min-h-[34px] px-3.5 rounded-lg bg-elevated border border-[var(--border-subtle)] text-xs font-medium text-ink hover:bg-hover"
              >
                Retry
              </button>
            </div>
          ) : folders.length === 0 ? (
            <p className="text-xs text-ink-muted py-6 px-2 text-center break-words">
              No subfolders here — move directly into &ldquo;{current.name}&rdquo;.
            </p>
          ) : (
            folders.map((f, idx) => (
              <button
                key={f.id}
                ref={(el) => { folderRefs.current[idx] = el; }}
                type="button"
                disabled={moving}
                onMouseEnter={() => setFocusedIdx(idx)}
                onClick={() => setPathStack((s) => [...s, { id: f.id, name: f.name }])}
                className={`w-full min-h-[44px] px-3 py-2 rounded-xl flex items-center justify-between gap-2 text-sm text-left text-ink aero-press disabled:opacity-50 ${
                  idx === focusedIdx ? 'bg-[var(--accent-drive-soft)] ring-1 ring-drive/40' : 'bg-elevated hover:bg-hover'
                }`}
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
            disabled={moving}
            onClick={onClose}
            className="min-h-[44px] md:min-h-[36px] px-4 rounded-xl bg-elevated text-xs font-medium text-ink-2 hover:bg-hover aero-press disabled:opacity-50"
          >
            Cancel
          </button>
          <button
            type="button"
            disabled={moving || insideExcluded}
            title={`Move to "${current.name}"`}
            onClick={() => void handleMove()}
            className="min-h-[44px] md:min-h-[36px] px-4 rounded-xl bg-drive text-canvas text-xs font-semibold disabled:opacity-50 aero-press min-w-0 max-w-full truncate"
          >
            {moving ? (progress ? `Moving ${progress.done} / ${progress.total}...` : 'Moving...') : `Move to "${current.name}"`}
          </button>
        </div>
      </div>
    </ResponsiveSheet>
  );
}
