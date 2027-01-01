import { useEffect, useRef, useState } from 'react';
import { Check, Copy, ExternalLink, ShieldCheck, KeyRound, X } from 'lucide-react';
import { useAnimatedPresence } from '../../hooks/useAnimatedPresence';
import { useFocusTrap } from '../../hooks/useFocusTrap';
import { apiRequest } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';

interface ApiGuideModalProps {
  initialApiId?: number;
  savedHashHint?: string;
  onClose: () => void;
  onSaved: (apiId: number, hashHint: string) => void;
}

export function ApiGuideModal({ initialApiId, savedHashHint, onClose, onSaved }: ApiGuideModalProps) {
  const [apiId, setApiId] = useState(() => (initialApiId ? String(initialApiId) : ''));
  const [apiHash, setApiHash] = useState('');
  const [saving, setSaving] = useState(false);
  const [copied, setCopied] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [closing, setClosing] = useState(false);
  const { rendered, exiting } = useAnimatedPresence(!closing);
  const requestClose = () => { if (!closing) { setClosing(true); window.setTimeout(onClose, 120); } };
  const apiHashRef = useRef<HTMLInputElement | null>(null);
  const dialogRef = useRef<HTMLDivElement | null>(null);
  useFocusTrap(dialogRef, true);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape' && !saving) requestClose(); };
    const onBack = (e: Event) => { e.preventDefault(); if (!saving) requestClose(); };
    window.addEventListener('keydown', onKey);
    window.addEventListener('aerodrive:close-local-overlays', onBack);
    return () => { window.removeEventListener('keydown', onKey); window.removeEventListener('aerodrive:close-local-overlays', onBack); };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [onClose, saving, closing]);

  const handleCopyUrl = () => {
    void navigator.clipboard?.writeText('https://my.telegram.org').then(() => {
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    }).catch(() => undefined);
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const numericId = Number.parseInt(apiId.trim(), 10);
    const trimmedHash = apiHash.trim();
    if (!Number.isFinite(numericId) || numericId <= 0 || trimmedHash.length < 16) {
      setError('Enter a valid numeric api_id and 32-character api_hash.');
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

  if (!rendered) return null;
  return (
    <div className={`aero-modal-backdrop ${exiting ? 'aero-exit pointer-events-none' : ''}`}>
      <div ref={dialogRef} role="dialog" aria-modal="true" aria-labelledby="api-guide-modal-title" className={`aero-modal rounded-2xl w-full max-w-lg max-h-[96%] overflow-y-auto ${exiting ? 'aero-exit pointer-events-none' : 'aero-modal-pop'}`}>
        <div className="aero-modal-header flex items-center justify-between px-5 py-4 border-b border-[var(--border-subtle)]">
          <div className="flex items-center gap-2.5">
            <KeyRound className="w-5 h-5 text-drive" />
            <h2 id="api-guide-modal-title" className="text-base font-semibold">Telegram API Setup</h2>
          </div>
          <button
            type="button"
            onClick={requestClose}
            aria-label="Close"
            className="min-h-[40px] min-w-[40px] inline-flex items-center justify-center rounded-lg hover:bg-hover text-ink-2"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="p-5 space-y-4">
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
                className="text-drive hover:underline inline-flex items-center gap-1"
              >
                my.telegram.org <ExternalLink className="w-3.5 h-3.5" />
              </a>{' '}
              <button
                type="button"
                onClick={handleCopyUrl}
                className="min-h-[32px] px-2 rounded-lg bg-elevated text-[11px] text-ink-2 hover:text-ink inline-flex items-center gap-1 active:scale-[0.97] align-middle"
              >
                {copied ? <Check className="w-3 h-3 text-vault" /> : <Copy className="w-3 h-3" />}
                {copied ? 'Copied' : 'Copy URL'}
              </button>{' '}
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
              <label className="block text-xs text-ink-2 mb-1">API ID (numeric)</label>
              <input
                type="text"
                inputMode="numeric"
                enterKeyHint="next"
                value={apiId}
                onChange={(e) => setApiId(e.target.value)}
                onKeyDown={(e) => {
                  if (e.nativeEvent.isComposing || e.keyCode === 229) return;
                  if (e.key === 'Enter') {
                    e.preventDefault();
                    apiHashRef.current?.focus();
                  }
                }}
                onFocus={(e) => e.currentTarget.scrollIntoView({ block: 'center', behavior: 'smooth' })}
                placeholder="12345678"
                className="w-full min-h-[48px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] text-ink font-mono text-sm focus:outline-none focus:border-drive"
              />
            </div>

            <div>
              <div className="flex items-center justify-between mb-1">
                <label className="block text-xs text-ink-2">API Hash</label>
                {savedHashHint && (
                  <span className="text-[11px] font-mono text-drive">Saved: {savedHashHint}</span>
                )}
              </div>
              <input
                ref={apiHashRef}
                type="password"
                enterKeyHint="done"
                value={apiHash}
                onChange={(e) => setApiHash(e.target.value)}
                onFocus={(e) => e.currentTarget.scrollIntoView({ block: 'center', behavior: 'smooth' })}
                placeholder={savedHashHint ? 'Saved encrypted — paste new hash to replace' : '32-character hexadecimal hash'}
                className="w-full min-h-[48px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] text-ink font-mono text-sm focus:outline-none focus:border-drive"
              />
            </div>

            {error && <p className="text-xs text-danger">{error}</p>}

            <button
              type="submit"
              disabled={saving}
              className="w-full min-h-[48px] rounded-xl bg-drive text-canvas font-semibold text-sm hover:opacity-95 active:scale-[0.99] disabled:opacity-50"
            >
              {saving ? 'Encrypting & Saving...' : 'Save Encrypted Credentials'}
            </button>
          </form>
        </div>
      </div>
    </div>
  );
}
