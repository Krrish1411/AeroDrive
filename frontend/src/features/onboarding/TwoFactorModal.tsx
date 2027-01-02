import { useEffect, useRef, useState, type FormEvent } from 'react';
import { Eye, EyeOff, Lock, X } from 'lucide-react';
import { useAnimatedPresence } from '../../hooks/useAnimatedPresence';
import { useFocusTrap } from '../../hooks/useFocusTrap';
import { apiRequest } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';
import { scrollIntoViewRespectingMotion } from '../../lib/scrollIntoViewRespectingMotion';

interface TwoFactorModalProps {
  open: boolean;
  hint: string;
  onSuccess: () => void;
  onClose: () => void;
}

export function TwoFactorModal({ open, hint, onSuccess, onClose }: TwoFactorModalProps) {
  const [password, setPassword] = useState('');
  const [showPw, setShowPw] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const dialogRef = useRef<HTMLDivElement | null>(null);
  const submittingRef = useRef(false);
  useFocusTrap(dialogRef, open);

  useEffect(() => {
    if (!open) return;
    setPassword('');
    setError(null);
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !busy) onClose();
    };
    const onBack = (e: Event) => {
      e.preventDefault();
      if (!busy) onClose();
    };
    window.addEventListener('keydown', onKey);
    window.addEventListener('aerodrive:close-local-overlays', onBack);
    return () => {
      window.removeEventListener('keydown', onKey);
      window.removeEventListener('aerodrive:close-local-overlays', onBack);
    };
  }, [open, busy, onClose]);

  const { rendered, exiting } = useAnimatedPresence(open);
  if (!rendered) return null;

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (submittingRef.current) return;
    if (!password.trim()) {
      setError('Enter your Telegram 2FA cloud password.');
      return;
    }
    submittingRef.current = true;
    setBusy(true);
    setError(null);
    try {
      await apiRequest('/api/v1/auth/2fa', {
        method: 'POST',
        body: JSON.stringify({ password }),
      });
      onSuccess();
    } catch (err) {
      setError(formatUserError(err, 'Incorrect 2FA password.'));
    } finally {
      submittingRef.current = false;
      setBusy(false);
    }
  };

  return (
    <div
      className={`aero-modal-backdrop ${exiting ? 'aero-backdrop-exit pointer-events-none' : ''}`}
      onClick={() => { if (!busy) onClose(); }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby="twofa-modal-title"
        onClick={(e) => e.stopPropagation()}
        className={`aero-modal w-full max-w-sm max-h-[96%] overflow-y-auto rounded-2xl p-5 space-y-4 ${exiting ? 'aero-exit pointer-events-none' : 'aero-modal-pop'}`}
      >
        <div className="flex items-start justify-between gap-3">
          <div className="flex items-center gap-2.5">
            <div className="rounded-xl bg-[var(--accent-drive-soft)] border border-[var(--accent-drive-border)] p-2 text-drive">
              <Lock className="w-4 h-4" />
            </div>
            <div>
              <h2 id="twofa-modal-title" className="text-sm font-semibold text-ink">
                Two-Step Verification
              </h2>
              <p className="text-xs text-ink-2">
                Your Telegram account is protected with a cloud password.
              </p>
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            disabled={busy}
            aria-label="Close"
            className="min-h-[44px] min-w-[44px] md:min-h-[36px] md:min-w-[36px] rounded-lg flex items-center justify-center text-ink-2 hover:bg-hover disabled:opacity-50"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        {hint && (
          <div className="rounded-xl bg-elevated border border-[var(--border-subtle)] px-3 py-2 text-xs text-ink-2">
            Password hint: <span className="text-ink font-medium">{hint}</span>
          </div>
        )}

        <form onSubmit={(e) => void handleSubmit(e)} className="space-y-3">
          <div className="relative">
            <label htmlFor="twofa-password" className="sr-only">Telegram 2FA Password</label>
            <input
              id="twofa-password"
              type={showPw ? 'text' : 'password'}
              autoFocus
              enterKeyHint="done"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              onFocus={(e) => scrollIntoViewRespectingMotion(e.currentTarget, { block: 'center', behavior: 'smooth' })}
              placeholder="Enter Telegram 2FA Password"
              className="w-full min-h-[46px] pl-3.5 pr-11 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm text-ink focus:border-drive focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-drive/50"
            />
            <button
              type="button"
              onClick={() => setShowPw((v) => !v)}
              aria-label={showPw ? 'Hide password' : 'Show password'}
              className="absolute right-0.5 top-1/2 -translate-y-1/2 min-h-[44px] min-w-[44px] md:min-h-0 md:min-w-0 p-1.5 inline-flex items-center justify-center text-ink-2 hover:text-ink"
            >
              {showPw ? <EyeOff className="w-4 h-4" /> : <Eye className="w-4 h-4" />}
            </button>
          </div>

          {error && <p role="alert" className="text-xs text-[var(--status-danger)] text-center">{error}</p>}

          <button
            type="submit"
            disabled={busy}
            className="w-full min-h-[46px] rounded-xl bg-drive text-canvas font-semibold text-sm disabled:opacity-50"
          >
            {busy ? 'Unlocking...' : 'Unlock Account'}
          </button>
        </form>
      </div>
    </div>
  );
}
