import { useEffect, useRef, useState, type FormEvent } from 'react';
import { Button } from '../../components/ui/button';
import { Input } from '../../components/ui/input';
import { ResponsiveSheet } from '../../components/ui/ResponsiveSheet';
import { FOLDER_COLORS } from '../../lib/folderColors';

interface NewFolderModalProps {
  open: boolean;
  onClose: () => void;
  onSubmit: (name: string, color: string) => Promise<void>;
}

export function NewFolderModal({ open, onClose, onSubmit }: NewFolderModalProps) {
  const [name, setName] = useState('');
  const [color, setColor] = useState('');
  const [error, setError] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const inputRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    if (!open) return;
    const id = window.setTimeout(() => inputRef.current?.focus(), 60);
    return () => window.clearTimeout(id);
  }, [open]);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    const trimmed = name.trim();
    if (!trimmed) {
      setError('Please enter a folder name.');
      return;
    }
    if (trimmed.includes('/') || trimmed.includes('\\') || trimmed === '.' || trimmed === '..') {
      setError('Folder name cannot contain slashes or be "." / "..".');
      return;
    }
    setError('');
    setSubmitting(true);
    try {
      await onSubmit(trimmed, color);
      setName('');
      setColor('');
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to create folder.');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <ResponsiveSheet
      open={open}
      onOpenChange={(v) => { if (!v && !submitting) onClose(); }}
      title="New Folder"
      maxWidthClass="sm:max-w-sm"
    >
      <form onSubmit={(e) => void handleSubmit(e)} className="space-y-3">
        <Input
          ref={inputRef}
          type="text"
          enterKeyHint="done"
          value={name}
          onChange={(e) => setName(e.target.value)}
          onFocus={(e) => e.currentTarget.scrollIntoView({ block: 'center', behavior: 'smooth' })}
          disabled={submitting}
          placeholder="Folder name"
          maxLength={128}
          className="min-h-[44px] h-auto rounded-[8px] border-[var(--border-subtle)] bg-[var(--bg-surface-elevated)] px-3 text-sm text-[var(--text-primary)]"
        />
        <div className="flex items-center gap-1.5 flex-wrap">
          {FOLDER_COLORS.map((c) => (
            <button
              key={c.id || 'default'}
              type="button"
              aria-label={c.label}
              title={c.label}
              onClick={() => setColor(c.id)}
              className={`w-6 h-6 rounded-full ${c.swatch} transition-transform hover:scale-110 ${
                color === c.id ? 'ring-2 ring-[var(--text-primary)] ring-offset-2 ring-offset-[var(--bg-surface)]' : ''
              }`}
            />
          ))}
        </div>
        {error && <p className="text-xs text-[var(--status-danger)]">{error}</p>}
        <div className="flex items-center justify-end gap-2 pt-1">
          <Button
            type="button"
            variant="outline"
            disabled={submitting}
            onClick={onClose}
            className="min-h-[40px] h-auto rounded-[8px] border-[var(--border-subtle)] px-3 text-xs font-medium text-[var(--text-primary)]"
          >
            Cancel
          </Button>
          <Button
            type="submit"
            disabled={submitting}
            className="min-h-[40px] h-auto rounded-[8px] bg-[var(--accent-drive)] hover:bg-[var(--accent-drive)]/90 px-4 text-xs font-semibold text-[var(--bg-canvas)]"
          >
            {submitting ? 'Creating...' : 'Create'}
          </Button>
        </div>
      </form>
    </ResponsiveSheet>
  );
}
