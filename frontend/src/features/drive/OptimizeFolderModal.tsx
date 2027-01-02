import { useEffect, useState } from 'react';
import { createPortal } from 'react-dom';
import { AlertTriangle, PackageCheck, X } from 'lucide-react';
import { useAnimatedPresence } from '../../hooks/useAnimatedPresence';
import { useFocusTrap } from '../../hooks/useFocusTrap';
import { useRef } from 'react';
import { apiRequest } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';
import { useDriveStore } from '../../stores/useDriveStore';
import { useUiStore } from '../../stores/useUiStore';
import type { DriveType, NodeDTO } from '../../lib/types';

interface OptimizeFolderModalProps {
  open: boolean;
  node: NodeDTO;
  drive: DriveType;
  onClose: () => void;
}

export function OptimizeFolderModal({ open, node, drive, onClose }: OptimizeFolderModalProps) {
  const [step, setStep] = useState<'confirm' | 'purge_trashed'>('confirm');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const busyRef = useRef(false);
  const showToast = useUiStore((s) => s.showToast);
  const dialogRef = useRef<HTMLDivElement | null>(null);
  useFocusTrap(dialogRef, open);

  useEffect(() => {
    setStep('confirm');
    setError(null);
  }, [open, node.id]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape' && !busy) { e.stopPropagation(); onClose(); } };
    const onBack = (e: Event) => { e.preventDefault(); if (!busy) onClose(); };
    window.addEventListener('keydown', onKey);
    window.addEventListener('aerodrive:close-local-overlays', onBack);
    return () => { window.removeEventListener('keydown', onKey); window.removeEventListener('aerodrive:close-local-overlays', onBack); };
  }, [open, busy, onClose]);

  const { rendered, exiting } = useAnimatedPresence(open);
  if (!rendered) return null;

  const runOptimize = async (purgeTrashed: boolean) => {
    if (busyRef.current || busy) return;
    busyRef.current = true;
    setBusy(true);
    setError(null);
    try {
      const qs = purgeTrashed ? `drive=${drive}&purge_trashed=true` : `drive=${drive}`;
      await apiRequest(`/api/v1/repack/folder/${encodeURIComponent(node.id)}?${qs}`, {
        method: 'POST',
      });
      showToast(`Finished optimizing "${node.name}".`);
      void Promise.all([
        useDriveStore.getState().fetchNodes({ silent: true }),
        useDriveStore.getState().fetchStats(),
      ]);
      onClose();
    } catch (err) {
      const msg = String((err as { message?: unknown } | null)?.message ?? err ?? '');
      if (!purgeTrashed && msg.includes('REPACK_HAS_TRASHED')) {
        setStep('purge_trashed');
        return;
      }
      setError(formatUserError(err, 'Optimization failed'));
    } finally {
      busyRef.current = false;
      setBusy(false);
    }
  };

  return createPortal(
    <div
      className={`fixed inset-0 z-[var(--z-nested-modal)] flex items-center justify-center pt-[max(1rem,env(safe-area-inset-top,0px))] pl-[max(1rem,env(safe-area-inset-left,0px))] pr-[max(1rem,env(safe-area-inset-right,0px))] pb-[calc(1rem+max(env(safe-area-inset-bottom,0px),var(--aero-kb-inset,0px)))] bg-[var(--bg-backdrop)] backdrop-blur-[3px] ${exiting ? 'aero-backdrop-exit pointer-events-none' : 'aero-backdrop-in'}`}
      onClick={() => { if (!busy) onClose(); }}
      role="presentation"
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-label="Optimize Folder Storage"
        onClick={(e) => e.stopPropagation()}
        className={`w-full max-w-md rounded-2xl bg-surface border border-[var(--border-strong)] shadow-2xl p-5 space-y-4 ${exiting ? 'aero-exit pointer-events-none' : 'aero-modal-pop'}`}
      >
        <div className="flex items-start justify-between gap-3">
          <div className="flex items-center gap-2.5">
            {step === 'purge_trashed' ? (
              <AlertTriangle className="w-5 h-5 text-warn shrink-0" />
            ) : (
              <PackageCheck className="w-5 h-5 text-drive shrink-0" />
            )}
            <h2 className="text-sm font-semibold text-ink">
              {step === 'purge_trashed' ? 'Remove Trashed Files?' : 'Optimize Folder Storage'}
            </h2>
          </div>
          <button
            type="button"
            disabled={busy}
            aria-label="Close"
            onClick={onClose}
            className="min-h-[44px] min-w-[44px] md:min-h-[32px] md:min-w-[32px] inline-flex items-center justify-center rounded-lg hover:bg-hover text-ink-2 disabled:opacity-50"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <p className="text-xs text-ink-2 leading-relaxed break-words">
          {step === 'purge_trashed'
            ? `"${node.name}" still contains trashed files. Permanently remove them and optimize now?`
            : `Optimize storage for "${node.name}"? This repacks active files into a compact volume and reclaims dead space.`}
        </p>

        {error && <p role="alert" className="text-xs text-danger">{error}</p>}

        <div className="flex items-center justify-end gap-2 pt-1">
          <button
            type="button"
            disabled={busy}
            onClick={onClose}
            className="min-h-[44px] md:min-h-[36px] px-3 rounded-lg border border-[var(--border-subtle)] bg-elevated text-xs font-medium text-ink disabled:opacity-50"
          >
            Cancel
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => void runOptimize(step === 'purge_trashed')}
            className={`min-h-[44px] md:min-h-[36px] px-3 rounded-lg text-xs font-semibold disabled:opacity-50 ${
              step === 'purge_trashed' ? 'bg-danger-bg text-white' : 'bg-drive text-canvas'
            }`}
          >
            {busy ? 'Optimizing...' : step === 'purge_trashed' ? 'Remove & Optimize' : 'Optimize Now'}
          </button>
        </div>
      </div>
    </div>,
    document.body
  );
}
