import { useState } from 'react';
import { X } from 'lucide-react';
import { apiRequest } from '../../lib/api';
import type { DriveType, NodeDTO } from '../../lib/types';

interface RenameModalProps {
  node: NodeDTO;
  drive: DriveType;
  onClose: () => void;
  onRenamed: () => void;
  onError: (msg: string) => void;
}

export function RenameModal({ node, drive, onClose, onRenamed, onError }: RenameModalProps) {
  const [name, setName] = useState(node.name);
  const [saving, setSaving] = useState(false);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = name.trim();
    if (!trimmed || trimmed === node.name) {
      onClose();
      return;
    }
    setSaving(true);
    try {
      await apiRequest(`/api/v1/nodes/${encodeURIComponent(node.id)}`, {
        method: 'PATCH',
        body: JSON.stringify({ drive, name: trimmed }),
      });
      onRenamed();
      onClose();
    } catch (err) {
      onError(err instanceof Error ? err.message : 'Rename failed');
    } finally {
      setSaving(false);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/60 aero-modal-backdrop"
      onClick={onClose}
      role="presentation"
    >
      <form
        onSubmit={handleSubmit}
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-sm rounded-2xl bg-surface border border-[var(--border-subtle)] p-5 space-y-4 shadow-2xl"
      >
        <div className="flex items-center justify-between">
          <h3 className="text-base font-semibold text-ink">Rename Item</h3>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close"
            className="min-h-[32px] min-w-[32px] rounded-lg hover:bg-hover inline-flex items-center justify-center text-ink-2"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <input
          type="text"
          value={name}
          onChange={(e) => setName(e.target.value)}
          enterKeyHint="done"
          autoFocus
          onFocus={(e) => e.currentTarget.scrollIntoView({ block: 'center', behavior: 'smooth' })}
          className="w-full h-11 px-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm text-ink focus:outline-none focus:border-drive"
        />

        <div className="flex justify-end gap-2">
          <button
            type="button"
            onClick={onClose}
            className="min-h-[40px] px-4 rounded-xl bg-elevated text-xs font-medium text-ink-2 hover:bg-hover"
          >
            Cancel
          </button>
          <button
            type="submit"
            disabled={saving || !name.trim()}
            className="min-h-[40px] px-4 rounded-xl bg-drive text-canvas text-xs font-semibold disabled:opacity-50"
          >
            {saving ? 'Saving...' : 'Rename'}
          </button>
        </div>
      </form>
    </div>
  );
}
