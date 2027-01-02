import { useEffect, useRef, useState } from 'react';
import { formatUserError } from '../../lib/formatUserError';
import { hasTrailingDot, validateNodeName } from './nameValidation';
import { scrollIntoViewRespectingMotion } from '../../lib/scrollIntoViewRespectingMotion';
import { AlertTriangle } from 'lucide-react';
import { ResponsiveSheet } from '../../components/ui/ResponsiveSheet';
import { apiRequest } from '../../lib/api';
import type { DriveType, NodeDTO } from '../../lib/types';

interface RenameModalProps {
  node: NodeDTO;
  drive: DriveType;
  onClose: () => void;
  onRenamed: () => void;
  onError: (msg: string) => void;
}

function getExt(name: string): string {
  const idx = name.lastIndexOf('.');
  return idx > 0 ? name.slice(idx).toLowerCase() : '';
}

export function RenameModal({ node, drive, onClose, onRenamed, onError }: RenameModalProps) {
  const [name, setName] = useState(node.name);
  const [saving, setSaving] = useState(false);
  const savingRef = useRef(false);
  const [error, setError] = useState<string | null>(null);
  const inputRef = useRef<HTMLInputElement | null>(null);
  useEffect(() => { setName(node.name); setError(null); }, [node.id, node.name]);
  const isFile = node.node_type !== 'folder' && node.node_type !== 'zip_folder';
  const origExt = isFile ? getExt(node.name) : '';
  const newExt = isFile ? getExt(name.trim()) : '';
  const extChanged = Boolean(isFile && origExt && name.trim() && newExt !== origExt);

  useEffect(() => {
    const raf = window.requestAnimationFrame(() => {
      const el = inputRef.current;
      if (!el) return;
      el.focus();
      const dotIdx = isFile ? node.name.lastIndexOf('.') : -1;
      if (dotIdx > 0) el.setSelectionRange(0, dotIdx);
      else el.select();
    });
    return () => window.cancelAnimationFrame(raf);
  }, [isFile, node.name]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (savingRef.current || saving) return;
    const trimmed = name.trim();
    if (!trimmed || trimmed === node.name) {
      onClose();
      return;
    }
    const nameErr = validateNodeName(trimmed);
    if (nameErr) {
      setError(nameErr);
      return;
    }
    savingRef.current = true;
    setError(null);
    setSaving(true);
    try {
      await apiRequest(`/api/v1/nodes/${encodeURIComponent(node.id)}`, {
        method: 'PATCH',
        body: JSON.stringify({ drive, name: trimmed }),
      });
      onRenamed();
      onClose();
    } catch (err) {
      const msg = formatUserError(err, 'Rename failed');
      setError(msg);
      onError(msg);
    } finally {
      savingRef.current = false;
      setSaving(false);
    }
  };

  return (
    <ResponsiveSheet
      open
      isDirty={name.trim() !== node.name}
      onOpenChange={(v) => { if (!v && !saving) onClose(); }}
      title="Rename Item"
      maxWidthClass="sm:max-w-sm"
    >
      <form onSubmit={(e) => void handleSubmit(e)} className="space-y-3.5">
        <input
          ref={inputRef}
          type="text"
          aria-label="New name"
          aria-invalid={Boolean(error)}
          aria-describedby={error ? 'rename-modal-error' : undefined}
          maxLength={256}
          placeholder="Enter new name"
          value={name}
          onChange={(e) => { setName(e.target.value); if (error) setError(null); }}
          enterKeyHint="done"
          onFocus={(e) => scrollIntoViewRespectingMotion(e.currentTarget, { block: 'center', behavior: 'smooth' })}
          className="w-full min-h-[44px] px-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm text-ink focus:border-drive focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-drive/50"
        />

        {hasTrailingDot(name) && !error && (
          <p className="text-[11px] text-warn">Trailing dots may be stripped on Windows systems.</p>
        )}
        {error && <p id="rename-modal-error" role="alert" className="text-xs text-danger">{error}</p>}

        {extChanged && (
          <div className="rounded-xl bg-warn/15 border border-warn/35 px-3 py-2 flex items-start gap-2 text-[11px] text-warn">
            <AlertTriangle className="w-3.5 h-3.5 shrink-0 mt-0.5" />
            <span>
              Changing the file extension ({origExt} &rarr; {newExt || 'none'}) may make the file unusable after download.
            </span>
          </div>
        )}

        <div className="flex justify-end gap-2">
          <button
            type="button"
            disabled={saving}
            onClick={onClose}
            className="min-h-[44px] sm:min-h-[40px] px-4 rounded-xl bg-elevated text-xs font-medium text-ink-2 hover:bg-hover aero-press disabled:opacity-50"
          >
            Cancel
          </button>
          <button
            type="submit"
            disabled={saving || !name.trim()}
            className="min-h-[44px] sm:min-h-[40px] px-4 rounded-xl bg-drive text-canvas text-xs font-semibold disabled:opacity-50 aero-press"
          >
            {saving ? 'Saving...' : 'Rename'}
          </button>
        </div>
      </form>
    </ResponsiveSheet>
  );
}
