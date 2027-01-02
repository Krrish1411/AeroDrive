import { useEffect, useRef, useState, type FormEvent } from 'react';
import { formatUserError } from '../../lib/formatUserError';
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
    const id = window.setTimeout(() => inputRef.current?.focus(), 60);
    return () => window.clearTimeout(id);
  }, [open]);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (submittingRef.current || submitting) return;
    const trimmed = name.trim();
    if (!trimmed) {
      setError('Please enter a folder name.');
      return;
    }
    const byteLen = new TextEncoder().encode(trimmed).length;
    if (/[<>:"/\\|?*\x00-\x1f]/.test(trimmed) || trimmed === '.' || trimmed === '..' || byteLen > 220) { // eslint-disable-line no-control-regex
      setError('Invalid name — avoid \\ / : * ? " < > | and keep under 220 UTF-8 bytes.');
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
          enterKeyHint="done"
          value={name}
          onChange={(e) => setName(e.target.value)}
          onFocus={(e) => scrollIntoViewRespectingMotion(e.currentTarget)}
          disabled={submitting}
          placeholder="Folder name"
          className="min-h-[44px] h-auto rounded-[8px] border-[var(--border-subtle)] bg-[var(--bg-surface-elevated)] px-3 text-sm text-[var(--text-primary)]"
        />
        <FolderColorPicker value={color} onChange={setColor} />
        {error && <p role="alert" className="text-xs text-[var(--status-danger)]">{error}</p>}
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
