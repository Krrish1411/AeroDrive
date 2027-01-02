import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { ArrowLeft, ChevronRight, LayoutGrid, List, PackageCheck, Trash2 } from 'lucide-react';
import { ApiError, apiRequest, formatBytes } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';
import { useDriveStore } from '../../stores/useDriveStore';
import { useUiStore } from '../../stores/useUiStore';
import { useVaultStore } from '../../stores/useVaultStore';
import { ResponsiveSheet } from '../../components/ui/ResponsiveSheet';
import { HoldToConfirmButton } from '../../components/HoldToConfirmButton';
import type { NodeDTO, RepackCandidateDTO } from '../../lib/types';
import { TrashItemCard } from './TrashItemCard';
import { TrashRepackPanel } from './TrashRepackPanel';
import { VaultTrashSection } from './VaultTrashSection';
import { buildTrashTree, emptyAllTrashedNodes, fetchAllNodesPaginated } from './trashHelpers';

export default function TrashAndRepackView() {
  const [tab, setTab] = useState<'trash' | 'repack'>('trash');
  const [viewMode, setViewMode] = useState<'grid' | 'list'>('grid');
  const [trashed, setTrashed] = useState<NodeDTO[]>([]);
  const [currentFolderId, setCurrentFolderId] = useState<string | null>(null);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [candidates, setCandidates] = useState<RepackCandidateDTO[]>([]);
  const [repackingIds, setRepackingIds] = useState<Set<string>>(() => new Set());
  const [restoringIds, setRestoringIds] = useState<Set<string>>(() => new Set());
  const [visibleLimit, setVisibleLimit] = useState(60);
  const repackLockRef = useRef<Set<string>>(new Set());
  const restoringLockRef = useRef<Set<string>>(new Set());
  const deletingLockRef = useRef<Set<string>>(new Set());
  const emptyingRef = useRef(false);
  const [repackConfirm, setRepackConfirm] = useState<{ blobId: string; folderName: string } | null>(null);
  const [trashError, setTrashError] = useState<string | null>(null);
  const [repackError, setRepackError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const activeDrive = useDriveStore((s) => s.drive);
  const vaultUnlocked = useVaultStore((s) => s.unlocked);
  const showToast = useUiStore((s) => s.showToast);

  const loadData = useCallback(async () => {
    setLoading(true); setTrashError(null); setRepackError(null);
    const skipVaultRepack = activeDrive === 'vault' && !vaultUnlocked;
    const [trashRes, rRes] = await Promise.allSettled([
      fetchAllNodesPaginated('/api/v1/nodes?drive=normal&trashed=true'),
      skipVaultRepack ? Promise.resolve(null) : apiRequest<{ candidates: RepackCandidateDTO[] }>(`/api/v1/repack/candidates?drive=${activeDrive}`),
    ]);
    if (trashRes.status === 'fulfilled') {
      setTrashed(trashRes.value);
      setCurrentFolderId((cur) => (cur && trashRes.value.some((n) => n.id === cur) ? cur : null));
    } else {
      setTrashed([]); setCurrentFolderId(null);
      setTrashError(formatUserError(trashRes.reason, 'Unable to load Trash right now.'));
    }
    if (rRes.status === 'fulfilled') {
      setCandidates(rRes.value?.candidates ?? []);
      if (skipVaultRepack) setRepackError('Unlock your Encrypted Vault to scan Vault storage.');
    } else {
      setCandidates([]);
      setRepackError(formatUserError(rRes.reason, 'Unable to scan repack candidates right now.'));
    }
    setLoading(false);
  }, [activeDrive, vaultUnlocked]);

  useEffect(() => {
    setCurrentFolderId(null);
    setSelectedId(null);
    void loadData();
  }, [loadData]);

  useEffect(() => { setSelectedId(null); }, [currentFolderId]);

  const { topLevelTrashed, childrenByParent, breadcrumbs } = useMemo(
    () => buildTrashTree(trashed, currentFolderId),
    [trashed, currentFolderId]
  );

  const loadDataRef = useRef(loadData);
  const repackConfirmRef = useRef(repackConfirm);
  const currentFolderIdRef = useRef(currentFolderId);
  const breadcrumbsRef = useRef(breadcrumbs);
  loadDataRef.current = loadData;
  repackConfirmRef.current = repackConfirm;
  currentFolderIdRef.current = currentFolderId;
  breadcrumbsRef.current = breadcrumbs;

  useEffect(() => {
    const onRefresh = () => { void loadDataRef.current(); };
    const onBack = (e: Event) => {
      if (repackConfirmRef.current) { e.preventDefault(); setRepackConfirm(null); return; }
      if (currentFolderIdRef.current) {
        e.preventDefault();
        const bcs = breadcrumbsRef.current;
        setCurrentFolderId(bcs.length > 1 ? bcs[bcs.length - 2].id : null);
      }
    };
    window.addEventListener('aerodrive:drive-refresh', onRefresh);
    window.addEventListener('aerodrive:close-local-overlays', onBack);
    return () => { window.removeEventListener('aerodrive:drive-refresh', onRefresh); window.removeEventListener('aerodrive:close-local-overlays', onBack); };
  }, []);

  const deleteSingle = useCallback(async (id: string, name: string) => {
    if (deletingLockRef.current.has(id)) return;
    deletingLockRef.current.add(id);
    try {
      await apiRequest('/api/v1/nodes/delete', { method: 'POST', body: JSON.stringify({ drive: 'normal', node_ids: [id] }) });
      showToast(`Permanently deleted "${name}".`); await loadData(); void useDriveStore.getState().fetchStats();
    } catch (err) { showToast(formatUserError(err, 'Permanent delete failed')); }
    finally { deletingLockRef.current.delete(id); }
  }, [loadData, showToast]);

  const restore = useCallback(async (id: string) => {
    if (restoringLockRef.current.has(id)) return;
    restoringLockRef.current.add(id);
    setRestoringIds((s) => new Set(s).add(id));
    try {
      await apiRequest('/api/v1/nodes/restore', { method: 'POST', body: JSON.stringify({ drive: 'normal', node_ids: [id] }) });
      showToast('Restored from Trash.'); await loadData(); void useDriveStore.getState().fetchStats();
    } catch (err) { showToast(formatUserError(err, 'Restore failed')); }
    finally {
      restoringLockRef.current.delete(id);
      setRestoringIds((s) => { const n = new Set(s); n.delete(id); return n; });
    }
  }, [loadData, showToast]);

  const handleOpenFolder = useCallback((folder: NodeDTO) => setCurrentFolderId(folder.id), []);
  const handlePreviewFile = useCallback((file: NodeDTO) => useUiStore.getState().openPlayer(file, 'normal'), []);

  const handleRepack = async (blobId: string, folderName: string, purgeTrashed = false) => {
    if (repackLockRef.current.has(blobId)) return;
    repackLockRef.current.add(blobId);
    setRepackingIds((s) => new Set(s).add(blobId));
    try {
      const qs = purgeTrashed ? `drive=${activeDrive}&purge_trashed=true` : `drive=${activeDrive}`;
      const res = await apiRequest<{ reclaimed_bytes: number }>(`/api/v1/repack/${encodeURIComponent(blobId)}?${qs}`, { method: 'POST' });
      showToast(`Cleaned "${folderName || 'folder'}" (saved ${formatBytes(res.reclaimed_bytes ?? 0)}).`); await loadData(); void useDriveStore.getState().fetchStats();
    } catch (err) {
      const msg = String((err as { message?: unknown } | null)?.message ?? err ?? '');
      if (!purgeTrashed && ((err instanceof ApiError && err.code === 'REPACK_HAS_TRASHED') || msg.includes('REPACK_HAS_TRASHED'))) {
        setRepackConfirm({ blobId, folderName }); return;
      }
      showToast(formatUserError(err, 'Repack failed'));
    } finally {
      repackLockRef.current.delete(blobId);
      setRepackingIds((s) => { const n = new Set(s); n.delete(blobId); return n; });
    }
  };

  const visibleItems = currentFolderId ? (childrenByParent.get(currentFolderId) ?? []) : topLevelTrashed;

  const emptyTrash = async () => {
    if (trashed.length === 0 || emptyingRef.current) return;
    emptyingRef.current = true;
    try {
      const res = await emptyAllTrashedNodes('normal', trashed);
      if (res.error) {
        showToast(res.deletedCount > 0 ? `Deleted ${res.deletedCount} items before error (${res.failedCount} remaining): ${formatUserError(res.error, 'Empty failed')}` : formatUserError(res.error, 'Failed to empty Trash'));
      } else {
        setCurrentFolderId(null);
        showToast('Normal Drive Trash permanently emptied.');
      }
      await loadData(); void useDriveStore.getState().fetchStats();
    } finally { emptyingRef.current = false; }
  };

  return (
    <div className="flex-1 overflow-y-auto p-4 md:p-6 pb-[calc(6rem+env(safe-area-inset-bottom,0px))] md:pb-8 space-y-4 max-w-6xl w-full">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div role="tablist" aria-label="Trash and cleanup tabs" className="inline-flex max-w-full overflow-x-auto no-scrollbar rounded-xl bg-surface border border-[var(--border-subtle)] p-1"
          onKeyDown={(e) => {
            if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
              e.preventDefault();
              const next = tab === 'trash' ? 'repack' : 'trash';
              setTab(next);
              document.getElementById(`trash-tab-${next}`)?.focus();
            } else if (e.key === 'Home') {
              e.preventDefault();
              setTab('trash');
              document.getElementById('trash-tab-trash')?.focus();
            } else if (e.key === 'End') {
              e.preventDefault();
              setTab('repack');
              document.getElementById('trash-tab-repack')?.focus();
            }
          }}>
          <button id="trash-tab-trash" type="button" role="tab" aria-selected={tab === 'trash'} aria-controls="trash-panel-trash" tabIndex={tab === 'trash' ? 0 : -1} onClick={() => setTab('trash')} className={`shrink-0 whitespace-nowrap min-h-[44px] md:min-h-[36px] px-3 rounded-lg text-xs font-medium inline-flex items-center gap-1.5 ${tab === 'trash' ? 'bg-elevated text-ink' : 'text-ink-2'}`}>
            <Trash2 className="w-3.5 h-3.5" /> Normal Trash ({topLevelTrashed.length})
          </button>
          <button id="trash-tab-repack" type="button" role="tab" aria-selected={tab === 'repack'} aria-controls="trash-panel-repack" tabIndex={tab === 'repack' ? 0 : -1} onClick={() => setTab('repack')} className={`shrink-0 whitespace-nowrap min-h-[44px] md:min-h-[36px] px-3 rounded-lg text-xs font-medium inline-flex items-center gap-1.5 ${tab === 'repack' ? 'bg-elevated text-drive' : 'text-ink-2'}`}>
            <PackageCheck className="w-3.5 h-3.5" /> Clean Up Space ({candidates.length})
          </button>
        </div>

        {tab === 'trash' && (
          <div className="flex items-center gap-2">
            <div className="inline-flex rounded-lg bg-surface border border-[var(--border-subtle)] p-0.5">
              <button type="button" aria-label="Grid view" aria-pressed={viewMode === 'grid'} onClick={() => setViewMode('grid')} className={`min-h-[44px] min-w-[44px] md:min-h-0 md:min-w-0 p-1.5 rounded-md inline-flex items-center justify-center ${viewMode === 'grid' ? 'bg-elevated text-drive' : 'text-ink-2'}`}>
                <LayoutGrid className="w-3.5 h-3.5" />
              </button>
              <button type="button" aria-label="List view" aria-pressed={viewMode === 'list'} onClick={() => setViewMode('list')} className={`min-h-[44px] min-w-[44px] md:min-h-0 md:min-w-0 p-1.5 rounded-md inline-flex items-center justify-center ${viewMode === 'list' ? 'bg-elevated text-drive' : 'text-ink-2'}`}>
                <List className="w-3.5 h-3.5" />
              </button>
            </div>
            {trashed.length > 0 && <HoldToConfirmButton label="Hold to Empty Normal Trash" onConfirmed={() => emptyTrash()} />}
          </div>
        )}
      </div>

      {tab === 'trash' ? (
        <div id="trash-panel-trash" role="tabpanel" aria-labelledby="trash-tab-trash" className="space-y-3">
          {currentFolderId && (
            <div className="flex items-center gap-1.5 text-xs overflow-x-auto no-scrollbar pb-1">
              <button
                type="button"
                aria-label="Go back"
                onClick={() => {
                  const parent = breadcrumbs.length > 1 ? breadcrumbs[breadcrumbs.length - 2].id : null;
                  setCurrentFolderId(parent);
                }}
                className="min-h-[44px] min-w-[44px] inline-flex items-center justify-center rounded-lg bg-elevated hover:bg-hover text-ink-2 shrink-0 sm:hidden"
              >
                <ArrowLeft className="w-3.5 h-3.5" />
              </button>
              <button
                type="button"
                onClick={() => setCurrentFolderId(null)}
                className="min-h-[44px] md:min-h-0 inline-flex items-center px-2 py-1 rounded-md hover:bg-hover text-ink-2 hover:text-ink shrink-0"
              >
                Trash
              </button>
              {breadcrumbs.map((bc, idx) => (
                <div key={bc.id} className="flex items-center gap-1 shrink-0">
                  <ChevronRight className="w-3.5 h-3.5 text-ink-muted" />
                  <button
                    type="button"
                    onClick={() => setCurrentFolderId(bc.id)}
                    className={`min-h-[44px] md:min-h-0 inline-flex items-center px-2 py-1 rounded-md max-w-[180px] truncate ${
                      idx === breadcrumbs.length - 1 ? 'bg-elevated text-ink font-medium' : 'text-ink-2 hover:bg-hover hover:text-ink'
                    }`}
                  >
                    {bc.name}
                  </button>
                </div>
              ))}
            </div>
          )}

          {trashError ? (
            <div className="py-10 text-center space-y-2"><p role="alert" className="text-xs text-danger">{trashError}</p><button type="button" onClick={() => void loadData()} className="min-h-[44px] md:min-h-[36px] px-3.5 rounded-lg bg-elevated border border-[var(--border-subtle)] text-xs font-medium text-ink">Retry</button></div>
          ) : loading && visibleItems.length === 0 ? (
            <div aria-busy="true" className={viewMode === 'grid' ? 'grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5 gap-3' : 'space-y-2'}><span className="sr-only">Loading...</span>{Array.from({ length: 4 }, (_, i) => (<div key={i} className={viewMode === 'grid' ? 'h-32 rounded-xl aero-skeleton' : 'h-14 rounded-xl aero-skeleton'} />))}</div>
          ) : visibleItems.length === 0 ? (
            <p className="text-xs text-ink-muted py-12 text-center">
              {currentFolderId ? 'This trashed folder is empty.' : 'Trash is empty.'}
            </p>
          ) : (
            <>
              <div className={viewMode === 'grid' ? 'grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5 gap-3' : 'space-y-2'}>
                {visibleItems.slice(0, visibleLimit).map((n) => (
                  <TrashItemCard key={n.id} node={n} drive="normal" listMode={viewMode === 'list'} childCount={(childrenByParent.get(n.id) ?? []).length} selected={selectedId === n.id} restoring={restoringIds.has(n.id)} onSelect={setSelectedId} onOpenFolder={handleOpenFolder} onPreviewFile={handlePreviewFile} onRestore={restore} onDeletePermanent={deleteSingle} />
                ))}
              </div>
              {visibleItems.length > visibleLimit && (
                <div className="flex justify-center pt-1">
                  <button type="button" onClick={() => setVisibleLimit((n) => n + 60)} className="min-h-[44px] md:min-h-[36px] px-4 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-medium text-ink hover:bg-hover">
                    Show more ({visibleItems.length - visibleLimit} remaining)
                  </button>
                </div>
              )}
            </>
          )}
          <VaultTrashSection viewMode={viewMode} />
        </div>
      ) : (
        <TrashRepackPanel
          activeDrive={activeDrive}
          loading={loading}
          repackError={repackError}
          candidates={candidates}
          repackingIds={repackingIds}
          onRetry={() => void loadData()}
          onRepack={(blobId, folderName) => void handleRepack(blobId, folderName)}
        />
      )}
      <ResponsiveSheet open={repackConfirm !== null} onOpenChange={(v) => { if (!v) setRepackConfirm(null); }} title="Repack & Remove Trashed Files">
        <div className="space-y-4 text-xs">
          <p className="text-ink-2 leading-relaxed">
            &ldquo;{repackConfirm?.folderName || 'This folder'}&rdquo; still contains trashed files. Permanently remove them and repack now?
          </p>
          <div className="flex justify-end gap-2">
            <button type="button" onClick={() => setRepackConfirm(null)} className="min-h-[44px] md:min-h-[36px] px-3 rounded-lg bg-elevated border border-[var(--border-subtle)] text-ink font-medium">Cancel</button>
            <button type="button" onClick={() => { if (!repackConfirm) return; const { blobId, folderName } = repackConfirm; setRepackConfirm(null); void handleRepack(blobId, folderName, true); }} className="min-h-[44px] md:min-h-[36px] px-3 rounded-lg bg-[var(--status-danger-bg)] text-white hover:opacity-95 font-semibold">Remove &amp; Repack</button>
          </div>
        </div>
      </ResponsiveSheet>
    </div>
  );
}
