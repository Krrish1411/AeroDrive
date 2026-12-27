import { useState } from 'react';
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
    <ResponsiveSheet
      open
      onOpenChange={(v) => { if (!v && !saving) onClose(); }}
      title="Rename Item"
      maxWidthClass="sm:max-w-sm"
    >
      <form onSubmit={(e) => void handleSubmit(e)} className="space-y-4">
        <input
          type="text"
          value={name}
          onChange={(e) => setName(e.target.value)}
          enterKeyHint="done"
          autoFocus
          onFocus={(e) => e.currentTarget.scrollIntoView({ block: 'center', behavior: 'smooth' })}
          className="w-full min-h-[44px] px-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm text-ink focus:outline-none focus:border-drive"
        />

        <div className="flex justify-end gap-2">
          <button
            type="button"
            onClick={onClose}
            className="min-h-[40px] px-4 rounded-xl bg-elevated text-xs font-medium text-ink-2 hover:bg-hover aero-press"
          >
            Cancel
          </button>
          <button
            type="submit"
            disabled={saving || !name.trim()}
            className="min-h-[40px] px-4 rounded-xl bg-drive text-canvas text-xs font-semibold disabled:opacity-50 aero-press"
          >
            {saving ? 'Saving...' : 'Rename'}
          </button>
        </div>
      </form>
    </ResponsiveSheet>
  );
}
