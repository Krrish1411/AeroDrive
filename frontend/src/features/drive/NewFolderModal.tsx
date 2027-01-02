import { useEffect, useRef, useState, type FormEvent } from 'react';
import { formatUserError } from '../../lib/formatUserError';
import { hasTrailingDot, validateNodeName } from './nameValidation';
import { scrollIntoViewRespectingMotion } from '../../lib/scrollIntoViewRespectingMotion';
import { Button } from '../../components/ui/button';
import { FolderColorPicker } from '../../components/ui/FolderColorPicker';
import { Input } from '../../components/ui/input';
import { ResponsiveSheet } from '../../components/ui/ResponsiveSheet';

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
  const submittingRef = useRef(false);
  const inputRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    if (!open) return;
    setName('');
    setColor('');
    setError('');
    const raf = window.requestAnimationFrame(() => inputRef.current?.focus());
    return () => window.cancelAnimationFrame(raf);
  }, [open]);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (submittingRef.current || submitting) return;
    const trimmed = name.trim();
    if (!trimmed) {
      setError('Please enter a folder name.');
      return;
    }
    const nameErr = validateNodeName(trimmed);
    if (nameErr) {
      setError(nameErr);
      return;
    }
    submittingRef.current = true;
    setError('');
    setSubmitting(true);
    try {
      await onSubmit(trimmed, color);
      setName('');
      setColor('');
      onClose();
    } catch (err) {
      setError(formatUserError(err, 'Unable to create folder.'));
    } finally {
      submittingRef.current = false;
      setSubmitting(false);
    }
  };

  return (
    <ResponsiveSheet
      open={open}
      isDirty={name.trim().length > 0 || Boolean(color)}
      onOpenChange={(v) => { if (!v && !submitting) onClose(); }}
      title="New Folder"
      maxWidthClass="sm:max-w-sm"
    >
      <form onSubmit={(e) => void handleSubmit(e)} className="space-y-3">
        <Input
          ref={inputRef}
          type="text"
          aria-label="Folder name"
          aria-invalid={Boolean(error)}
          aria-describedby={error ? 'new-folder-error' : undefined}
          maxLength={256}
          enterKeyHint="done"
          value={name}
          onChange={(e) => setName(e.target.value)}
          onFocus={(e) => scrollIntoViewRespectingMotion(e.currentTarget)}
          disabled={submitting}
          placeholder="Folder name"
          className="min-h-[44px] h-auto rounded-[8px] border-[var(--border-subtle)] bg-[var(--bg-surface-elevated)] px-3 text-sm text-[var(--text-primary)]"
        />
        {hasTrailingDot(name) && !error && (
          <p className="text-[11px] text-warn">Trailing dots may be stripped on Windows systems.</p>
        )}
        <FolderColorPicker value={color} onChange={setColor} />
        {error && <p id="new-folder-error" role="alert" className="text-xs text-[var(--status-danger)]">{error}</p>}
        <div className="flex items-center justify-end gap-2 pt-1">
          <Button
            type="button"
            variant="outline"
            disabled={submitting}
            onClick={onClose}
            className="min-h-[44px] sm:min-h-[40px] h-auto rounded-[8px] border-[var(--border-subtle)] px-3 text-xs font-medium text-[var(--text-primary)]"
          >
            Cancel
          </Button>
          <Button
            type="submit"
            disabled={submitting}
            className="min-h-[44px] sm:min-h-[40px] h-auto rounded-[8px] bg-[var(--accent-drive)] hover:bg-[var(--accent-drive)]/90 px-4 text-xs font-semibold text-[var(--bg-canvas)]"
          >
            {submitting ? 'Creating...' : 'Create'}
          </Button>
        </div>
      </form>
    </ResponsiveSheet>
  );
}
