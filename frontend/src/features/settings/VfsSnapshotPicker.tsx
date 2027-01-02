import { useCallback, useEffect, useRef, useState } from 'react';
import { formatUserError } from '../../lib/formatUserError';
import { History, RefreshCw } from 'lucide-react';
import { apiRequest, formatBytes } from '../../lib/api';
import { useDriveStore } from '../../stores/useDriveStore';
import { useUiStore } from '../../stores/useUiStore';
import { useVaultStore } from '../../stores/useVaultStore';

interface RemoteSnapshotDTO {
  msg_id: number;
  drive: 'normal' | 'vault';
  tier: 'daily' | 'weekly' | 'manual';
  file_name: string;
  size_bytes: number;
  created_at: number;
}

const TIER_STYLES: Record<RemoteSnapshotDTO['tier'], string> = {
  daily: 'bg-[var(--accent-drive-soft)] text-drive border-[var(--accent-drive-border)]',
  weekly: 'bg-[var(--accent-drive-soft)] text-drive border-[var(--accent-drive-border)]',
  manual: 'bg-[var(--accent-vault-soft)] text-vault border-[var(--accent-vault-border)]',
};

const TIER_LABELS: Record<RemoteSnapshotDTO['tier'], string> = {
  daily: 'Daily',
  weekly: 'Weekly',
  manual: 'Manual',
};

export function VfsSnapshotPicker() {
  const [tab, setTab] = useState<'normal' | 'vault'>('normal');
  const [snapshots, setSnapshots] = useState<RemoteSnapshotDTO[]>([]);
  const [loading, setLoading] = useState(false);
  const [confirmMsgId, setConfirmMsgId] = useState<number | null>(null);
  const [restoringId, setRestoringId] = useState<number | null>(null);
  const offline = useUiStore((s) => s.offline);
  const showToast = useUiStore((s) => s.showToast);
  const vaultUnlocked = useVaultStore((s) => s.unlocked);
  const loadSeqRef = useRef(0);
  const restoringRef = useRef(false);

  const loadSnapshots = useCallback(async (drive: 'normal' | 'vault') => {
    if (offline) return;
    const seq = ++loadSeqRef.current;
    setLoading(true);
    try {
      const res = await apiRequest<{ snapshots?: RemoteSnapshotDTO[] }>(
        `/api/v1/vfs/snapshots?drive=${drive}`
      );
      if (seq !== loadSeqRef.current) return;
      setSnapshots(res.snapshots ?? []);
    } catch (err) {
      if (seq !== loadSeqRef.current) return;
      setSnapshots([]);
      showToast(formatUserError(err, 'Unable to load cloud snapshots.'));
    } finally {
      if (seq === loadSeqRef.current) setLoading(false);
    }
  }, [offline, showToast]);

  useEffect(() => {
    setConfirmMsgId(null);
    void loadSnapshots(tab);
  }, [tab, loadSnapshots]);

  const handleRestore = async (snap: RemoteSnapshotDTO) => {
    if (restoringRef.current) return;
    restoringRef.current = true;
    setRestoringId(snap.msg_id);
    try {
      await apiRequest('/api/v1/vfs/snapshots/restore', {
        method: 'POST',
        body: JSON.stringify({ drive: snap.drive, msg_id: snap.msg_id }),
      });
      const dateStr = new Date(snap.created_at * 1000).toLocaleString();
      if (snap.drive === 'vault' && useVaultStore.getState().unlocked) {
        await useVaultStore.getState().lockNow(false);
        showToast(`Restored Vault snapshot from ${dateStr}. Unlock Vault to view.`);
      } else {
        await Promise.all([useDriveStore.getState().fetchNodes(), useDriveStore.getState().fetchStats()]);
        showToast(`Restored snapshot from ${dateStr}`);
      }
      setConfirmMsgId(null);
    } catch (err) {
      showToast(formatUserError(err, 'Snapshot restore failed.'));
    } finally {
      restoringRef.current = false;
      setRestoringId(null);
    }
  };

  return (
    <div className="pt-3 border-t border-[var(--border-subtle)] space-y-2.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="inline-flex items-center gap-1.5 text-xs font-semibold text-ink">
          <History className="w-3.5 h-3.5 text-drive" />
          Time-Machine Snapshots
        </div>
        <div className="flex items-center gap-1.5">
          <div
            role="tablist"
            aria-label="Snapshot drive"
            onKeyDown={(e) => {
              if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
                e.preventDefault();
                const next = tab === 'normal' ? 'vault' : 'normal';
                setTab(next);
                document.getElementById(`vfs-snap-tab-${next}`)?.focus();
              }
            }}
            className="inline-flex rounded-lg bg-elevated p-0.5 border border-[var(--border-subtle)]"
          >
            {(['normal', 'vault'] as const).map((d) => (
              <button
                key={d}
                id={`vfs-snap-tab-${d}`}
                type="button"
                role="tab"
                aria-selected={tab === d}
                aria-controls="vfs-snap-panel"
                tabIndex={tab === d ? 0 : -1}
                onClick={() => setTab(d)}
                className={`min-h-[44px] md:min-h-[28px] px-2.5 py-1 rounded-md text-[11px] font-medium transition-colors ${
                  tab === d ? 'bg-surface text-ink shadow-sm' : 'text-ink-2 hover:text-ink'
                }`}
              >
                {d === 'normal' ? 'Normal Drive' : 'Vault'}
              </button>
            ))}
          </div>
          <button
            type="button"
            disabled={offline || loading}
            onClick={() => void loadSnapshots(tab)}
            className="min-h-[44px] min-w-[44px] md:min-h-[28px] md:min-w-0 px-2 rounded-lg bg-elevated border border-[var(--border-subtle)] text-[11px] text-ink-2 hover:text-ink inline-flex items-center justify-center gap-1 disabled:opacity-40"
            aria-label="Refresh snapshots"
          >
            <RefreshCw className={`w-3 h-3 ${loading ? 'animate-spin' : ''}`} />
          </button>
        </div>
      </div>

      <div id="vfs-snap-panel" role="tabpanel" aria-labelledby={`vfs-snap-tab-${tab}`}>
      {offline ? (
        <p className="text-[11px] text-ink-muted py-2">Offline — reconnect to load cloud snapshots for {tab === 'vault' ? 'Vault' : 'Normal Drive'}.</p>
      ) : loading ? (
        <p className="text-[11px] text-ink-muted py-2">Loading Telegram snapshots...</p>
      ) : snapshots.length === 0 ? (
        <p className="text-[11px] text-ink-muted py-2">No snapshots found for {tab === 'vault' ? 'Vault' : 'Normal Drive'}.</p>
      ) : (
        <div className="space-y-1.5 max-h-56 overflow-y-auto pr-0.5">
          {snapshots.map((snap) => (
            <div
              key={snap.msg_id}
              className="rounded-lg bg-elevated border border-[var(--border-subtle)] px-3 py-2 flex flex-wrap items-center justify-between gap-2"
            >
              <div className="min-w-0 space-y-0.5">
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className={`px-1.5 py-0.5 rounded border text-[11px] font-semibold ${TIER_STYLES[snap.tier]}`}>
                    {TIER_LABELS[snap.tier]}
                  </span>
                  <span className="text-[11px] font-medium text-ink tabular-nums">
                    {new Date(snap.created_at * 1000).toLocaleString()}
                  </span>
                </div>
                <div className="flex items-center gap-1.5 text-[11px] font-mono text-ink-muted min-w-0">
                  <span className="truncate">{snap.file_name}</span>
                  <span className="shrink-0 tabular-nums">• {formatBytes(snap.size_bytes)}</span>
                </div>
              </div>
              {confirmMsgId === snap.msg_id ? (
                <div className="flex items-center gap-1.5 shrink-0">
                  <button
                    type="button"
                    disabled={restoringId !== null}
                    onClick={() => void handleRestore(snap)}
                    className="min-h-[44px] md:min-h-[28px] px-2.5 rounded-lg bg-drive text-canvas text-[11px] font-semibold disabled:opacity-50"
                  >
                    {restoringId === snap.msg_id ? 'Restoring...' : 'Confirm'}
                  </button>
                  <button
                    type="button"
                    disabled={restoringId !== null}
                    onClick={() => setConfirmMsgId(null)}
                    className="min-h-[44px] md:min-h-[28px] px-2 rounded-lg bg-surface border border-[var(--border-subtle)] text-[11px] text-ink-2"
                  >
                    Cancel
                  </button>
                </div>
              ) : (
                <div className="flex items-center gap-2 shrink-0">
                  {snap.drive === 'vault' && vaultUnlocked && (
                    <span className="text-[11px] text-ink-muted">Lock Vault to restore</span>
                  )}
                  <button
                    type="button"
                    disabled={offline || restoringId !== null || (snap.drive === 'vault' && vaultUnlocked)}
                    onClick={() => setConfirmMsgId(snap.msg_id)}
                    className="min-h-[44px] md:min-h-[28px] px-2.5 rounded-lg bg-surface border border-[var(--border-subtle)] text-[11px] font-medium text-ink hover:bg-hover shrink-0 disabled:opacity-40"
                  >
                    Restore
                  </button>
                </div>
              )}
            </div>
          ))}
        </div>
      )}
      </div>
    </div>
  );
}
