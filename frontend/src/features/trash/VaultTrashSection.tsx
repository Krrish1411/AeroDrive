import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { formatUserError } from '../../lib/formatUserError';
import { ArrowLeft, ChevronDown, ChevronRight, Lock, Shield } from 'lucide-react';
import { apiRequest } from '../../lib/api';
import { useDriveStore } from '../../stores/useDriveStore';
import { useUiStore } from '../../stores/useUiStore';
import { useVaultStore } from '../../stores/useVaultStore';
import { HoldToConfirmButton } from '../../components/HoldToConfirmButton';
import type { NodeDTO } from '../../lib/types';
import { TrashItemCard } from './TrashItemCard';
import { buildTrashTree, emptyAllTrashedNodes, fetchAllNodesPaginated } from './trashHelpers';

interface VaultTrashSectionProps {
  viewMode: 'grid' | 'list';
}

export function VaultTrashSection({ viewMode }: VaultTrashSectionProps) {
  const unlocked = useVaultStore((s) => s.unlocked);
  const showToast = useUiStore((s) => s.showToast);
  const [expanded, setExpanded] = useState(true);
  const [items, setItems] = useState<NodeDTO[]>([]);
  const [currentFolderId, setCurrentFolderId] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [restoringIds, setRestoringIds] = useState<Set<string>>(() => new Set());
  const [visibleLimit, setVisibleLimit] = useState(60);
  const loadSeqRef = useRef(0);
  const restoringLockRef = useRef<Set<string>>(new Set());
  const deletingLockRef = useRef<Set<string>>(new Set());
  const emptyingRef = useRef(false);

  const loadVaultTrash = useCallback(async () => {
    const seq = ++loadSeqRef.current;
    if (!unlocked) {
      setItems([]);
      setCurrentFolderId(null);
      setLoadError(null);
      return;
    }
    setLoading(true);
    setLoadError(null);
    try {
      const list = await fetchAllNodesPaginated('/api/v1/nodes?drive=vault&trashed=true');
      if (seq !== loadSeqRef.current) return;
      setItems(list);
      setCurrentFolderId((cur) => (cur && list.some((n) => n.id === cur) ? cur : null));
    } catch (err) {
      if (seq !== loadSeqRef.current) return;
      setItems([]);
      setCurrentFolderId(null);
      setLoadError(formatUserError(err, 'Unable to load Vault Trash right now.'));
    } finally {
      if (seq === loadSeqRef.current) setLoading(false);
    }
  }, [unlocked]);

  const { topLevelTrashed, childrenByParent, breadcrumbs } = useMemo(
    () => buildTrashTree(items, currentFolderId),
    [items, currentFolderId]
  );
  const visibleItems = currentFolderId ? (childrenByParent.get(currentFolderId) ?? []) : topLevelTrashed;

  useEffect(() => {
    void loadVaultTrash();
  }, [loadVaultTrash]);

  useEffect(() => {
    if (!unlocked) return;
    const onRefresh = () => { void loadVaultTrash(); };
    window.addEventListener('aerodrive:drive-refresh', onRefresh);
    return () => window.removeEventListener('aerodrive:drive-refresh', onRefresh);
  }, [unlocked, loadVaultTrash]);

  const restoreVaultNode = useCallback(async (id: string) => {
    if (restoringLockRef.current.has(id)) return;
    restoringLockRef.current.add(id);
    setRestoringIds((s) => new Set(s).add(id));
    try {
      await apiRequest('/api/v1/nodes/restore', {
        method: 'POST',
        body: JSON.stringify({ drive: 'vault', node_ids: [id] }),
      });
      showToast('Restored from Vault Trash.');
      await loadVaultTrash();
      void useDriveStore.getState().fetchStats();
    } catch (err) {
      showToast(formatUserError(err, 'Vault restore failed'));
    } finally {
      restoringLockRef.current.delete(id);
      setRestoringIds((s) => { const n = new Set(s); n.delete(id); return n; });
    }
  }, [loadVaultTrash, showToast]);

  const deleteVaultNode = useCallback(async (id: string) => {
    if (deletingLockRef.current.has(id)) return;
    deletingLockRef.current.add(id);
    try {
      await apiRequest('/api/v1/nodes/delete', {
        method: 'POST',
        body: JSON.stringify({ drive: 'vault', node_ids: [id] }),
      });
      showToast('Permanently deleted item from Vault.');
      await loadVaultTrash();
      void useDriveStore.getState().fetchStats();
    } catch (err) {
      showToast(formatUserError(err, 'Vault permanent delete failed'));
    } finally {
      deletingLockRef.current.delete(id);
    }
  }, [loadVaultTrash, showToast]);

  const handleOpenFolder = useCallback((folder: NodeDTO) => setCurrentFolderId(folder.id), []);
  const handlePreviewFile = useCallback((file: NodeDTO) => useUiStore.getState().openPlayer(file, 'vault'), []);

  const emptyVaultTrash = async () => {
    if (items.length === 0 || emptyingRef.current || busy) return;
    emptyingRef.current = true;
    setBusy(true);
    try {
      const res = await emptyAllTrashedNodes('vault', items);
      if (res.error) {
        showToast(res.deletedCount > 0 ? `Deleted ${res.deletedCount} Vault items before error (${res.failedCount} remaining): ${formatUserError(res.error, 'Empty failed')}` : formatUserError(res.error, 'Failed to empty Vault Trash'));
      } else {
        showToast('Vault Trash permanently emptied.');
      }
      await loadVaultTrash();
      void useDriveStore.getState().fetchStats();
    } finally {
      emptyingRef.current = false;
      setBusy(false);
    }
  };

  return (
    <section className="rounded-xl bg-surface border border-[var(--border-subtle)] overflow-hidden">
      <button
        type="button"
        aria-expanded={expanded}
        onClick={() => setExpanded((v) => !v)}
        className="w-full min-h-[44px] px-3.5 py-3 flex items-center justify-between gap-2 text-left hover:bg-hover/40 transition-colors"
      >
        <div className="flex items-center gap-2 min-w-0">
          {unlocked ? (
            <Shield className="w-4 h-4 text-vault shrink-0" />
          ) : (
            <Lock className="w-4 h-4 text-ink-2 shrink-0" />
          )}
          <span className="text-xs font-semibold text-ink truncate">Encrypted Vault Trash</span>
          <span
            className={`px-2 py-0.5 rounded-full text-[10px] font-medium border shrink-0 ${
              unlocked
                ? 'bg-[var(--accent-vault-soft)] text-vault border-[var(--accent-vault-border)]'
                : 'bg-elevated text-ink-2 border-[var(--border-subtle)]'
            }`}
          >
            {unlocked ? `${topLevelTrashed.length} item${topLevelTrashed.length === 1 ? '' : 's'}` : 'Locked'}
          </span>
        </div>
        {expanded ? (
          <ChevronDown className="w-4 h-4 text-ink-2 shrink-0" />
        ) : (
          <ChevronRight className="w-4 h-4 text-ink-2 shrink-0" />
        )}
      </button>

      {expanded && (
        <div className="px-3.5 pb-3.5 pt-1 border-t border-[var(--border-subtle)] space-y-3">
          {!unlocked ? (
            <div className="flex flex-wrap items-center justify-between gap-2 py-2">
              <p className="text-xs text-ink-2">
                Vault is locked. Unlock Vault to view or empty trashed encrypted files.
              </p>
              <button
                type="button"
                onClick={() => {
                  useDriveStore.getState().setDrive('vault');
                  useUiStore.getState().setActiveView('vault');
                }}
                className="min-h-[44px] md:min-h-[34px] px-3 rounded-lg bg-vault text-canvas text-xs font-semibold inline-flex items-center gap-1.5 shrink-0"
              >
                <Lock className="w-3.5 h-3.5" /> Unlock Vault
              </button>
            </div>
          ) : (
            <>
              <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
                <div className="flex flex-wrap items-center gap-1.5 min-w-0">
                  {currentFolderId !== null ? (
                    <>
                      <button
                        type="button"
                        onClick={() => {
                          const parent = breadcrumbs.length > 1 ? breadcrumbs[breadcrumbs.length - 2].id : null;
                          setCurrentFolderId(parent);
                        }}
                        className="min-h-[44px] md:min-h-[30px] px-2.5 rounded-lg bg-elevated hover:bg-hover text-xs text-ink inline-flex items-center gap-1"
                      >
                        <ArrowLeft className="w-3.5 h-3.5" /> Back
                      </button>
                      <button type="button" onClick={() => setCurrentFolderId(null)} className="min-h-[44px] md:min-h-0 px-1.5 text-[11px] text-ink-2 hover:text-ink underline">
                        Vault Trash
                      </button>
                      {breadcrumbs.map((b) => (
                        <span key={b.id} className="inline-flex items-center gap-1 text-[11px] text-ink">
                          <ChevronRight className="w-3 h-3 text-ink-muted" />
                          <button type="button" onClick={() => setCurrentFolderId(b.id)} className="min-h-[44px] md:min-h-0 px-1 hover:underline truncate max-w-[140px]">
                            {b.name}
                          </button>
                        </span>
                      ))}
                    </>
                  ) : (
                    <span className="text-[11px] font-semibold uppercase tracking-wide text-ink-muted">
                      Vault Files
                    </span>
                  )}
                </div>
                {items.length > 0 && (
                  <HoldToConfirmButton
                    label="Hold to Empty Vault Trash"
                    onConfirmed={() => emptyVaultTrash()}
                  />
                )}
              </div>
              {loadError ? (
                <div className="py-6 text-center space-y-2">
                  <p role="alert" className="text-xs text-danger">{loadError}</p>
                  <button type="button" onClick={() => void loadVaultTrash()} className="min-h-[44px] md:min-h-[34px] px-3.5 rounded-lg bg-elevated border border-[var(--border-subtle)] text-xs font-medium text-ink">
                    Retry
                  </button>
                </div>
              ) : loading ? (
                <p className="text-xs text-ink-muted py-4 text-center">Loading Vault Trash...</p>
              ) : items.length === 0 ? (
                <p className="text-xs text-ink-muted py-4 text-center">Vault Trash is empty.</p>
              ) : (
                <>
                  <div className={viewMode === 'grid' ? 'grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5 gap-3' : 'space-y-2'}>
                    {visibleItems.slice(0, visibleLimit).map((n) => (
                      <TrashItemCard
                        key={n.id}
                        node={n}
                        drive="vault"
                        listMode={viewMode === 'list'}
                        childCount={childrenByParent.get(n.id)?.length ?? 0}
                        restoring={restoringIds.has(n.id)}
                        onOpenFolder={handleOpenFolder}
                        onPreviewFile={handlePreviewFile}
                        onRestore={restoreVaultNode}
                        onDeletePermanent={deleteVaultNode}
                      />
                    ))}
                  </div>
                  {visibleItems.length > visibleLimit && (
                    <div className="flex justify-center pt-1">
                      <button type="button" onClick={() => setVisibleLimit((n) => n + 60)} className="min-h-[44px] md:min-h-[34px] px-4 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-medium text-ink hover:bg-hover">
                        Show more ({visibleItems.length - visibleLimit} remaining)
                      </button>
                    </div>
                  )}
                </>
              )}
            </>
          )}
        </div>
      )}
    </section>
  );
}
