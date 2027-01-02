import { useCallback, useEffect, useRef, useState } from 'react';
import { GitMerge, X } from 'lucide-react';
import { useAnimatedPresence } from '../../hooks/useAnimatedPresence';
import { useFocusTrap } from '../../hooks/useFocusTrap';
import { apiRequest, formatBytes } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';
import { useUiStore } from '../../stores/useUiStore';
import type { ConflictDTO } from '../../lib/types';

interface ConflictDiffModalProps {
  conflict: ConflictDTO;
}

const OP_LABELS: Record<string, string> = {
  rename: 'Renamed',
  move: 'Moved',
  update: 'Updated',
  create: 'Created',
  delete: 'Deleted',
  trash: 'Moved to Trash',
  restore: 'Restored',
};

function parseSide(side: ConflictDTO['local']) {
  try {
    const p = JSON.parse(side.payload_json) as { name?: string; path?: string; size_bytes?: number; updated_at?: number };
    return {
      action: OP_LABELS[side.op.toLowerCase()] ?? side.op,
      name: p.name || p.path || '',
      size: typeof p.size_bytes === 'number' && p.size_bytes >= 0 ? formatBytes(p.size_bytes) : '',
      modified: typeof p.updated_at === 'number' && p.updated_at > 0 ? new Date(p.updated_at * 1000).toLocaleString() : '',
    };
  } catch {
    return { action: OP_LABELS[side.op.toLowerCase()] ?? side.op, name: '', size: '', modified: '' };
  }
}

function conflictItemName(c: ConflictDTO): string {
  return parseSide(c.local).name || parseSide(c.remote).name || 'This item';
}

export function ConflictDiffModal({ conflict }: ConflictDiffModalProps) {
  const removeConflict = useUiStore((s) => s.removeConflict);
  const showToast = useUiStore((s) => s.showToast);
  const [busy, setBusy] = useState(false);
  const [showRaw, setShowRaw] = useState(false);
  const [closing, setClosing] = useState(false);
  const { rendered, exiting } = useAnimatedPresence(!closing);
  const closeTimerRef = useRef<number | null>(null);
  const dialogRef = useRef<HTMLDivElement | null>(null);
  useFocusTrap(dialogRef, true);

  useEffect(() => () => {
    if (closeTimerRef.current !== null) { window.clearTimeout(closeTimerRef.current); closeTimerRef.current = null; }
  }, []);

  const defer = useCallback(() => {
    if (busy) return;
    setClosing(true);
  }, [busy]);

  useEffect(() => {
    const onBack = (e: Event) => {
      e.preventDefault();
      defer();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !busy) {
        e.preventDefault();
        defer();
      }
    };
    window.addEventListener('aerodrive:close-local-overlays', onBack);
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('aerodrive:close-local-overlays', onBack);
      window.removeEventListener('keydown', onKey);
    };
  }, [busy, defer]);

  const resolve = async (choice: 'keep_local' | 'keep_cloud' | 'keep_both') => {
    if (busy) return;
    setBusy(true);
    try {
      await apiRequest(`/api/v1/sync/conflicts/${encodeURIComponent(conflict.id)}/resolve`, {
        method: 'POST',
        body: JSON.stringify({ resolution: choice }),
      });
      setClosing(true);
      if (closeTimerRef.current !== null) window.clearTimeout(closeTimerRef.current);
      closeTimerRef.current = window.setTimeout(() => {
        closeTimerRef.current = null;
        removeConflict(conflict.id);
      }, 120);
      showToast(`Conflict resolved (${choice.replace('_', ' ')}).`);
    } catch (err) {
      showToast(formatUserError(err, 'Failed to resolve conflict'));
    } finally {
      setBusy(false);
    }
  };

  const localInfo = parseSide(conflict.local);
  const remoteInfo = parseSide(conflict.remote);

  if (!rendered) return null;
  return (
    <div className={`aero-modal-backdrop z-[var(--z-nested-modal)] ${exiting ? 'aero-backdrop-exit pointer-events-none' : ''}`}>
      <div ref={dialogRef} role="dialog" aria-modal="true" aria-label="Resolve sync conflict" className={`aero-modal rounded-2xl w-full max-w-lg max-h-[96%] overflow-y-auto p-5 space-y-4 ${exiting ? 'aero-exit pointer-events-none' : 'aero-modal-pop'}`}>
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <GitMerge className="w-5 h-5 text-warn" />
            <h2 className="text-base font-semibold">Sync Conflict Detected</h2>
          </div>
          <button
            type="button"
            disabled={busy}
            onClick={defer}
            aria-label="Decide later and close conflict dialog"
            className="min-h-[44px] min-w-[44px] sm:min-h-[32px] sm:min-w-[32px] inline-flex items-center justify-center rounded-lg hover:bg-hover text-ink-2 disabled:opacity-50"
          >
            <X className="w-4 h-4" />
          </button>
        </div>
        <p className="text-xs text-ink-2">
          <span className="font-medium text-ink">{conflictItemName(conflict)}</span> was edited on two
          devices. Choose an option below to resolve this conflict:
        </p>

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5 text-xs">
          <div className="p-3 rounded-xl bg-elevated border border-[var(--border-subtle)] space-y-1">
            <p className="font-semibold text-drive">This Device</p>
            <p className="text-ink-2">Action: <span className="text-ink">{localInfo.action}</span></p>
            {localInfo.name && <p className="text-ink-2 truncate">Name: <span className="text-ink">{localInfo.name}</span></p>}
            {localInfo.size && <p className="text-ink-2">Size: <span className="text-ink font-mono">{localInfo.size}</span></p>}
            {localInfo.modified && <p className="text-ink-2 text-[11px]">Modified: {localInfo.modified}</p>}
          </div>
          <div className="p-3 rounded-xl bg-elevated border border-[var(--border-subtle)] space-y-1">
            <p className="font-semibold text-vault">Cloud</p>
            <p className="text-ink-2">Action: <span className="text-ink">{remoteInfo.action}</span></p>
            {remoteInfo.name && <p className="text-ink-2 truncate">Name: <span className="text-ink">{remoteInfo.name}</span></p>}
            {remoteInfo.size && <p className="text-ink-2">Size: <span className="text-ink font-mono">{remoteInfo.size}</span></p>}
            {remoteInfo.modified && <p className="text-ink-2 text-[11px]">Modified: {remoteInfo.modified}</p>}
          </div>
        </div>

        <button type="button" aria-expanded={showRaw} aria-controls="conflict-raw-diff" onClick={() => setShowRaw((v) => !v)} className="min-h-[44px] sm:min-h-0 py-1.5 inline-flex items-center text-[11px] text-ink-muted hover:text-ink underline">
          {showRaw ? 'Hide technical details' : 'Technical details'}
        </button>
        {showRaw && (
          <div id="conflict-raw-diff" className="grid grid-cols-1 sm:grid-cols-2 gap-2 text-[10px] font-mono text-ink-2">
            <pre className="p-2 rounded-lg bg-canvas border border-[var(--border-subtle)] whitespace-pre-wrap break-all">{conflict.local.payload_json}</pre>
            <pre className="p-2 rounded-lg bg-canvas border border-[var(--border-subtle)] whitespace-pre-wrap break-all">{conflict.remote.payload_json}</pre>
          </div>
        )}

        <div className={`grid gap-2 ${conflict.drive === 'vault' ? 'grid-cols-2' : 'grid-cols-3'}`}>
          <button type="button" disabled={busy} onClick={() => void resolve('keep_local')} className="min-h-[44px] md:min-h-[42px] rounded-xl bg-[var(--accent-drive-soft)] border border-[var(--accent-drive-border)] text-drive text-xs font-semibold disabled:opacity-50">Keep Local</button>
          <button type="button" disabled={busy} onClick={() => void resolve('keep_cloud')} className="min-h-[44px] md:min-h-[42px] rounded-xl bg-[var(--accent-vault-soft)] border border-[var(--accent-vault-border)] text-vault text-xs font-semibold disabled:opacity-50">Keep Cloud</button>
          {conflict.drive !== 'vault' && (
            <button type="button" disabled={busy} onClick={() => void resolve('keep_both')} className="min-h-[44px] md:min-h-[42px] rounded-xl bg-elevated text-ink text-xs font-semibold disabled:opacity-50">Keep Both</button>
          )}
        </div>
        <div className="flex justify-end">
          <button type="button" disabled={busy} onClick={defer} className="min-h-[44px] sm:min-h-[36px] px-3 rounded-lg text-xs text-ink-2 hover:text-ink disabled:opacity-50">
            Decide Later
          </button>
        </div>
      </div>
    </div>
  );
}
