import { useEffect, useRef, useState, type FormEvent } from 'react';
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
    const id = window.setTimeout(() => inputRef.current?.focus(), 0);
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !submitting) onClose();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => {
      window.clearTimeout(id);
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [open, onClose, submitting]);

  if (!open) return null;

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
    <div
      className="aero-modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-labelledby="new-folder-title"
      onClick={() => {
        if (!submitting) onClose();
      }}
    >
      <form
        onSubmit={(e) => void handleSubmit(e)}
        onClick={(e) => e.stopPropagation()}
        className="aero-modal aero-modal-pop w-full max-w-sm max-h-[96%] overflow-y-auto rounded-[14px] p-5"
      >
        <h2 id="new-folder-title" className="text-sm font-semibold text-[var(--text-primary)]">
          New Folder
        </h2>
        <input
          ref={inputRef}
          type="text"
          enterKeyHint="done"
          value={name}
          onChange={(e) => setName(e.target.value)}
          onFocus={(e) => e.currentTarget.scrollIntoView({ block: 'center', behavior: 'smooth' })}
          disabled={submitting}
          placeholder="Folder name"
          maxLength={128}
          className="mt-3 min-h-[44px] w-full rounded-[8px] border border-[var(--border-subtle)] bg-[var(--bg-surface-elevated)] px-3 text-sm text-[var(--text-primary)] outline-none focus:border-[var(--accent-drive)]"
        />
        <div className="mt-3 flex items-center gap-1.5 flex-wrap">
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
        {error && <p className="mt-2 text-xs text-[var(--status-danger)]">{error}</p>}
        <div className="mt-4 flex items-center justify-end gap-2">
          <button
            type="button"
            disabled={submitting}
            onClick={onClose}
            className="min-h-[40px] rounded-[8px] border border-[var(--border-subtle)] px-3 text-xs font-medium text-[var(--text-primary)] disabled:opacity-50"
          >
            Cancel
          </button>
          <button
            type="submit"
            disabled={submitting}
            className="min-h-[40px] rounded-[8px] bg-[var(--accent-drive)] px-4 text-xs font-semibold text-[var(--bg-canvas)] disabled:opacity-50"
          >
            {submitting ? 'Creating...' : 'Create'}
          </button>
        </div>
      </form>
    </div>
  );
}
