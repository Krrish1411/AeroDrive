import { useEffect } from 'react';
import { GitMerge } from 'lucide-react';
import { apiRequest } from '../../lib/api';
import { useUiStore } from '../../stores/useUiStore';
import type { ConflictDTO } from '../../lib/types';

interface ConflictDiffModalProps {
  conflict: ConflictDTO;
}

function conflictItemName(c: ConflictDTO): string {
  for (const raw of [c.local.payload_json, c.remote.payload_json]) {
    try {
      const parsed = JSON.parse(raw) as { name?: string; path?: string };
      if (parsed?.name) return parsed.name;
      if (parsed?.path) return parsed.path;
    } catch { /* ignore */ }
  }
  return 'This item';
}

export function ConflictDiffModal({ conflict }: ConflictDiffModalProps) {
  const removeConflict = useUiStore((s) => s.removeConflict);
  const showToast = useUiStore((s) => s.showToast);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') removeConflict(conflict.id);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [conflict.id, removeConflict]);

  const resolve = async (choice: 'keep_local' | 'keep_cloud' | 'keep_both') => {
    try {
      await apiRequest(`/api/v1/sync/conflicts/${encodeURIComponent(conflict.id)}/resolve`, {
        method: 'POST',
        body: JSON.stringify({ resolution: choice }),
      });
      removeConflict(conflict.id);
      showToast(`Conflict resolved (${choice.replace('_', ' ')}).`);
    } catch (err) {
      showToast(err instanceof Error ? err.message : 'Failed to resolve conflict');
    }
  };

  return (
    <div className="fixed inset-0 z-[60] flex items-center justify-center bg-black/75 backdrop-blur-[3px] p-3">
      <div role="dialog" aria-modal="true" aria-label="Resolve sync conflict" className="aero-modal rounded-2xl w-full max-w-lg max-h-[96%] overflow-y-auto p-5 space-y-4 aero-enter">
        <div className="flex items-center gap-2">
          <GitMerge className="w-5 h-5 text-warn" />
          <h2 className="text-base font-semibold">Sync Conflict Detected</h2>
        </div>
        <p className="text-xs text-ink-2">
          <span className="font-medium text-ink">{conflictItemName(conflict)}</span> was edited on two
          devices. Choose which version to keep:
        </p>

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5 text-xs">
          <div className="p-3 rounded-xl bg-elevated border border-[var(--border-subtle)] space-y-1">
            <p className="font-semibold text-drive">This Device ({conflict.local.op})</p>
            <p className="font-mono text-[11px] text-ink-2 break-all">
              {conflict.local.payload_json}
            </p>
          </div>
          <div className="p-3 rounded-xl bg-elevated border border-[var(--border-subtle)] space-y-1">
            <p className="font-semibold text-vault">Cloud ({conflict.remote.op})</p>
            <p className="font-mono text-[11px] text-ink-2 break-all">
              {conflict.remote.payload_json}
            </p>
          </div>
        </div>

        <div className={`grid gap-2 ${conflict.drive === 'vault' ? 'grid-cols-2' : 'grid-cols-3'}`}>
          <button
            type="button"
            onClick={() => void resolve('keep_local')}
            className="min-h-[42px] rounded-xl bg-[var(--accent-drive-soft)] border border-[var(--accent-drive-border)] text-drive text-xs font-semibold"
          >
            Keep Local
          </button>
          <button
            type="button"
            onClick={() => void resolve('keep_cloud')}
            className="min-h-[42px] rounded-xl bg-[var(--accent-vault-soft)] border border-[var(--accent-vault-border)] text-vault text-xs font-semibold"
          >
            Keep Cloud
          </button>
          {conflict.drive !== 'vault' && (
            <button
              type="button"
              onClick={() => void resolve('keep_both')}
              className="min-h-[42px] rounded-xl bg-elevated text-ink text-xs font-semibold"
            >
              Keep Both
            </button>
          )}
        </div>
      </div>
    </div>
  );
}
