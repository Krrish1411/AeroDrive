import { useEffect, useMemo, useState } from 'react';
import { PackageCheck, RotateCcw, Trash2 } from 'lucide-react';
import { apiRequest, formatBytes } from '../../lib/api';
import { useDriveStore } from '../../stores/useDriveStore';
import { useUiStore } from '../../stores/useUiStore';
import { HoldToConfirmButton } from '../../components/HoldToConfirmButton';
import type { NodeDTO, RepackCandidateDTO } from '../../lib/types';

export default function TrashAndRepackView() {
  const [tab, setTab] = useState<'trash' | 'repack'>('trash');
  const [trashed, setTrashed] = useState<NodeDTO[]>([]);
  const [candidates, setCandidates] = useState<RepackCandidateDTO[]>([]);
  const [repackingId, setRepackingId] = useState<string | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const drive = useDriveStore((s) => s.drive);
  const showToast = useUiStore((s) => s.showToast);

  const loadData = async () => {
    setLoadError(null);
    try {
      const [tRes, rRes] = await Promise.all([
        apiRequest<{ items: NodeDTO[] }>(`/api/v1/nodes?drive=${drive}&trashed=true&limit=200`),
        apiRequest<{ candidates: RepackCandidateDTO[] }>(`/api/v1/repack/candidates?drive=${drive}`),
      ]);
      setTrashed(tRes.items ?? []);
      setCandidates(rRes.candidates ?? []);
    } catch (err) {
      setTrashed([]);
      setCandidates([]);
      setLoadError(err instanceof Error ? err.message : 'Unable to load Trash right now.');
    }
  };

  const deleteSingle = async (id: string, name: string) => {
    try {
      await apiRequest('/api/v1/nodes/delete', {
        method: 'POST',
        body: JSON.stringify({ drive, node_ids: [id] }),
      });
      showToast(`Permanently deleted "${name}".`);
      await loadData();
    } catch (err) {
      showToast(err instanceof Error ? err.message : 'Permanent delete failed');
    }
  };

  useEffect(() => {
    void loadData();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [drive]);

  const restore = async (id: string) => {
    await apiRequest('/api/v1/nodes/restore', {
      method: 'POST',
      body: JSON.stringify({ drive, node_ids: [id] }),
    });
    showToast('Restored from Trash.');
    await loadData();
  };

  const handleRepack = async (blobId: string) => {
    setRepackingId(blobId);
    try {
      const res = await apiRequest<{ reclaimed_bytes: number }>(
        `/api/v1/repack/${encodeURIComponent(blobId)}?drive=${drive}`,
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

  const { topLevelTrashed, childCountByParent } = useMemo(() => {
    const trashedIdSet = new Set(trashed.map((n) => n.id));
    const counts = new Map<string, number>();
    for (const n of trashed) {
      if (n.parent_id && trashedIdSet.has(n.parent_id)) {
        counts.set(n.parent_id, (counts.get(n.parent_id) ?? 0) + 1);
      }
    }
    return {
      topLevelTrashed: trashed.filter((n) => !n.parent_id || !trashedIdSet.has(n.parent_id)),
      childCountByParent: counts,
    };
  }, [trashed]);

  const emptyTrash = async () => {
    if (trashed.length === 0) return;
    await apiRequest('/api/v1/nodes/delete', {
      method: 'POST',
      body: JSON.stringify({ drive, node_ids: trashed.map((n) => n.id) }),
    });
    showToast('Trash permanently emptied.');
    await loadData();
  };

  return (
    <div className="flex-1 overflow-y-auto p-4 md:p-6 pb-24 md:pb-8 space-y-4 max-w-4xl">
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

        {tab === 'trash' && trashed.length > 0 && (
          <HoldToConfirmButton label="Hold to Empty Trash" onConfirmed={() => emptyTrash()} />
        )}
      </div>

      {tab === 'trash' ? (
        <div className="space-y-2">
          {loadError ? (
            <p className="text-xs text-danger py-10 text-center">{loadError}</p>
          ) : topLevelTrashed.length === 0 ? (
            <p className="text-xs text-ink-muted py-12 text-center">Trash is empty.</p>
          ) : (
            topLevelTrashed.map((n) => {
              const childCount = childCountByParent.get(n.id) ?? 0;
              return (
              <div
                key={n.id}
                className="flex items-center justify-between gap-3 p-3 rounded-xl bg-surface border border-[var(--border-subtle)]"
              >
                <div className="min-w-0">
                  <p className="text-xs font-medium text-ink truncate">{n.name}</p>
                  <p className="text-[11px] font-mono text-ink-muted tabular-nums">
                    {childCount > 0 ? `${childCount} item(s) inside • Soft-deleted` : `${formatBytes(n.size_bytes)} • Soft-deleted`}
                  </p>
                </div>
                <div className="flex flex-wrap items-center gap-1.5 shrink-0">
                  <button
                    type="button"
                    onClick={() => void restore(n.id)}
                    className="min-h-[34px] px-3 rounded-lg bg-elevated hover:bg-hover text-xs text-drive inline-flex items-center gap-1.5 aero-press"
                  >
                    <RotateCcw className="w-3.5 h-3.5" /> Restore
                  </button>
                  <HoldToConfirmButton
                    label="Hold to Delete"
                    holdMs={1200}
                    className="min-h-[34px] px-2.5 text-[11px]"
                    onConfirmed={() => deleteSingle(n.id, n.name)}
                  />
                </div>
              </div>
              );
            })
          )}
        </div>
      ) : (
        <div className="space-y-2">
          <p className="text-[11px] text-ink-2">
            Re-pack downloads active files, removes deleted bloat, and uploads a clean ZIP (uses internet bandwidth).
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
                    {formatBytes(c.dead_bytes)} wasted / {formatBytes(c.size_bytes)} (
                    {c.dead_pct.toFixed(1)}%)
                    {typeof c.active_files === 'number' && c.active_files > 0
                      ? ` • ${c.active_files} active`
                      : ''}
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
