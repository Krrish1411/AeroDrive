import { useState } from 'react';
import { KeyRound, Lock, ShieldCheck } from 'lucide-react';
import { apiRequest } from '../../lib/api';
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

  const initialized = useVaultStore((s) => s.initialized);
  const markUnlocked = useVaultStore((s) => s.markUnlocked);
  const autoLockSec = useVaultStore((s) => s.autoLockSec);
  const setVaultWizardOpen = useUiStore((s) => s.setVaultWizardOpen);

  const triggerShake = () => {
    setShake(true);
    window.setTimeout(() => setShake(false), 300);
  };

  const handleUnlock = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const body = mode === 'password' ? { password } : { mnemonic_24: mnemonic.trim() };
      await apiRequest('/api/v1/vault/unlock', { method: 'POST', body: JSON.stringify(body) });
      markUnlocked(autoLockSec);
      void Promise.all([useDriveStore.getState().fetchNodes(), useDriveStore.getState().fetchStats()]);
      setPassword('');
      setMnemonic('');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Invalid password or recovery phrase');
      triggerShake();
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="flex-1 flex items-center justify-center p-4">
      <div
        className={`aero-glass rounded-2xl w-full max-w-md p-6 space-y-5 border-[var(--accent-vault-border)] ${
          shake ? 'aero-shake' : 'aero-enter'
        }`}
      >
        <div className="text-center space-y-2">
          <div className="mx-auto w-12 h-12 rounded-2xl bg-[var(--accent-vault-soft)] border border-[var(--accent-vault-border)] flex items-center justify-center">
            <Lock className="w-6 h-6 text-vault" />
          </div>
          <h2 className="text-lg font-semibold text-ink inline-flex items-center justify-center gap-2">
            Encrypted Vault Locked
            <span className="px-1.5 py-0.5 rounded text-[9px] font-mono font-semibold uppercase tracking-wider bg-[var(--accent-vault-soft)] text-vault border border-[var(--accent-vault-border)]">
              Beta
            </span>
          </h2>
          <p className="text-xs text-ink-2">
            ADVC v2 zero-knowledge storage. Metadata decrypts strictly into RAM while unlocked.
          </p>
        </div>

        <div className="grid grid-cols-2 gap-1 p-1 rounded-xl bg-elevated border border-[var(--border-subtle)]">
          <button
            type="button"
            onClick={() => setMode('password')}
            className={`min-h-[38px] rounded-lg text-xs font-medium ${
              mode === 'password' ? 'bg-[var(--accent-vault-soft)] text-vault' : 'text-ink-2'
            }`}
          >
            Master Password
          </button>
          <button
            type="button"
            onClick={() => setMode('mnemonic')}
            className={`min-h-[38px] rounded-lg text-xs font-medium ${
              mode === 'mnemonic' ? 'bg-[var(--accent-vault-soft)] text-vault' : 'text-ink-2'
            }`}
          >
            24-Word Phrase
          </button>
        </div>

        <form onSubmit={handleUnlock} className="space-y-3">
          {mode === 'password' ? (
            <input
              type="password"
              enterKeyHint="done"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              onFocus={(e) => e.currentTarget.scrollIntoView({ block: 'center', behavior: 'smooth' })}
              placeholder="Enter Vault Master Password"
              className="w-full min-h-[48px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm focus:outline-none focus:border-vault"
            />
          ) : (
            <textarea
              rows={3}
              value={mnemonic}
              onChange={(e) => setMnemonic(e.target.value)}
              placeholder="Enter your 24 recovery words separated by spaces"
              className="w-full p-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-mono focus:outline-none focus:border-vault"
            />
          )}

          {error && <p className="text-xs text-danger text-center">{error}</p>}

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
            className="w-full min-h-[40px] rounded-xl text-xs text-vault hover:bg-hover inline-flex items-center justify-center gap-1.5"
          >
            <KeyRound className="w-3.5 h-3.5" /> First time? Initialize Encrypted Vault
          </button>
        )}
      </div>
    </div>
  );
}
