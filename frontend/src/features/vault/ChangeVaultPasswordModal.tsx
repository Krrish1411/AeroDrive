import { useEffect, useMemo, useRef, useState } from 'react';
import { Eye, EyeOff, KeyRound, ShieldCheck, X } from 'lucide-react';
import { PasswordRuleList } from './PasswordRuleList';
import { apiRequest } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';
import { scrollIntoViewRespectingMotion } from '../../lib/scrollIntoViewRespectingMotion';
import { acquireSecureScreen, releaseSecureScreen } from '../../lib/secureScreen';
import { wipeVaultBiometric } from '../../lib/vaultBiometric';
import { useAnimatedPresence } from '../../hooks/useAnimatedPresence';
import { useFocusTrap } from '../../hooks/useFocusTrap';
import { useUiStore } from '../../stores/useUiStore';

interface ChangeVaultPasswordModalProps {
  open: boolean;
  onClose: () => void;
}

export function ChangeVaultPasswordModal({ open, onClose }: ChangeVaultPasswordModalProps) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  useFocusTrap(containerRef, open);

  useEffect(() => {
    if (!open) return undefined;
    acquireSecureScreen('vault-password-modal');
    return () => releaseSecureScreen('vault-password-modal');
  }, [open]);

  const showToast = useUiStore((s) => s.showToast);
  const [useMnemonic, setUseMnemonic] = useState(false);
  const [currentPassword, setCurrentPassword] = useState('');
  const [mnemonic, setMnemonic] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [showPw, setShowPw] = useState(false);
  const [busy, setBusy] = useState(false);
  const submittingRef = useRef(false);
  const [error, setError] = useState<string | null>(null);
  const handleClose = () => {
    setCurrentPassword(''); setMnemonic(''); setNewPassword(''); setConfirmPassword(''); setUseMnemonic(false); setShowPw(false); setError(null);
    onClose();
  };
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape' && !busy) { e.stopPropagation(); handleClose(); } };
    const onBack = (e: Event) => { e.preventDefault(); if (!busy) handleClose(); };
    window.addEventListener('keydown', onKey);
    window.addEventListener('aerodrive:close-local-overlays', onBack);
    return () => { window.removeEventListener('keydown', onKey); window.removeEventListener('aerodrive:close-local-overlays', onBack); };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, busy]);

  const rules = useMemo(
    () => [
      { label: '10+ chars', ok: newPassword.length >= 10 },
      { label: 'Uppercase', ok: /[A-Z]/.test(newPassword) },
      { label: 'Lowercase', ok: /[a-z]/.test(newPassword) },
      { label: 'Number', ok: /\d/.test(newPassword) },
      { label: 'Symbol', ok: /[^A-Za-z0-9\s]/.test(newPassword) },
    ],
    [newPassword]
  );
  const allRulesOk = rules.every((r) => r.ok);

  const { rendered, exiting } = useAnimatedPresence(open);
  if (!rendered) return null;

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (submittingRef.current || busy) return;
    setError(null);
    if (!allRulesOk) {
      setError('Password must be 10+ chars with uppercase, lowercase, number, and symbol.');
      return;
    }
    if (newPassword !== confirmPassword) {
      setError('New passwords do not match.');
      return;
    }
    submittingRef.current = true;
    setBusy(true);
    try {
      await apiRequest<{ changed: boolean }>('/api/v1/vault/change-password', {
        method: 'POST',
        body: JSON.stringify(
          useMnemonic
            ? { mnemonic: mnemonic.trim(), new_password: newPassword }
            : { current_password: currentPassword, new_password: newPassword }
        ),
      });
      let bioWarn = false;
      try {
        await wipeVaultBiometric();
      } catch {
        bioWarn = true;
      }
      showToast(
        bioWarn
          ? 'Password updated. Could not clear old biometrics — re-enroll in Settings.'
          : 'Vault password updated & queued for cloud sync.'
      );
      setCurrentPassword('');
      setMnemonic('');
      setNewPassword('');
      setConfirmPassword('');
      onClose();
    } catch (err) {
      const code = (err as { code?: string } | null)?.code;
      const msg = String((err as { message?: unknown } | null)?.message ?? err ?? '');
      if (code === 'VAULT_PASSWORD_SYNC_PENDING' || msg.includes('VAULT_PASSWORD_SYNC_PENDING')) {
        await wipeVaultBiometric().catch(() => undefined);
      }
      setError(formatUserError(err, 'Failed to change vault password'));
    } finally {
      submittingRef.current = false;
      setBusy(false);
    }
  };

  return (
    <div className={`aero-modal-backdrop ${exiting ? 'aero-backdrop-exit pointer-events-none' : ''}`}>
      <div
        ref={containerRef}
        role="dialog"
        aria-modal="true"
        aria-label="Change Vault Password"
        className={`aero-modal w-full max-w-md max-h-[96%] overflow-y-auto rounded-2xl p-5 space-y-4 ${exiting ? 'aero-exit pointer-events-none' : 'aero-modal-pop'}`}
      >
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <KeyRound className="w-4 h-4 text-vault" />
            <h2 className="text-sm font-semibold text-ink">Change Vault Password</h2>
          </div>
          <button
            type="button"
            disabled={busy}
            onClick={handleClose}
            aria-label="Close"
            className="min-h-[44px] min-w-[44px] md:min-h-[32px] md:min-w-[32px] rounded-lg hover:bg-hover inline-flex items-center justify-center text-ink-2 disabled:opacity-40"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <p className="text-xs text-ink-2">
          Re-wraps your Vault master key locally with a new password. Existing encrypted files do not need re-uploading.
        </p>

        <form onSubmit={(e) => void handleSubmit(e)} className="space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-1 text-xs">
            <label
              htmlFor={useMnemonic ? 'vault-change-mnemonic' : 'vault-change-current'}
              className="text-ink-2 font-medium"
            >
              {useMnemonic ? '24-Word Recovery Phrase' : 'Current Vault Password'}
            </label>
            <button
              type="button"
              disabled={busy}
              onClick={() => {
                setUseMnemonic((v) => !v);
                setError(null);
              }}
              className="min-h-[44px] sm:min-h-0 px-1 inline-flex items-center shrink-0 text-vault hover:underline disabled:opacity-50"
            >
              {useMnemonic ? 'Use current password' : 'Use 24-word recovery phrase'}
            </button>
          </div>

          {useMnemonic ? (
            <textarea
              id="vault-change-mnemonic"
              rows={3}
              maxLength={2048}
              value={mnemonic}
              onChange={(e) => setMnemonic(e.target.value)}
              onFocus={(e) => scrollIntoViewRespectingMotion(e.currentTarget, { block: 'center', behavior: 'smooth' })}
              placeholder="Enter your 24 recovery words separated by spaces"
              required
              className="w-full p-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-mono focus:border-vault focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-vault/50"
            />
          ) : (
            <input
              id="vault-change-current"
              type="password"
              maxLength={512}
              value={currentPassword}
              onChange={(e) => setCurrentPassword(e.target.value)}
              onFocus={(e) => scrollIntoViewRespectingMotion(e.currentTarget, { block: 'center', behavior: 'smooth' })}
              placeholder="Current Vault password"
              required
              className="w-full min-h-[44px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm focus:border-vault focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-vault/50"
            />
          )}

          <div className="space-y-1">
            <label htmlFor="vault-change-new" className="block text-xs text-ink-2 font-medium">
              New Vault Password
            </label>
            <div className="relative">
              <input
                id="vault-change-new"
                type={showPw ? 'text' : 'password'}
                aria-invalid={Boolean(error)}
                aria-describedby={error ? 'vault-change-error' : undefined}
                maxLength={512}
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
                onFocus={(e) => scrollIntoViewRespectingMotion(e.currentTarget, { block: 'center', behavior: 'smooth' })}
                placeholder="New password (min 10 chars, Aa1!)"
                minLength={10}
                required
                className="w-full min-h-[44px] pl-3.5 pr-11 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm focus:border-vault focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-vault/50"
              />
              <button
                type="button"
                onClick={() => setShowPw((v) => !v)}
                aria-label={showPw ? 'Hide password' : 'Show password'}
                className="absolute right-0.5 top-1/2 -translate-y-1/2 min-h-[44px] min-w-[44px] md:min-h-[36px] md:min-w-[36px] inline-flex items-center justify-center text-ink-2 hover:text-ink"
              >
                {showPw ? <EyeOff className="w-4 h-4" /> : <Eye className="w-4 h-4" />}
              </button>
            </div>
          </div>
          {newPassword.length > 0 && <PasswordRuleList rules={rules} compact />}
          <div className="space-y-1">
            <label htmlFor="vault-change-confirm" className="block text-xs text-ink-2 font-medium">
              Confirm New Password
            </label>
            <input
              id="vault-change-confirm"
              type={showPw ? 'text' : 'password'}
              aria-invalid={Boolean(error)}
              aria-describedby={error ? 'vault-change-error' : undefined}
              maxLength={512}
              value={confirmPassword}
              onChange={(e) => setConfirmPassword(e.target.value)}
              onFocus={(e) => scrollIntoViewRespectingMotion(e.currentTarget, { block: 'center', behavior: 'smooth' })}
              placeholder="Confirm new password"
              minLength={10}
              required
              className="w-full min-h-[44px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm focus:border-vault focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-vault/50"
            />
          </div>

          {error && <p id="vault-change-error" role="alert" className="text-xs text-[var(--status-danger)]">{error}</p>}

          <div className="flex items-center justify-end gap-2 pt-1">
            <button
              type="button"
              disabled={busy}
              onClick={handleClose}
              className="min-h-[44px] md:min-h-[36px] px-3.5 rounded-xl bg-elevated text-xs text-ink-2 hover:bg-hover disabled:opacity-40"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={busy}
              className="min-h-[44px] md:min-h-[36px] px-4 rounded-xl bg-vault text-canvas text-xs font-semibold inline-flex items-center gap-1.5 disabled:opacity-50"
            >
              <ShieldCheck className="w-4 h-4" />
              {busy ? 'Updating...' : 'Update Password'}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
