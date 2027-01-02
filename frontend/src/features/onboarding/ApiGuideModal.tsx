import { useRef, useState } from 'react';
import { Check, Copy, ExternalLink, Eye, EyeOff, ShieldCheck } from 'lucide-react';
import { ResponsiveSheet } from '../../components/ui/ResponsiveSheet';
import { apiRequest } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';
import { scrollIntoViewRespectingMotion } from '../../lib/scrollIntoViewRespectingMotion';
import { isValidTelegramApiHash } from './apiValidation';

interface ApiGuideModalProps {
  initialApiId?: number;
  savedHashHint?: string;
  onClose: () => void;
  onSaved: (apiId: number, hashHint: string) => void;
}

export function ApiGuideModal({ initialApiId, savedHashHint, onClose, onSaved }: ApiGuideModalProps) {
  const [apiId, setApiId] = useState(() => (initialApiId ? String(initialApiId) : ''));
  const [apiHash, setApiHash] = useState('');
  const [showHash, setShowHash] = useState(false);
  const [saving, setSaving] = useState(false);
  const [copied, setCopied] = useState(false);
  const [copyStatus, setCopyStatus] = useState('');
  const [error, setError] = useState<string | null>(null);
  const apiHashRef = useRef<HTMLInputElement | null>(null);

  const handleCopyUrl = () => {
    void navigator.clipboard?.writeText('https://my.telegram.org').then(() => {
      setCopied(true);
      setCopyStatus('URL copied to clipboard.');
      window.setTimeout(() => { setCopied(false); setCopyStatus(''); }, 1500);
    }).catch(() => {
      setCopyStatus('Could not copy URL — please open my.telegram.org directly.');
    });
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const numericId = Number.parseInt(apiId.trim(), 10);
    const trimmedHash = apiHash.trim();
    if (!Number.isFinite(numericId) || numericId <= 0 || !isValidTelegramApiHash(trimmedHash)) {
      setError('Enter a valid numeric API ID and 32-character hexadecimal API Hash.');
      return;
    }
    setSaving(true);
    setError(null);
    try {
      await apiRequest('/api/v1/auth/credentials', {
        method: 'POST',
        body: JSON.stringify({ api_id: numericId, api_hash: trimmedHash }),
      });
      const hashHint = '••••••••' + trimmedHash.slice(-4);
      onSaved(numericId, hashHint);
    } catch (err) {
      setError(formatUserError(err, 'Failed to save credentials'));
    } finally {
      setSaving(false);
    }
  };

  return (
    <ResponsiveSheet
      open
      onOpenChange={(open) => { if (!open && !saving) onClose(); }}
      title="Telegram API Setup"
      maxWidthClass="sm:max-w-lg"
    >
      <div className="space-y-4">
        <div className="rounded-xl p-3.5 bg-[var(--accent-vault-soft)] border border-[var(--accent-vault-border)] flex gap-3">
          <ShieldCheck className="w-5 h-5 text-vault shrink-0 mt-0.5" />
          <p className="text-xs leading-relaxed text-ink">
            Your API keys are encrypted locally on this device (Android KeyStore, Windows DPAPI,
            or Linux Secret Service with a local machine-key fallback if no keyring daemon is active)
            and are never sent to any third-party server.
          </p>
        </div>

        <ol className="space-y-2 text-sm text-ink-2 list-decimal list-inside">
          <li>
            Open{' '}
            <a
              href="https://my.telegram.org"
              target="_blank"
              rel="noreferrer"
              className="text-drive hover:underline min-h-[44px] md:min-h-0 inline-flex items-center gap-1"
            >
              my.telegram.org <ExternalLink className="w-3.5 h-3.5" />
            </a>{' '}
            <button
              type="button"
              onClick={handleCopyUrl}
              className="min-h-[44px] md:min-h-[32px] px-2.5 rounded-lg bg-elevated text-[11px] text-ink-2 hover:text-ink inline-flex items-center gap-1 active:scale-[0.97] align-middle"
            >
              {copied ? <Check className="w-3 h-3 text-vault" /> : <Copy className="w-3 h-3" />}
              {copied ? 'Copied' : 'Copy URL'}
            </button>{' '}
            <span role="status" aria-live="polite" className="sr-only">{copyStatus}</span>
            and sign in with your Telegram phone number.
          </li>
          <li>
            Select <span className="text-ink font-medium">API development tools</span> and create
            an app (any short title).
          </li>
          <li>
            Copy your <span className="font-mono text-ink">api_id</span> and{' '}
            <span className="font-mono text-ink">api_hash</span> below.
          </li>
        </ol>

        <div className="rounded-xl p-3 bg-elevated border border-[var(--border-subtle)] text-[11px] text-ink-2 leading-relaxed">
          <strong className="text-ink">Seeing &ldquo;ERROR&rdquo; on my.telegram.org?</strong>{' '}
          Turn off any VPN or ad-blocker, or open the link in an Incognito/Private browser window and try again.
        </div>

        <form onSubmit={handleSubmit} className="space-y-3 pt-1">
          <div>
            <label htmlFor="api-guide-api-id" className="block text-xs text-ink-2 mb-1">API ID (numeric)</label>
            <input
              id="api-guide-api-id"
              type="text"
              inputMode="numeric"
              enterKeyHint="next"
              aria-invalid={Boolean(error)}
              aria-describedby={error ? 'api-guide-error' : undefined}
              value={apiId}
              onChange={(e) => setApiId(e.target.value)}
              onKeyDown={(e) => {
                if (e.nativeEvent.isComposing || e.keyCode === 229) return;
                if (e.key === 'Enter') {
                  e.preventDefault();
                  apiHashRef.current?.focus();
                }
              }}
              onFocus={(e) => scrollIntoViewRespectingMotion(e.currentTarget, { block: 'center', behavior: 'smooth' })}
              placeholder="12345678"
              className="w-full min-h-[48px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] text-ink font-mono text-sm focus:border-drive focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-drive/50"
            />
          </div>

          <div>
            <div className="flex items-center justify-between mb-1">
              <label htmlFor="api-guide-api-hash" className="block text-xs text-ink-2">API Hash</label>
              {savedHashHint && (
                <span className="text-[11px] font-mono text-drive">Saved: {savedHashHint}</span>
              )}
            </div>
            <div className="relative">
              <input
                id="api-guide-api-hash"
                ref={apiHashRef}
                type={showHash ? 'text' : 'password'}
                aria-invalid={Boolean(error)}
                aria-describedby={error ? 'api-guide-error' : undefined}
                enterKeyHint="done"
                value={apiHash}
                onChange={(e) => setApiHash(e.target.value)}
                onFocus={(e) => scrollIntoViewRespectingMotion(e.currentTarget, { block: 'center', behavior: 'smooth' })}
                placeholder={savedHashHint ? 'Saved encrypted — paste new hash to replace' : '32-character hexadecimal hash'}
                className="w-full min-h-[48px] pl-3.5 pr-11 rounded-xl bg-elevated border border-[var(--border-subtle)] text-ink font-mono text-sm focus:border-drive focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-drive/50"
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

          {error && <p id="api-guide-error" role="alert" className="text-xs text-danger">{error}</p>}

          <button
            type="submit"
            disabled={saving}
            className="w-full min-h-[48px] rounded-xl bg-drive text-canvas font-semibold text-sm hover:opacity-95 active:scale-[0.99] disabled:opacity-50"
          >
            {saving ? 'Encrypting & Saving...' : 'Save Encrypted Credentials'}
          </button>
        </form>
      </div>
    </ResponsiveSheet>
  );
}
