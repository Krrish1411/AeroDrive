import { useCallback, useEffect, useMemo, useState } from 'react';
import { ArrowLeft, ChevronRight, LayoutGrid, List, PackageCheck, Trash2 } from 'lucide-react';
import { apiRequest, formatBytes } from '../../lib/api';
import { useUiStore } from '../../stores/useUiStore';
import { HoldToConfirmButton } from '../../components/HoldToConfirmButton';
import type { NodeDTO, RepackCandidateDTO } from '../../lib/types';
import { TrashItemCard } from './TrashItemCard';
import { VaultTrashSection } from './VaultTrashSection';

export default function TrashAndRepackView() {
  const [tab, setTab] = useState<'trash' | 'repack'>('trash');
  const [viewMode, setViewMode] = useState<'grid' | 'list'>('grid');
  const [trashed, setTrashed] = useState<NodeDTO[]>([]);
  const [currentFolderId, setCurrentFolderId] = useState<string | null>(null);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [candidates, setCandidates] = useState<RepackCandidateDTO[]>([]);
  const [repackingId, setRepackingId] = useState<string | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const showToast = useUiStore((s) => s.showToast);

  const loadData = useCallback(async () => {
    setLoadError(null);
    try {
      const [tRes, rRes] = await Promise.all([
        apiRequest<{ items: NodeDTO[] }>('/api/v1/nodes?drive=normal&trashed=true&limit=500'),
        apiRequest<{ candidates: RepackCandidateDTO[] }>('/api/v1/repack/candidates?drive=normal'),
      ]);
      const items = tRes.items ?? [];
      setTrashed(items);
      setCandidates(rRes.candidates ?? []);
      setCurrentFolderId((cur) => (cur && items.some((n) => n.id === cur) ? cur : null));
    } catch (err) {
      setTrashed([]);
      setCandidates([]);
      setCurrentFolderId(null);
      setLoadError(err instanceof Error ? err.message : 'Unable to load Trash right now.');
    }
  }, []);

  useEffect(() => {
    setCurrentFolderId(null);
    setSelectedId(null);
    void loadData();
  }, [loadData]);

  useEffect(() => { setSelectedId(null); }, [currentFolderId]);

  useEffect(() => {
    const onRefresh = () => { void loadData(); };
    window.addEventListener('aerodrive:drive-refresh', onRefresh);
    return () => window.removeEventListener('aerodrive:drive-refresh', onRefresh);
  }, [loadData]);

  const deleteSingle = async (id: string, name: string) => {
    try {
      await apiRequest('/api/v1/nodes/delete', {
        method: 'POST',
        body: JSON.stringify({ drive: 'normal', node_ids: [id] }),
      });
      showToast(`Permanently deleted "${name}".`);
      await loadData();
    } catch (err) {
      showToast(err instanceof Error ? err.message : 'Permanent delete failed');
    }
  };

  const restore = async (id: string) => {
    await apiRequest('/api/v1/nodes/restore', {
      method: 'POST',
      body: JSON.stringify({ drive: 'normal', node_ids: [id] }),
    });
    showToast('Restored from Trash.');
    await loadData();
  };

  const handleRepack = async (blobId: string) => {
    setRepackingId(blobId);
    try {
      const res = await apiRequest<{ reclaimed_bytes: number }>(
        `/api/v1/repack/${encodeURIComponent(blobId)}?drive=normal`,
        { method: 'POST' }
      );
      showToast(`Cleaned ${blobId} (saved ${formatBytes(res.reclaimed_bytes ?? 0)}).`);
      await loadData();
    } catch (err) {
      showToast(err instanceof Error ? err.message : 'Repack failed');
    } finally {
      setRepackingId(null);
    }
  };

  const { topLevelTrashed, childrenByParent, breadcrumbs } = useMemo(() => {
    const byId = new Map(trashed.map((n) => [n.id, n]));
    const map = new Map<string, NodeDTO[]>();
    const sortNodes = (list: NodeDTO[]) =>
      list.sort((a, b) => {
        const aDir = a.node_type === 'folder' || a.node_type === 'zip_folder' ? 0 : 1;
        const bDir = b.node_type === 'folder' || b.node_type === 'zip_folder' ? 0 : 1;
        if (aDir !== bDir) return aDir - bDir;
        return a.name.localeCompare(b.name);
      });
    for (const n of trashed) {
      if (n.parent_id && byId.has(n.parent_id)) {
        const list = map.get(n.parent_id) ?? [];
        list.push(n);
        map.set(n.parent_id, list);
      }
    }
    for (const list of map.values()) sortNodes(list);
    const top = sortNodes(trashed.filter((n) => !n.parent_id || !byId.has(n.parent_id)));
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
  }, [trashed, currentFolderId]);

  const visibleItems = currentFolderId ? (childrenByParent.get(currentFolderId) ?? []) : topLevelTrashed;

  const emptyTrash = async () => {
    if (trashed.length === 0) return;
    await apiRequest('/api/v1/nodes/delete', {
      method: 'POST',
      body: JSON.stringify({ drive: 'normal', node_ids: trashed.map((n) => n.id) }),
    });
    setCurrentFolderId(null);
    showToast('Trash permanently emptied.');
    await loadData();
  };

  return (
    <div className="flex-1 overflow-y-auto p-4 md:p-6 pb-24 md:pb-8 space-y-4 max-w-6xl w-full">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="inline-flex rounded-xl bg-surface border border-[var(--border-subtle)] p-1">
          <button
            type="button"
            onClick={() => setTab('trash')}
            className={`min-h-[36px] px-3 rounded-lg text-xs font-medium inline-flex items-center gap-1.5 ${
              tab === 'trash' ? 'bg-elevated text-ink' : 'text-ink-2'
            }`}
          >
            <Trash2 className="w-3.5 h-3.5" /> 30-Day Trash ({topLevelTrashed.length})
          </button>
          <button
            type="button"
            onClick={() => setTab('repack')}
            className={`min-h-[36px] px-3 rounded-lg text-xs font-medium inline-flex items-center gap-1.5 ${
              tab === 'repack' ? 'bg-elevated text-drive' : 'text-ink-2'
            }`}
          >
            <PackageCheck className="w-3.5 h-3.5" /> Clean Up Space ({candidates.length})
          </button>
        </div>

        {tab === 'trash' && (
          <div className="flex items-center gap-2">
            <div className="inline-flex rounded-lg bg-surface border border-[var(--border-subtle)] p-0.5">
              <button
                type="button"
                aria-label="Grid view"
                onClick={() => setViewMode('grid')}
                className={`p-1.5 rounded-md ${viewMode === 'grid' ? 'bg-elevated text-drive' : 'text-ink-2'}`}
              >
                <LayoutGrid className="w-3.5 h-3.5" />
              </button>
              <button
                type="button"
                aria-label="List view"
                onClick={() => setViewMode('list')}
                className={`p-1.5 rounded-md ${viewMode === 'list' ? 'bg-elevated text-drive' : 'text-ink-2'}`}
              >
                <List className="w-3.5 h-3.5" />
              </button>
            </div>
            {trashed.length > 0 && (
              <HoldToConfirmButton label="Hold to Empty Trash" onConfirmed={() => emptyTrash()} />
            )}
          </div>
        )}
      </div>

      {tab === 'trash' ? (
        <div className="space-y-3">
          {currentFolderId && (
            <div className="flex items-center gap-1.5 text-xs overflow-x-auto no-scrollbar pb-1">
              <button
                type="button"
                aria-label="Go back"
                onClick={() => {
                  const parent = breadcrumbs.length > 1 ? breadcrumbs[breadcrumbs.length - 2].id : null;
                  setCurrentFolderId(parent);
                }}
                className="p-1.5 rounded-lg bg-elevated hover:bg-hover text-ink-2 shrink-0 sm:hidden"
              >
                <ArrowLeft className="w-3.5 h-3.5" />
              </button>
              <button
                type="button"
                onClick={() => setCurrentFolderId(null)}
                className="px-2 py-1 rounded-md hover:bg-hover text-ink-2 hover:text-ink shrink-0"
              >
                Trash
              </button>
              {breadcrumbs.map((bc, idx) => (
                <div key={bc.id} className="flex items-center gap-1 shrink-0">
                  <ChevronRight className="w-3.5 h-3.5 text-ink-muted" />
                  <button
                    type="button"
                    onClick={() => setCurrentFolderId(bc.id)}
                    className={`px-2 py-1 rounded-md max-w-[180px] truncate ${
                      idx === breadcrumbs.length - 1 ? 'bg-elevated text-ink font-medium' : 'text-ink-2 hover:bg-hover hover:text-ink'
                    }`}
                  >
                    {bc.name}
                  </button>
                </div>
              ))}
            </div>
          )}

          {loadError ? (
            <p className="text-xs text-danger py-10 text-center">{loadError}</p>
          ) : visibleItems.length === 0 ? (
            <p className="text-xs text-ink-muted py-12 text-center">
              {currentFolderId ? 'This trashed folder is empty.' : 'Trash is empty.'}
            </p>
          ) : (
            <div className={viewMode === 'grid' ? 'grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5 gap-3' : 'space-y-2'}>
              {visibleItems.map((n) => (
                <TrashItemCard
                  key={n.id}
                  node={n}
                  drive="normal"
                  listMode={viewMode === 'list'}
                  childCount={(childrenByParent.get(n.id) ?? []).length}
                  selected={selectedId === n.id}
                  onSelect={setSelectedId}
                  onOpenFolder={(folder) => setCurrentFolderId(folder.id)}
                  onPreviewFile={(file) => useUiStore.getState().openPlayer(file)}
                  onRestore={(id) => void restore(id)}
                  onDeletePermanent={deleteSingle}
                />
              ))}
            </div>
          )}
          <VaultTrashSection viewMode={viewMode} />
        </div>
      ) : (
        <div className="space-y-2">
          <p className="text-[11px] text-ink-2">
            Optimize Folder Storage downloads active files, removes deleted bloat, and uploads a clean archive (uses internet bandwidth).
          </p>
          {candidates.length === 0 ? (
            <p className="text-xs text-ink-muted py-12 text-center">
              All ZIP / Vault volumes are compact and healthy.
            </p>
          ) : (
            candidates.map((c, idx) => (
              <div
                key={c.blob_id}
                className="flex flex-wrap items-center justify-between gap-3 p-3 rounded-xl bg-surface border border-[var(--border-subtle)]"
              >
                <div className="min-w-0">
                  <p className="text-xs font-medium text-ink truncate">
                    {c.folder_name || `Archive Bundle #${idx + 1}`}
                  </p>
                  <p className="text-[11px] font-mono text-warn tabular-nums">
                    {formatBytes(c.dead_bytes)} wasted / {formatBytes(c.size_bytes)} ({c.dead_pct.toFixed(1)}%)
                    {typeof c.active_files === 'number' && c.active_files > 0 ? ` • ${c.active_files} active` : ''}
                  </p>
                </div>
                <button
                  type="button"
                  disabled={repackingId === c.blob_id}
                  onClick={() => void handleRepack(c.blob_id)}
                  className="min-h-[34px] px-3 rounded-lg bg-drive text-canvas text-xs font-semibold shrink-0 disabled:opacity-50 aero-press"
                >
                  {repackingId === c.blob_id ? 'Cleaning...' : 'Clean Up Now'}
                </button>
              </div>
            ))
          )}
        </div>
      )}
    </div>
  );
}
