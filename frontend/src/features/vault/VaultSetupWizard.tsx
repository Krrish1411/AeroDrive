import { useAnimatedPresence } from '../../hooks/useAnimatedPresence';
import { useFocusTrap } from '../../hooks/useFocusTrap';
import { useRef, useMemo, useState, useEffect } from 'react';
import { Eye, EyeOff, ShieldCheck, X } from 'lucide-react';
import { PasswordRuleList } from './PasswordRuleList';
import { apiRequest } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';
import { scrollIntoViewRespectingMotion } from '../../lib/scrollIntoViewRespectingMotion';
import { acquireSecureScreen, releaseSecureScreen } from '../../lib/secureScreen';
import { useVaultStore } from '../../stores/useVaultStore';
import { useDriveStore } from '../../stores/useDriveStore';
import { VaultSetupMnemonicStep } from './VaultSetupMnemonicStep';

interface VaultSetupWizardProps {
  onClose: () => void;
}

export default function VaultSetupWizard({ onClose }: VaultSetupWizardProps) {
  const dialogRef = useRef<HTMLDivElement | null>(null);
  useFocusTrap(dialogRef, true);
  const [step, setStep] = useState<'password' | 'mnemonic' | 'verify'>('password');
  const [password, setPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [showPw, setShowPw] = useState(false);
  const [words, setWords] = useState<string[]>([]);
  const [quizInput, setQuizInput] = useState<Record<number, string>>({});
  const [copiedWords, setCopiedWords] = useState(false);
  const clipClearTimerRef = useRef<number | null>(null);
  const closeTimerRef = useRef<number | null>(null);
  const submittingRef = useRef(false);
  const [setupNonce, setSetupNonce] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [confirmCancel, setConfirmCancel] = useState(false);
  const keepSetupBtnRef = useRef<HTMLButtonElement | null>(null);
  useEffect(() => {
    if (confirmCancel) keepSetupBtnRef.current?.focus();
  }, [confirmCancel]);

  useEffect(() => {
    acquireSecureScreen('vault-setup-wizard');
    return () => {
      releaseSecureScreen('vault-setup-wizard');
      if (closeTimerRef.current !== null) {
        window.clearTimeout(closeTimerRef.current);
        closeTimerRef.current = null;
      }
      if (clipClearTimerRef.current !== null) {
        window.clearTimeout(clipClearTimerRef.current);
        clipClearTimerRef.current = null;
        void navigator.clipboard?.writeText('').catch(() => undefined);
      }
    };
  }, []);

  const markUnlocked = useVaultStore((s) => s.markUnlocked);
  const autoLockSec = useVaultStore((s) => s.autoLockSec);

  const [closing, setClosing] = useState(false);
  const { rendered, exiting } = useAnimatedPresence(!closing);
  const discardAndClose = () => {
    void apiRequest('/api/v1/vault/setup/cancel', { method: 'POST' }).catch(() => undefined);
    setPassword(''); setConfirmPassword(''); setWords([]); setQuizInput({}); setSetupNonce(''); setError(null);
    setClosing(true);
    if (closeTimerRef.current !== null) window.clearTimeout(closeTimerRef.current);
    closeTimerRef.current = window.setTimeout(() => {
      closeTimerRef.current = null;
      onClose();
    }, 120);
  };

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || busy) return;
      e.stopPropagation();
      if (step === 'mnemonic' || step === 'verify') setConfirmCancel(true);
      else discardAndClose();
    };
    const onBack = (e: Event) => {
      e.preventDefault(); if (busy) return;
      if (step === 'mnemonic' || step === 'verify') setConfirmCancel(true); else discardAndClose();
    };
    window.addEventListener('keydown', onKey); window.addEventListener('aerodrive:close-local-overlays', onBack);
    return () => { window.removeEventListener('keydown', onKey); window.removeEventListener('aerodrive:close-local-overlays', onBack); };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [step, busy]);
  const rules = useMemo(() => [
    { label: 'At least 10 characters', ok: password.length >= 10 },
    { label: 'Uppercase letter (A–Z)', ok: /[A-Z]/.test(password) },
    { label: 'Lowercase letter (a–z)', ok: /[a-z]/.test(password) },
    { label: 'Number (0–9)', ok: /\d/.test(password) },
    { label: 'Symbol (!@#$...)', ok: /[^A-Za-z0-9\s]/.test(password) },
  ], [password]);

  const passedCount = rules.filter((r) => r.ok).length;
  const passwordsMatch = password.length > 0 && password === confirmPassword;
  const allValid = passedCount === rules.length && passwordsMatch;
  const quizIndices = useMemo(() => {
    if (words.length < 24) return [0, 7, 23];
    const pool = Array.from({ length: words.length }, (_, i) => i);
    const picked: number[] = [];
    while (picked.length < 3 && pool.length > 0) picked.push(pool.splice(Math.floor(Math.random() * pool.length), 1)[0]!);
    return picked.sort((a, b) => a - b);
  }, [words]);
  const handleCreate = async () => {
    if (submittingRef.current || busy) return;
    submittingRef.current = true; setBusy(true); setError(null);
    try {
      const res = await apiRequest<{ mnemonic_24: string; setup_nonce?: string }>('/api/v1/vault/setup', { method: 'POST', body: JSON.stringify({ password, stage_only: true }) });
      setSetupNonce(res.setup_nonce ?? ''); setWords(res.mnemonic_24.trim().split(/\s+/)); setStep('mnemonic');
    } catch (err) { setError(formatUserError(err, 'Vault setup failed')); } finally { submittingRef.current = false; setBusy(false); }
  };

  const handleVerify = async () => {
    if (submittingRef.current || busy) return;
    for (const idx of quizIndices) {
      if ((quizInput[idx] ?? '').trim().toLowerCase() !== (words[idx] ?? '').toLowerCase()) {
        setError(`Word #${idx + 1} does not match. Check your backup carefully.`);
        return;
      }
    }
    submittingRef.current = true;
    setBusy(true);
    setError(null);
    try {
      await apiRequest('/api/v1/vault/setup/commit', {
        method: 'POST',
        body: JSON.stringify({ setup_nonce: setupNonce }),
      });
      setPassword('');
      setConfirmPassword('');
      setWords([]);
      setQuizInput({});
      setSetupNonce('');
      markUnlocked(autoLockSec);
      void Promise.all([useDriveStore.getState().fetchNodes(), useDriveStore.getState().fetchStats()]);
      onClose();
    } catch (err) {
      setError(formatUserError(err, 'Vault setup commit failed'));
    } finally {
      submittingRef.current = false;
      setBusy(false);
    }
  };

  if (!rendered) return null;
  return (
    <div className={`aero-modal-backdrop ${exiting ? 'aero-backdrop-exit pointer-events-none' : ''}`}>
      <div ref={dialogRef} role="dialog" aria-modal="true" aria-label="Vault Setup Wizard" className={`aero-modal rounded-2xl w-full max-w-lg max-h-[96%] overflow-y-auto border-[var(--accent-vault-border)] ${exiting ? 'aero-exit pointer-events-none' : 'aero-modal-pop'}`}>
        <div className="aero-modal-header flex items-center justify-between px-5 py-4 border-b border-[var(--border-subtle)]">
          <div className="flex items-center gap-2">
            <ShieldCheck className="w-5 h-5 text-vault" />
            <h2 className="text-base font-semibold">Vault Setup Wizard</h2>
          </div>
          {step === 'password' ? (
            <button
              type="button"
              onClick={discardAndClose}
              aria-label="Close"
              className="min-h-[44px] min-w-[44px] md:min-h-[40px] md:min-w-[40px] rounded-lg hover:bg-hover inline-flex items-center justify-center text-ink-2"
            >
              <X className="w-4 h-4" />
            </button>
          ) : (
            <button
              type="button"
              disabled={busy}
              onClick={() => setConfirmCancel(true)}
              className="min-h-[44px] md:min-h-[34px] px-2.5 rounded-lg hover:bg-hover text-xs font-medium text-ink-2 disabled:opacity-50"
            >
              Cancel Setup
            </button>
          )}
        </div>

        {confirmCancel && (step === 'mnemonic' || step === 'verify') && (
          <div role="alert" className="mx-5 mt-4 p-3 rounded-xl border border-danger/30 bg-[var(--status-danger-soft)] space-y-2 text-xs">
            <p className="text-danger font-medium">Discard Vault setup? Your recovery words won&apos;t be saved.</p>
            <div className="flex items-center justify-end gap-2">
              <button ref={keepSetupBtnRef} type="button" onClick={() => setConfirmCancel(false)} className="min-h-[44px] md:min-h-[32px] px-3 rounded-lg bg-surface border border-[var(--border-subtle)] text-ink font-medium">Keep Setup</button>
              <button type="button" onClick={discardAndClose} className="min-h-[44px] md:min-h-[32px] px-3 rounded-lg bg-danger-bg text-white font-semibold">Discard</button>
            </div>
          </div>
        )}

        <div className="p-5 space-y-4">
          {step === 'password' && (
            <>
              <div className="space-y-1">
                <label htmlFor="vault-setup-password" className="block text-xs text-ink-2 font-medium">
                  Vault Master Password
                </label>
                <div className="relative">
                  <input
                    id="vault-setup-password"
                    type={showPw ? 'text' : 'password'}
                    maxLength={512}
                    aria-invalid={Boolean(error)}
                    aria-describedby={error ? 'vault-setup-error' : undefined}
                    enterKeyHint="done"
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                    onFocus={(e) => scrollIntoViewRespectingMotion(e.currentTarget, { block: 'center', behavior: 'smooth' })}
                    placeholder="Create strong Vault Master Password"
                    className="w-full min-h-[48px] pl-3.5 pr-11 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm focus:border-vault focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-vault/50"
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
              <div className="space-y-1">
                <label htmlFor="vault-setup-confirm" className="block text-xs text-ink-2 font-medium">
                  Confirm Master Password
                </label>
                <input
                  id="vault-setup-confirm"
                  type={showPw ? 'text' : 'password'}
                  maxLength={512}
                  aria-invalid={confirmPassword.length > 0 && !passwordsMatch}
                  aria-describedby={confirmPassword.length > 0 && !passwordsMatch ? 'vault-setup-mismatch' : undefined}
                  enterKeyHint="done"
                  value={confirmPassword}
                  onChange={(e) => setConfirmPassword(e.target.value)}
                  onFocus={(e) => scrollIntoViewRespectingMotion(e.currentTarget, { block: 'center', behavior: 'smooth' })}
                  placeholder="Confirm Vault Master Password"
                  className="w-full min-h-[48px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm focus:border-vault focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-vault/50"
                />
              </div>
              {confirmPassword.length > 0 && !passwordsMatch && (
                <p id="vault-setup-mismatch" role="alert" className="text-xs text-danger">Passwords do not match.</p>
              )}
              <PasswordRuleList rules={rules} />
              <button
                type="button"
                disabled={!allValid || busy}
                onClick={handleCreate}
                className="w-full min-h-[48px] rounded-xl bg-vault text-canvas font-semibold text-sm disabled:opacity-40"
              >
                {busy ? 'Generating Keys...' : 'Generate 24-Word Recovery Phrase'}
              </button>
            </>
          )}

          {step === 'mnemonic' && (
            <VaultSetupMnemonicStep
              words={words}
              copiedWords={copiedWords}
              setCopiedWords={setCopiedWords}
              clipClearTimerRef={clipClearTimerRef}
              onContinue={() => setStep('verify')}
            />
          )}

          {step === 'verify' && (
            <>
              <p className="text-xs text-ink-2">Confirm these 3 words to finish Vault setup:</p>
              <div className="space-y-2.5">
                {quizIndices.map((idx) => (
                  <div key={idx}>
                    <label htmlFor={`vault-verify-word-${idx}`} className="block text-xs text-ink-2 mb-1">
                      Word #{idx + 1}
                    </label>
                    <input
                      id={`vault-verify-word-${idx}`}
                      type="text"
                      value={quizInput[idx] ?? ''}
                      onChange={(e) => setQuizInput((p) => ({ ...p, [idx]: e.target.value }))}
                      onFocus={(e) => scrollIntoViewRespectingMotion(e.currentTarget, { block: 'center', behavior: 'smooth' })}
                      className="w-full min-h-[44px] px-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm font-mono focus:border-vault focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-vault/50"
                    />
                  </div>
                ))}
              </div>
              <div className="flex items-center gap-2">
                <button type="button" disabled={busy} onClick={() => { setError(null); setStep('mnemonic'); }} className="min-h-[48px] px-4 rounded-xl bg-elevated border border-[var(--border-subtle)] text-ink font-medium text-sm disabled:opacity-50">Back to 24 Words</button>
                <button type="button" disabled={busy} onClick={handleVerify} className="flex-1 min-h-[48px] rounded-xl bg-vault text-canvas font-semibold text-sm disabled:opacity-50">{busy ? 'Verifying...' : 'Verify & Open Vault'}</button>
              </div>
            </>
          )}

          {error && <p id="vault-setup-error" role="alert" className="text-xs text-danger text-center">{error}</p>}
        </div>
      </div>
    </div>
  );
}
