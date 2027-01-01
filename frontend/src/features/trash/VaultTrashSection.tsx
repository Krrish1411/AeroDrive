import { useCallback, useEffect, useMemo, useState } from 'react';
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
  const [busy, setBusy] = useState(false);

  const loadVaultTrash = useCallback(async () => {
    if (!unlocked) {
      setItems([]);
      setCurrentFolderId(null);
      return;
    }
    setLoading(true);
    try {
      const list = await fetchAllNodesPaginated('/api/v1/nodes?drive=vault&trashed=true');
      setItems(list);
      setCurrentFolderId((cur) => (cur && list.some((n) => n.id === cur) ? cur : null));
    } catch {
      setItems([]);
      setCurrentFolderId(null);
    } finally {
      setLoading(false);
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

  const restoreVaultNode = async (id: string) => {
    try {
      await apiRequest('/api/v1/nodes/restore', {
        method: 'POST',
        body: JSON.stringify({ drive: 'vault', node_ids: [id] }),
      });
      showToast('Restored from Vault Trash.');
      await loadVaultTrash();
    } catch (err) {
      showToast(formatUserError(err, 'Vault restore failed'));
    }
  };

  const deleteVaultNode = async (id: string, name: string) => {
    try {
      await apiRequest('/api/v1/nodes/delete', {
        method: 'POST',
        body: JSON.stringify({ drive: 'vault', node_ids: [id] }),
      });
      showToast(`Permanently deleted "${name}" from Vault.`);
      await loadVaultTrash();
    } catch (err) {
      showToast(formatUserError(err, 'Vault permanent delete failed'));
    }
  };

  const emptyVaultTrash = async () => {
    if (items.length === 0 || busy) return;
    setBusy(true);
    try {
      await emptyAllTrashedNodes('vault', items);
      showToast('Vault Trash permanently emptied.');
      await loadVaultTrash();
    } catch (err) {
      showToast(formatUserError(err, 'Failed to empty Vault Trash'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="rounded-xl bg-surface border border-[var(--border-subtle)] overflow-hidden">
      <button
        type="button"
        onClick={() => setExpanded((v) => !v)}
        className="w-full px-3.5 py-3 flex items-center justify-between gap-2 text-left hover:bg-hover/40 transition-colors"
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
            {unlocked ? `${items.length} item${items.length === 1 ? '' : 's'}` : 'Locked'}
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
                className="min-h-[34px] px-3 rounded-lg bg-vault text-canvas text-xs font-semibold inline-flex items-center gap-1.5 shrink-0"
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
                        className="min-h-[30px] px-2 rounded-lg bg-elevated hover:bg-hover text-xs text-ink inline-flex items-center gap-1"
                      >
                        <ArrowLeft className="w-3.5 h-3.5" /> Back
                      </button>
                      <button type="button" onClick={() => setCurrentFolderId(null)} className="text-[11px] text-ink-2 hover:text-ink underline">
                        Vault Trash
                      </button>
                      {breadcrumbs.map((b) => (
                        <span key={b.id} className="inline-flex items-center gap-1 text-[11px] text-ink">
                          <ChevronRight className="w-3 h-3 text-ink-muted" />
                          <button type="button" onClick={() => setCurrentFolderId(b.id)} className="hover:underline truncate max-w-[140px]">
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
              {loading ? (
                <p className="text-xs text-ink-muted py-4 text-center">Loading Vault Trash...</p>
              ) : items.length === 0 ? (
                <p className="text-xs text-ink-muted py-4 text-center">Vault Trash is empty.</p>
              ) : (
                <div className={viewMode === 'grid' ? 'grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5 gap-3' : 'space-y-2'}>
                  {visibleItems.map((n) => (
                    <TrashItemCard
                      key={n.id}
                      node={n}
                      drive="vault"
                      listMode={viewMode === 'list'}
                      childCount={childrenByParent.get(n.id)?.length ?? 0}
                      onOpenFolder={(folder) => setCurrentFolderId(folder.id)}
                      onPreviewFile={(file) => useUiStore.getState().openPlayer(file, 'vault')}
                      onRestore={(id) => void restoreVaultNode(id)}
                      onDeletePermanent={deleteVaultNode}
                    />
                  ))}
                </div>
              )}
            </>
          )}
        </div>
      )}
    </section>
  );
}
