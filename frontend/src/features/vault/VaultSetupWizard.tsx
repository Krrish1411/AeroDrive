import { useAnimatedPresence } from '../../hooks/useAnimatedPresence';
import { useFocusTrap } from '../../hooks/useFocusTrap';
import { useRef, useMemo, useState, useEffect } from 'react';
import { Check, Copy, ShieldCheck, X } from 'lucide-react';
import { apiRequest } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';
import { acquireSecureScreen, releaseSecureScreen } from '../../lib/secureScreen';
import { useVaultStore } from '../../stores/useVaultStore';
import { useDriveStore } from '../../stores/useDriveStore';
import { useUiStore } from '../../stores/useUiStore';

interface VaultSetupWizardProps {
  onClose: () => void;
}

export default function VaultSetupWizard({ onClose }: VaultSetupWizardProps) {
  const dialogRef = useRef<HTMLDivElement | null>(null);
  useFocusTrap(dialogRef, true);
  const [step, setStep] = useState<'password' | 'mnemonic' | 'verify'>('password');
  const [password, setPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [words, setWords] = useState<string[]>([]);
  const [quizInput, setQuizInput] = useState<Record<number, string>>({});
  const [copiedWords, setCopiedWords] = useState(false);
  const clipClearTimerRef = useRef<number | null>(null);
  const submittingRef = useRef(false);
  const [setupNonce, setSetupNonce] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [confirmCancel, setConfirmCancel] = useState(false);

  useEffect(() => {
    acquireSecureScreen('vault-setup-wizard');
    return () => {
      releaseSecureScreen('vault-setup-wizard');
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
    window.setTimeout(onClose, 120);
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
    <div className={`aero-modal-backdrop ${exiting ? 'aero-exit pointer-events-none' : ''}`}>
      <div ref={dialogRef} role="dialog" aria-modal="true" aria-label="Vault Setup Wizard" className={`aero-modal rounded-2xl w-full max-w-lg max-h-[96%] overflow-y-auto border-[var(--accent-vault-border)] ${exiting ? 'aero-exit pointer-events-none' : 'aero-modal-pop'}`}>
        <div className="aero-modal-header flex items-center justify-between px-5 py-4 border-b border-[var(--border-subtle)]">
          <div className="flex items-center gap-2">
            <ShieldCheck className="w-5 h-5 text-vault" />
            <h2 className="text-base font-semibold">Vault Setup Wizard</h2>
          </div>
          {step === 'password' ? (
            <button
              type="button"
              onClick={onClose}
              aria-label="Close"
              className="min-h-[44px] min-w-[44px] md:min-h-[40px] md:min-w-[40px] rounded-lg hover:bg-hover inline-flex items-center justify-center text-ink-2"
            >
              <X className="w-4 h-4" />
            </button>
          ) : (
            <button
              type="button"
              onClick={() => setConfirmCancel(true)}
              className="min-h-[44px] md:min-h-[34px] px-2.5 rounded-lg hover:bg-hover text-xs font-medium text-ink-2"
            >
              Cancel Setup
            </button>
          )}
        </div>

        {confirmCancel && (step === 'mnemonic' || step === 'verify') && (
          <div className="mx-5 mt-4 p-3 rounded-xl border border-danger/30 bg-[var(--status-danger-soft)] space-y-2 text-xs">
            <p className="text-danger font-medium">Discard Vault setup? Your recovery words won&apos;t be saved.</p>
            <div className="flex items-center justify-end gap-2">
              <button type="button" onClick={() => setConfirmCancel(false)} className="min-h-[44px] md:min-h-[32px] px-3 rounded-lg bg-surface border border-[var(--border-subtle)] text-ink font-medium">Keep Setup</button>
              <button type="button" onClick={discardAndClose} className="min-h-[44px] md:min-h-[32px] px-3 rounded-lg bg-danger-bg text-white font-semibold">Discard</button>
            </div>
          </div>
        )}

        <div className="p-5 space-y-4">
          {step === 'password' && (
            <>
              <input
                type="password"
                enterKeyHint="done"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                onFocus={(e) => e.currentTarget.scrollIntoView({ block: 'center', behavior: 'smooth' })}
                placeholder="Create strong Vault Master Password"
                className="w-full min-h-[48px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm focus:outline-none focus:border-vault"
              />
              <input
                type="password"
                enterKeyHint="done"
                value={confirmPassword}
                onChange={(e) => setConfirmPassword(e.target.value)}
                placeholder="Confirm Vault Master Password"
                className="w-full min-h-[48px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm focus:outline-none focus:border-vault"
              />
              {confirmPassword.length > 0 && !passwordsMatch && (
                <p className="text-xs text-danger">Passwords do not match.</p>
              )}
              <div className="h-1.5 rounded-full bg-elevated overflow-hidden">
                <div
                  style={{ transform: `scaleX(${passedCount / rules.length})` }}
                  className="h-full w-full origin-left bg-vault transition-transform duration-200"
                />
              </div>
              <ul className="space-y-1.5">
                {rules.map((r) => (
                  <li
                    key={r.label}
                    className={`text-xs flex items-center gap-2 ${r.ok ? 'text-vault' : 'text-ink-muted'}`}
                  >
                    <Check className="w-3.5 h-3.5" /> {r.label}
                  </li>
                ))}
              </ul>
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
            <>
              <p className="text-xs text-ink-2">
                Write down these 24 words offline. AeroDrive cannot recover your Vault without them.
              </p>
              <div className="grid grid-cols-2 sm:grid-cols-3 gap-2">
                {words.map((w, i) => (
                  <div
                    key={`${i}-${w}`}
                    className="px-2.5 py-2 rounded-lg bg-elevated border border-[var(--border-subtle)] text-xs font-mono tabular-nums"
                  >
                    <span className="text-ink-muted mr-1.5">{String(i + 1).padStart(2, '0')}</span>
                    <span className="text-ink">{w}</span>
                  </div>
                ))}
              </div>
              <div className="flex justify-end">
                <button
                  type="button"
                  onClick={() => {
                    void navigator.clipboard?.writeText(words.join(' ')).then(() => {
                      setCopiedWords(true);
                      window.setTimeout(() => setCopiedWords(false), 2000);
                      if (clipClearTimerRef.current !== null) window.clearTimeout(clipClearTimerRef.current);
                      clipClearTimerRef.current = window.setTimeout(() => {
                        clipClearTimerRef.current = null;
                        void navigator.clipboard?.writeText('').catch(() => undefined);
                      }, 60_000);
                    }).catch(() => useUiStore.getState().showToast('Copy failed'));
                  }}
                  className="min-h-[34px] px-3 rounded-lg bg-elevated hover:bg-hover border border-[var(--border-subtle)] text-xs font-medium text-ink inline-flex items-center gap-1.5"
                >
                  {copiedWords ? <Check className="w-3.5 h-3.5 text-vault" /> : <Copy className="w-3.5 h-3.5 text-vault" />}
                  {copiedWords ? 'Copied' : 'Copy 24 Words'}
                </button>
              </div>
              <button
                type="button"
                onClick={() => setStep('verify')}
                className="w-full min-h-[48px] rounded-xl bg-vault text-canvas font-semibold text-sm"
              >
                I Saved All 24 Words — Verify
              </button>
            </>
          )}

          {step === 'verify' && (
            <>
              <p className="text-xs text-ink-2">Confirm these 3 words to finish Vault setup:</p>
              <div className="space-y-2.5">
                {quizIndices.map((idx) => (
                  <div key={idx}>
                    <label className="block text-xs text-ink-2 mb-1">Word #{idx + 1}</label>
                    <input
                      type="text"
                      value={quizInput[idx] ?? ''}
                      onChange={(e) => setQuizInput((p) => ({ ...p, [idx]: e.target.value }))}
                      className="w-full min-h-[44px] px-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm font-mono focus:outline-none focus:border-vault"
                    />
                  </div>
                ))}
              </div>
              <button
                type="button"
                disabled={busy}
                onClick={handleVerify}
                className="w-full min-h-[48px] rounded-xl bg-vault text-canvas font-semibold text-sm disabled:opacity-50"
              >
                {busy ? 'Verifying...' : 'Verify & Open Vault'}
              </button>
            </>
          )}

          {error && <p className="text-xs text-danger text-center">{error}</p>}
        </div>
      </div>
    </div>
  );
}
