import { useCallback, useEffect, useRef, useState } from 'react';
import QRCode from 'qrcode';
import { CheckCircle2, QrCode, Smartphone } from 'lucide-react';
import { apiRequest } from '../../lib/api';
import { APP_VERSION } from '../../lib/version';
import { useSlidingPill } from '../../hooks/useSlidingPill';
import type { AuthStatusDTO } from '../../lib/types';
import { useUiStore } from '../../stores/useUiStore';
import { ApiGuideModal } from './ApiGuideModal';
import { StepOneApiSetup } from './StepOneApiSetup';

type LoginTab = 'qr' | 'phone';
type PhoneStep = 'phone' | 'otp' | '2fa';

interface LoginScreenProps {
  onAuthenticated: () => void;
}

export function LoginScreen({ onAuthenticated }: LoginScreenProps) {
  const [tab, setTab] = useState<LoginTab>('qr');
  const [guideOpen, setGuideOpen] = useState(false);
  const [checkingCreds, setCheckingCreds] = useState(true);
  const [hasCredentials, setHasCredentials] = useState(false);
  const [phoneStep, setPhoneStep] = useState<PhoneStep>('phone');
  const [phone, setPhone] = useState('');
  const [otp, setOtp] = useState('');
  const [password2fa, setPassword2fa] = useState('');
  const [hint, setHint] = useState('');
  const [qrDataUrl, setQrDataUrl] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const qrAutoTriedRef = useRef(false);

  const qrUri = useUiStore((s) => s.qrUri);
  const { containerRef, registerItem, indicatorStyle } = useSlidingPill(tab);

  const startQr = useCallback(async () => {
    setBusy(true);
    setError(null);
    try {
      const res = await apiRequest<{ qr_uri: string }>('/api/v1/auth/qr/start', { method: 'POST' });
      useUiStore.getState().setQrUri(res.qr_uri);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to start QR login');
    } finally {
      setBusy(false);
    }
  }, []);

  useEffect(() => {
    let active = true;
    void apiRequest<AuthStatusDTO>('/api/v1/auth/status')
      .then((st) => {
        if (!active) return;
        setHasCredentials(Boolean(st.has_credentials));
        if (st.logged_in) onAuthenticated();
      })
      .catch((err) => {
        if (active) setError(err instanceof Error ? err.message : 'Engine unreachable');
      })
      .finally(() => {
        if (active) setCheckingCreds(false);
      });
    return () => { active = false; };
  }, [onAuthenticated]);

  useEffect(() => {
    if (!hasCredentials || tab !== 'qr' || qrDataUrl || busy || qrAutoTriedRef.current) return;
    qrAutoTriedRef.current = true;
    void startQr();
  }, [hasCredentials, tab, qrDataUrl, busy, startQr]);

  useEffect(() => {
    if (!hasCredentials || tab !== 'qr' || !qrDataUrl) return;
    let active = true;
    const timer = window.setInterval(() => {
      void apiRequest<AuthStatusDTO>('/api/v1/auth/status')
        .then((st) => { if (active && st.logged_in) onAuthenticated(); })
        .catch(() => undefined);
    }, 3000);
    return () => { active = false; window.clearInterval(timer); };
  }, [hasCredentials, tab, qrDataUrl, onAuthenticated]);

  useEffect(() => {
    if (!qrUri) return;
    let active = true;
    QRCode.toDataURL(qrUri, { width: 220, margin: 1 })
      .then((url) => { if (active) setQrDataUrl(url); })
      .catch(() => undefined);
    return () => { active = false; };
  }, [qrUri]);

  const handlePhoneSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      if (phoneStep === 'phone') {
        await apiRequest('/api/v1/auth/phone', { method: 'POST', body: JSON.stringify({ phone }) });
        setPhoneStep('otp');
      } else if (phoneStep === 'otp') {
        const res = await apiRequest<{ status: string; hint?: string }>('/api/v1/auth/otp', {
          method: 'POST',
          body: JSON.stringify({ code: otp }),
        });
        if (res.status === 'awaiting_2fa') {
          setHint(res.hint ?? '');
          setPhoneStep('2fa');
        } else {
          onAuthenticated();
        }
      } else if (phoneStep === '2fa') {
        await apiRequest('/api/v1/auth/2fa', {
          method: 'POST',
          body: JSON.stringify({ password: password2fa }),
        });
        onAuthenticated();
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Authentication step failed');
    } finally {
      setBusy(false);
    }
  };

  if (checkingCreds) {
    return (
      <div className="min-h-screen bg-canvas text-ink-2 flex items-center justify-center p-4 text-xs">
        Checking local credentials...
      </div>
    );
  }

  return (
    <div className="min-h-screen bg-canvas text-ink flex items-center justify-center p-4">
      <div className="aero-modal rounded-2xl w-full max-w-md p-6 space-y-5 aero-enter">
        <div className="text-center space-y-1">
          <div className="inline-flex items-center gap-2 px-3 py-1 rounded-full bg-elevated text-xs font-mono text-drive">
            AeroDrive v{APP_VERSION}
          </div>
          <h1 className="text-xl font-semibold">
            {hasCredentials ? 'Sign In to Telegram' : 'Step 1: Private Telegram API'}
          </h1>
          <p className="text-xs text-ink-2">
            Direct MTProto connection — zero third-party cloud servers.
          </p>
        </div>

        {!hasCredentials ? (
          <StepOneApiSetup
            onSaved={() => {
              qrAutoTriedRef.current = false;
              setError(null);
              setHasCredentials(true);
            }}
            onOpenGuide={() => setGuideOpen(true)}
          />
        ) : (
          <>
            <div className="flex items-center justify-between px-3 py-2 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs">
              <span className="flex items-center gap-1.5 text-vault font-medium">
                <CheckCircle2 className="w-4 h-4" />
                API Keys Encrypted ✓
              </span>
              <button
                type="button"
                onClick={() => setGuideOpen(true)}
                className="text-ink-2 hover:text-ink underline"
              >
                Edit
              </button>
            </div>

            <div
              ref={containerRef}
              className="relative grid grid-cols-2 p-1 rounded-xl bg-elevated border border-[var(--border-subtle)]"
            >
              <div
                style={indicatorStyle}
                className="aero-pill-indicator absolute top-0 left-0 rounded-lg bg-[var(--accent-drive-soft)] border border-[var(--accent-drive-border)] pointer-events-none"
              />
              <button
                ref={registerItem('qr')}
                type="button"
                onClick={() => setTab('qr')}
                className="relative z-10 min-h-[40px] rounded-lg text-xs font-medium flex items-center justify-center gap-1.5"
              >
                <QrCode className="w-4 h-4" /> QR Code
              </button>
              <button
                ref={registerItem('phone')}
                type="button"
                onClick={() => setTab('phone')}
                className="relative z-10 min-h-[40px] rounded-lg text-xs font-medium flex items-center justify-center gap-1.5"
              >
                <Smartphone className="w-4 h-4" /> Phone / OTP
              </button>
            </div>

            {tab === 'qr' ? (
              <div className="text-center space-y-3">
                <div className="mx-auto w-[236px] h-[236px] rounded-2xl bg-white p-2 flex items-center justify-center">
                  {qrDataUrl ? (
                    <img src={qrDataUrl} alt="Telegram QR Login" className="w-[220px] h-[220px]" />
                  ) : (
                    <QrCode className="w-16 h-16 text-slate-400" />
                  )}
                </div>
                <p className="text-xs text-ink-2">
                  Open Telegram → Settings → Devices → Link Desktop Device
                </p>
                <button
                  type="button"
                  onClick={() => void startQr()}
                  disabled={busy}
                  className="w-full min-h-[48px] rounded-xl bg-drive text-canvas font-semibold text-sm disabled:opacity-50"
                >
                  {busy ? 'Generating...' : qrDataUrl ? 'Refresh QR Code' : 'Generate Login QR'}
                </button>
              </div>
            ) : (
              <form onSubmit={(e) => void handlePhoneSubmit(e)} className="space-y-3">
                {phoneStep === 'phone' && (
                  <input
                    type="tel"
                    value={phone}
                    onChange={(e) => setPhone(e.target.value)}
                    onFocus={(e) => e.currentTarget.scrollIntoView({ block: 'center', behavior: 'smooth' })}
                    placeholder="+91 98765 43210"
                    className="w-full min-h-[48px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm font-mono focus:outline-none focus:border-drive"
                  />
                )}
                {phoneStep === 'otp' && (
                  <input
                    type="text"
                    inputMode="numeric"
                    value={otp}
                    onChange={(e) => setOtp(e.target.value)}
                    onFocus={(e) => e.currentTarget.scrollIntoView({ block: 'center', behavior: 'smooth' })}
                    placeholder="Enter 5-digit Telegram code"
                    className="w-full min-h-[48px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm font-mono tracking-widest text-center aero-otp-pop focus:outline-none focus:border-drive"
                  />
                )}
                {phoneStep === '2fa' && (
                  <div className="aero-modal rounded-xl p-3.5 space-y-2">
                    <p className="text-xs font-semibold text-ink">2FA Cloud Password Required</p>
                    {hint && <p className="text-xs text-ink-2">Hint: {hint}</p>}
                    <input
                      type="password"
                      value={password2fa}
                      onChange={(e) => setPassword2fa(e.target.value)}
                      onFocus={(e) => e.currentTarget.scrollIntoView({ block: 'center', behavior: 'smooth' })}
                      placeholder="Cloud 2FA Password"
                      className="w-full min-h-[48px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm focus:outline-none focus:border-drive"
                    />
                  </div>
                )}
                <button
                  type="submit"
                  disabled={busy}
                  className="w-full min-h-[48px] rounded-xl bg-drive text-canvas font-semibold text-sm disabled:opacity-50"
                >
                  {busy ? 'Verifying...' : phoneStep === 'phone' ? 'Send Login Code' : phoneStep === 'otp' ? 'Verify Code' : 'Unlock Account'}
                </button>
                {(phoneStep === 'otp' || phoneStep === '2fa') && (
                  <button
                    type="button"
                    onClick={() => { setPhoneStep('phone'); setOtp(''); setPassword2fa(''); setError(null); }}
                    className="w-full min-h-[36px] text-xs text-ink-2 hover:text-ink"
                  >
                    ← Change phone number
                  </button>
                )}
              </form>
            )}
          </>
        )}

        {error && <p className="text-xs text-[var(--status-danger)] text-center">{error}</p>}
      </div>

      {guideOpen && (
        <ApiGuideModal
          onClose={() => setGuideOpen(false)}
          onSaved={() => {
            qrAutoTriedRef.current = false;
            setHasCredentials(true);
            setError(null);
            setGuideOpen(false);
          }}
        />
      )}
    </div>
  );
}
