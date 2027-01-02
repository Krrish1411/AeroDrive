import { useState, type FormEvent } from 'react';
import { formatUserError } from '../../lib/formatUserError';
import { scrollIntoViewRespectingMotion } from '../../lib/scrollIntoViewRespectingMotion';
import { Eye, EyeOff, HelpCircle, KeyRound, Lock, QrCode, ShieldCheck, Zap } from 'lucide-react';
import { apiRequest } from '../../lib/api';
import QrConfigTransferModal from '../settings/QrConfigTransferModal';
import { isValidTelegramApiHash } from './apiValidation';

interface StepOneApiSetupProps {
  onSaved: () => void;
  onOpenGuide: () => void;
}

export function StepOneApiSetup({ onSaved, onOpenGuide }: StepOneApiSetupProps) {
  const [apiId, setApiId] = useState('');
  const [apiHash, setApiHash] = useState('');
  const [showHash, setShowHash] = useState(false);
  const [busy, setBusy] = useState(false);
  const [importOpen, setImportOpen] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (busy) return;
    const idNum = Number.parseInt(apiId.trim(), 10);
    const hash = apiHash.trim();
    if (!Number.isInteger(idNum) || idNum <= 0) {
      setError('Enter a valid numeric Telegram API ID.');
      return;
    }
    if (!isValidTelegramApiHash(hash)) {
      setError('API Hash must be exactly 32 hex characters (0-9, a-f).');
      return;
    }
    setBusy(true);
    setError(null);
    try {
      await apiRequest('/api/v1/auth/credentials', {
        method: 'POST',
        body: JSON.stringify({ api_id: idNum, api_hash: hash }),
      });
      onSaved();
    } catch (err) {
      setError(formatUserError(err, 'Unable to save API credentials.'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="space-y-4">
      <div className="rounded-xl border border-[var(--border-subtle)] bg-elevated p-3.5 space-y-2.5">
        <p className="text-[11px] font-semibold uppercase tracking-wide text-[var(--text-muted)]">
          Why is this needed &amp; why is it safe?
        </p>
        <div className="space-y-2 text-xs text-[var(--text-secondary)]">
          <div className="flex items-start gap-2">
            <Zap className="w-3.5 h-3.5 mt-0.5 shrink-0 text-drive" />
            <span><strong className="text-ink">Direct Connection:</strong> AeroDrive talks straight from your device to Telegram (no middleman server).</span>
          </div>
          <div className="flex items-start gap-2">
            <Lock className="w-3.5 h-3.5 mt-0.5 shrink-0 text-vault" />
            <span><strong className="text-ink">100% Private &amp; Local:</strong> Your keys are encrypted on this device and never leave it.</span>
          </div>
          <div className="flex items-start gap-2">
            <ShieldCheck className="w-3.5 h-3.5 mt-0.5 shrink-0 text-drive" />
            <span><strong className="text-ink">One-Time 60s Setup:</strong> Create free keys at my.telegram.org, paste them below, and unlock QR / Phone login.</span>
          </div>
        </div>
      </div>

      <form onSubmit={(e) => void handleSubmit(e)} className="space-y-2.5">
        <div>
          <label htmlFor="step-one-api-id" className="sr-only">Telegram API ID</label>
          <input
            id="step-one-api-id"
            type="text"
            inputMode="numeric"
            aria-invalid={Boolean(error)}
            aria-describedby={error ? 'step-one-error' : undefined}
            value={apiId}
            onChange={(e) => setApiId(e.target.value)}
            onFocus={(e) => scrollIntoViewRespectingMotion(e.currentTarget, { behavior: 'smooth', block: 'center' })}
            placeholder="API ID (e.g. 12345678)"
            className="w-full min-h-[44px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm font-mono focus:border-drive focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-drive/50"
          />
        </div>
        <div>
          <label htmlFor="step-one-api-hash" className="sr-only">Telegram API Hash</label>
          <div className="relative">
            <input
              id="step-one-api-hash"
              type={showHash ? 'text' : 'password'}
              aria-invalid={Boolean(error)}
              aria-describedby={error ? 'step-one-error' : undefined}
              autoComplete="off"
              autoCapitalize="none"
              autoCorrect="off"
              spellCheck={false}
              enterKeyHint="done"
              value={apiHash}
              onChange={(e) => setApiHash(e.target.value)}
              onFocus={(e) => scrollIntoViewRespectingMotion(e.currentTarget, { behavior: 'smooth', block: 'center' })}
              placeholder="API Hash (32 characters)"
              className="w-full min-h-[44px] pl-3.5 pr-11 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm font-mono focus:border-drive focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-drive/50"
            />
            <button
              type="button"
              onClick={() => setShowHash((v) => !v)}
              aria-label={showHash ? 'Hide API hash' : 'Show API hash'}
              className="absolute right-0.5 top-1/2 -translate-y-1/2 min-h-[44px] min-w-[44px] md:min-h-[36px] md:min-w-[36px] inline-flex items-center justify-center text-ink-2 hover:text-ink"
            >
              {showHash ? <EyeOff className="w-4 h-4" /> : <Eye className="w-4 h-4" />}
            </button>
          </div>
        </div>
        {error && <p id="step-one-error" role="alert" className="text-xs text-[var(--status-danger)] text-center">{error}</p>}
        <button
          type="submit"
          disabled={busy}
          className="w-full min-h-[46px] rounded-xl bg-drive text-canvas font-semibold text-sm flex items-center justify-center gap-2 disabled:opacity-50"
        >
          <KeyRound className="w-4 h-4" />
          {busy ? 'Encrypting...' : 'Save & Continue to Sign In'}
        </button>
      </form>

      <button
        type="button"
        onClick={() => setImportOpen(true)}
        className="w-full min-h-[44px] md:min-h-[36px] rounded-xl border border-[var(--border-subtle)] bg-elevated text-xs text-ink hover:bg-hover flex items-center justify-center gap-1.5"
      >
        <QrCode className="w-3.5 h-3.5 text-drive" />
        Import .aeroconfig or QR Backup
      </button>
      <button
        type="button"
        onClick={onOpenGuide}
        className="w-full min-h-[44px] md:min-h-[36px] text-xs text-ink-2 hover:text-ink flex items-center justify-center gap-1.5"
      >
        <HelpCircle className="w-3.5 h-3.5" />
        Need help? View 3-step guide
      </button>
      {importOpen && <QrConfigTransferModal onClose={() => setImportOpen(false)} />}
    </div>
  );
}
