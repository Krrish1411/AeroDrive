import { useCallback, useEffect, useRef, useState } from 'react';
import { Fingerprint, KeyRound, Lock, ShieldCheck } from 'lucide-react';
import { apiRequest } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';
import { scrollIntoViewRespectingMotion } from '../../lib/scrollIntoViewRespectingMotion';
import { isDesktopPlatform } from '../../lib/platform';
import {
  enrollVaultBiometric,
  getVaultBiometricStatus,
  unlockVaultBiometric,
  wipeVaultBiometric,
} from '../../lib/vaultBiometric';
import { useVaultStore } from '../../stores/useVaultStore';
import { useDriveStore } from '../../stores/useDriveStore';
import { useUiStore } from '../../stores/useUiStore';

export function VaultUnlockGate() {
  const [mode, setMode] = useState<'password' | 'mnemonic'>('password');
  const [password, setPassword] = useState('');
  const [mnemonic, setMnemonic] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [shake, setShake] = useState(false);
  const [bioAvailable, setBioAvailable] = useState(false);
  const [bioEnrolled, setBioEnrolled] = useState(false);
  const [enableBio, setEnableBio] = useState(false);
  const bioPromptedRef = useRef(false);
  const submittingRef = useRef(false);

  const initialized = useVaultStore((s) => s.initialized);
  const markInitialized = useVaultStore((s) => s.markInitialized);
  const markUnlocked = useVaultStore((s) => s.markUnlocked);
  const autoLockSec = useVaultStore((s) => s.autoLockSec);
  const setVaultWizardOpen = useUiStore((s) => s.setVaultWizardOpen);

  const triggerShake = () => {
    setShake(true);
    window.setTimeout(() => setShake(false), 300);
  };

  const handleBiometricUnlock = useCallback(async () => {
    setBusy(true);
    setError(null);
    try {
      const secret = await unlockVaultBiometric();
      await apiRequest('/api/v1/vault/unlock', {
        method: 'POST',
        body: JSON.stringify({ password: secret }),
      });
      markUnlocked(autoLockSec);
      void Promise.all([useDriveStore.getState().fetchNodes(), useDriveStore.getState().fetchStats()]);
    } catch (err) {
      const msg = String((err as { message?: unknown } | null)?.message ?? err ?? '');
      if (msg.includes('biometric_invalidated') || /ERR_VAULT_INVALID_PASSWORD|Invalid password/i.test(msg)) {
        await wipeVaultBiometric();
        setBioEnrolled(false);
        setError('Saved biometrics no longer match your Vault password — unlock once with your password to re-enable.');
      } else if (/cancel|password|dismiss|paused/i.test(msg)) {
        // User canceled or switched to password input; stay silent.
      } else if (msg) {
        setError(formatUserError(err, 'Biometric unlock failed'));
      }
    } finally {
      submittingRef.current = false;
      setBusy(false);
    }
  }, [autoLockSec, markUnlocked]);

  useEffect(() => {
    let active = true;
    apiRequest<{ initialized: boolean; unlocked: boolean }>('/api/v1/vault/status')
      .then((st) => {
        if (!active) return;
        markInitialized(Boolean(st.initialized));
        if (st.unlocked) markUnlocked(autoLockSec);
      })
      .catch(() => undefined);
    return () => { active = false; };
  }, [autoLockSec, markInitialized, markUnlocked]);

  useEffect(() => {
    let active = true;
    void getVaultBiometricStatus().then((st) => {
      if (!active) return;
      setBioAvailable(st.available);
      setBioEnrolled(st.enrolled);
      if (st.available && st.enrolled && !bioPromptedRef.current) {
        bioPromptedRef.current = true;
        void handleBiometricUnlock();
      }
    });
    return () => {
      active = false;
    };
  }, [handleBiometricUnlock]);

  const handleUnlock = async (e: React.FormEvent) => {
    e.preventDefault();
    if (submittingRef.current || busy) return;
    const trimmed = mode === 'password' ? password : mnemonic.trim();
    if (!trimmed) {
      setError(mode === 'password' ? 'Enter your Vault password.' : 'Enter your 24-word recovery phrase.');
      return;
    }
    submittingRef.current = true;
    setBusy(true);
    setError(null);
    try {
      const body = mode === 'password' ? { password } : { mnemonic_24: mnemonic.trim() };
      await apiRequest('/api/v1/vault/unlock', { method: 'POST', body: JSON.stringify(body) });
      if (mode === 'password' && bioAvailable && !bioEnrolled && enableBio && password) {
        try {
          const enrolled = await enrollVaultBiometric(password);
          if (enrolled) setBioEnrolled(true);
        } catch {
          // Biometric enrollment is optional; proceed with unlocked Vault.
        }
      }
      markUnlocked(autoLockSec);
      void Promise.all([useDriveStore.getState().fetchNodes(), useDriveStore.getState().fetchStats()]);
      setPassword('');
      setMnemonic('');
    } catch (err) {
      const msg = String((err as { message?: unknown } | null)?.message ?? err ?? '');
      if (/not been initialized|VAULT_NOT_INITIALIZED/i.test(msg)) {
        markInitialized(false);
      }
      setError(formatUserError(err, 'Invalid password or recovery phrase'));
      triggerShake();
    } finally {
      submittingRef.current = false;
      setBusy(false);
    }
  };

  return (
    <div className="flex-1 flex flex-col items-center overflow-y-auto p-4 pb-[calc(5rem+max(env(safe-area-inset-bottom,0px),var(--aero-kb-inset,0px)))] md:pb-4">
      <div
        className={`aero-glass rounded-2xl w-full max-w-md my-auto p-6 space-y-5 border-[var(--accent-vault-border)] ${
          shake ? 'aero-shake' : 'aero-enter'
        }`}
      >
        <div className="text-center space-y-2">
          <div className="mx-auto w-12 h-12 rounded-2xl bg-[var(--accent-vault-soft)] border border-[var(--accent-vault-border)] flex items-center justify-center">
            <Lock className="w-6 h-6 text-vault" />
          </div>
          <h2 className="text-lg font-semibold text-ink inline-flex items-center justify-center gap-2">
            Encrypted Vault Locked
            <span className="px-1.5 py-0.5 rounded text-[11px] font-mono font-semibold uppercase tracking-wider bg-[var(--accent-vault-soft)] text-vault border border-[var(--accent-vault-border)]">
              Beta
            </span>
          </h2>
          <p className="text-xs text-ink-2">
            End-to-end encrypted private space. Your files unlock only in temporary memory and auto-lock when closed.
          </p>
        </div>

        <div role="tablist" aria-label="Unlock method" className="grid grid-cols-2 gap-1 p-1 rounded-xl bg-elevated border border-[var(--border-subtle)]">
          <button
            type="button"
            role="tab"
            aria-selected={mode === 'password'}
            onClick={() => setMode('password')}
            className={`min-h-[44px] md:min-h-[38px] rounded-lg text-xs font-medium ${
              mode === 'password' ? 'bg-[var(--accent-vault-soft)] text-vault' : 'text-ink-2'
            }`}
          >
            Master Password
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={mode === 'mnemonic'}
            onClick={() => setMode('mnemonic')}
            className={`min-h-[44px] md:min-h-[38px] rounded-lg text-xs font-medium ${
              mode === 'mnemonic' ? 'bg-[var(--accent-vault-soft)] text-vault' : 'text-ink-2'
            }`}
          >
            24-Word Phrase
          </button>
        </div>

        {bioAvailable && bioEnrolled && (
          <button
            type="button"
            disabled={busy}
            onClick={() => void handleBiometricUnlock()}
            className="w-full min-h-[48px] rounded-xl bg-[var(--accent-vault-soft)] border border-[var(--accent-vault-border)] text-vault font-semibold text-sm inline-flex items-center justify-center gap-2 active:scale-[0.97] disabled:opacity-50"
          >
            <Fingerprint className="w-4 h-4" />
            Unlock with Fingerprint
          </button>
        )}

        <form onSubmit={handleUnlock} className="space-y-3">
          {mode === 'password' ? (
            <>
              <input
                type="password"
                aria-label="Vault master password"
                maxLength={512}
                autoFocus={isDesktopPlatform()}
                enterKeyHint="done"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                onFocus={(e) => scrollIntoViewRespectingMotion(e.currentTarget, { block: 'center', behavior: 'smooth' })}
                placeholder="Enter Vault Master Password"
                className="w-full min-h-[48px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm focus:border-vault focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-vault/50"
              />
              {bioAvailable && !bioEnrolled && (
                <label className="flex items-center gap-2 text-xs text-ink-2 cursor-pointer select-none min-h-[44px]">
                  <input
                    type="checkbox"
                    checked={enableBio}
                    onChange={(e) => setEnableBio(e.target.checked)}
                    className="rounded border-[var(--border-subtle)] accent-[var(--accent-vault)]"
                  />
                  Enable Fingerprint Unlock on this device
                </label>
              )}
            </>
          ) : (
            <textarea
              rows={3}
              aria-label="24-word recovery phrase"
              maxLength={2048}
              value={mnemonic}
              onChange={(e) => setMnemonic(e.target.value)}
              onFocus={(e) => scrollIntoViewRespectingMotion(e.currentTarget, { block: 'center', behavior: 'smooth' })}
              placeholder="Enter your 24 recovery words separated by spaces"
              className="w-full p-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-mono focus:border-vault focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-vault/50"
            />
          )}

          {error && <p role="alert" className="text-xs text-danger text-center">{error}</p>}

          <button
            type="submit"
            disabled={busy}
            className="w-full min-h-[48px] rounded-xl bg-vault text-canvas font-semibold text-sm inline-flex items-center justify-center gap-2 disabled:opacity-50"
          >
            <ShieldCheck className="w-4 h-4" />
            {busy ? 'Unlocking...' : 'Unlock Vault'}
          </button>
        </form>

        {!initialized && (
          <button
            type="button"
            onClick={() => setVaultWizardOpen(true)}
            className="w-full min-h-[44px] rounded-xl text-xs text-vault hover:bg-hover inline-flex items-center justify-center gap-1.5"
          >
            <KeyRound className="w-3.5 h-3.5" /> First time? Initialize Encrypted Vault
          </button>
        )}
      </div>
    </div>
  );
}
