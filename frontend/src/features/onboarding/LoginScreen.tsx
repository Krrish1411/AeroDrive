import { useCallback, useEffect, useRef, useState } from 'react';
import { CheckCircle2, QrCode, Smartphone } from 'lucide-react';
import { apiRequest } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';
import { APP_VERSION } from '../../lib/version';
import { useSlidingPill } from '../../hooks/useSlidingPill';
import type { AuthStatusDTO } from '../../lib/types';
import { useUiStore } from '../../stores/useUiStore';
import { ApiGuideModal } from './ApiGuideModal';
import { StepOneApiSetup } from './StepOneApiSetup';
import { PhoneOtpForm } from './PhoneOtpForm';
import { TwoFactorModal } from './TwoFactorModal';

type LoginTab = 'qr' | 'phone';
type PhoneStep = 'phone' | 'otp';

interface LoginScreenProps {
  onAuthenticated: () => void;
}

export function LoginScreen({ onAuthenticated }: LoginScreenProps) {
  const [tab, setTab] = useState<LoginTab>('qr');
  const [guideOpen, setGuideOpen] = useState(false);
  const [checkingCreds, setCheckingCreds] = useState(true);
  const [hasCredentials, setHasCredentials] = useState(false);
  const [savedApiId, setSavedApiId] = useState<number | undefined>(undefined);
  const [savedHashHint, setSavedHashHint] = useState<string | undefined>(undefined);
  const [phoneStep, setPhoneStep] = useState<PhoneStep>('phone');
  const [phone, setPhone] = useState('');
  const [otp, setOtp] = useState('');
  const [twoFactorOpen, setTwoFactorOpen] = useState(false);
  const [hint, setHint] = useState('');
  const [qrDataUrl, setQrDataUrl] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const qrAutoTriedRef = useRef(false);
  const qrStartingRef = useRef(false);
  const twoFactorDismissedRef = useRef(false);

  const qrUri = useUiStore((s) => s.qrUri);
  const { containerRef, registerItem, indicatorStyle } = useSlidingPill(tab);

  const startQr = useCallback(async () => {
    if (qrStartingRef.current) return;
    qrStartingRef.current = true;
    setBusy(true);
    setError(null);
    try {
      const res = await apiRequest<{ status?: string; qr_uri?: string }>('/api/v1/auth/qr/start', { method: 'POST' });
      if (res.status === 'authenticated') { onAuthenticated(); return; }
      if (res.status === 'awaiting_2fa') { setTwoFactorOpen(true); return; }
      if (res.qr_uri) useUiStore.getState().setQrUri(res.qr_uri);
    } catch (err) {
      setError(formatUserError(err, 'Unable to start QR login'));
    } finally {
      qrStartingRef.current = false;
      setBusy(false);
    }
  }, [onAuthenticated]);

  useEffect(() => {
    let active = true;
    void apiRequest<AuthStatusDTO>('/api/v1/auth/status')
      .then((st) => {
        if (!active) return;
        setHasCredentials(Boolean(st.has_credentials));
        setSavedApiId(st.api_id);
        setSavedHashHint(st.api_hash_hint);
        if (st.logged_in) onAuthenticated();
        else if (st.status === 'awaiting_2fa') { setHint(st.hint ?? ''); setTwoFactorOpen(true); }
      })
      .catch((err) => {
        if (active) setError(formatUserError(err, 'Engine unreachable'));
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
        .then((st) => {
          if (!active) return;
          if (st.logged_in) onAuthenticated();
          else if (st.status === 'awaiting_2fa' && !twoFactorDismissedRef.current) { setHint(st.hint ?? ''); setTwoFactorOpen(true); }
        })
        .catch(() => undefined);
    }, 3000);
    return () => { active = false; window.clearInterval(timer); };
  }, [hasCredentials, tab, qrDataUrl, onAuthenticated]);

  useEffect(() => {
    const cancelQr = () => {
      void apiRequest('/api/v1/auth/qr/cancel', { method: 'POST' }).catch(() => undefined);
      useUiStore.getState().setQrUri(''); setQrDataUrl(null);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      if (twoFactorOpen) { twoFactorDismissedRef.current = true; setTwoFactorOpen(false); setHint(''); return; }
      if (guideOpen) return;
      if (qrDataUrl || qrUri) cancelQr();
    };
    const onCloseOverlays = (e: Event) => {
      if (twoFactorOpen) { e.preventDefault(); twoFactorDismissedRef.current = true; setTwoFactorOpen(false); setHint(''); return; }
      if (guideOpen) { e.preventDefault(); setGuideOpen(false); return; }
      if (qrDataUrl || qrUri) { e.preventDefault(); cancelQr(); }
    };
    window.addEventListener('keydown', onKey);
    window.addEventListener('aerodrive:close-local-overlays', onCloseOverlays);
    return () => { window.removeEventListener('keydown', onKey); window.removeEventListener('aerodrive:close-local-overlays', onCloseOverlays); };
  }, [twoFactorOpen, guideOpen, qrDataUrl, qrUri]);

  useEffect(() => {
    if (!qrUri) return;
    let active = true;
    void import('qrcode')
      .then(({ default: QRCode }) => QRCode.toDataURL(qrUri, { width: 220, margin: 1 }))
      .then((url) => { if (active) setQrDataUrl(url); })
      .catch(() => undefined);
    return () => { active = false; };
  }, [qrUri]);

  const phoneSubmittingRef = useRef(false);
  const handlePhoneSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (phoneSubmittingRef.current || busy) return;
    phoneSubmittingRef.current = true;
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
        if (res.status === 'awaiting_2fa') { setHint(res.hint ?? ''); setTwoFactorOpen(true); }
        else onAuthenticated();
      }
    } catch (err) {
      setError(formatUserError(err, 'Authentication step failed'));
    } finally {
      phoneSubmittingRef.current = false;
      setBusy(false);
    }
  };

  if (checkingCreds) return <div className="min-h-screen bg-canvas text-ink-2 flex items-center justify-center p-4 text-xs">Checking local credentials...</div>;

  return (
    <div
      style={{ paddingBottom: 'calc(1.5rem + max(env(safe-area-inset-bottom, 0px), var(--aero-kb-inset, 0px)))' }}
      className="min-h-[100dvh] max-h-[100dvh] overflow-y-auto bg-canvas text-ink flex flex-col px-4 pt-[calc(1rem+env(safe-area-inset-top,0px))]"
    >
      <div className="aero-modal aero-modal-pop rounded-2xl w-full max-w-md my-auto mx-auto p-6 space-y-5">
        <div className="text-center space-y-1">
          <div className="inline-flex items-center gap-2 px-3 py-1 rounded-full bg-elevated text-xs font-mono text-drive">
            AeroDrive v{APP_VERSION}
          </div>
          <h1 className="text-xl font-semibold">
            {hasCredentials ? 'Sign In to Telegram' : 'Step 1: Private Telegram API'}
          </h1>
          <p className="text-xs text-ink-2">
            Connects directly to your own Telegram account — no middleman servers.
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
              <span className="flex items-center gap-1.5 text-vault font-medium"><CheckCircle2 aria-hidden="true" className="w-4 h-4" />API Keys Encrypted</span>
              <button type="button" aria-label="Edit Telegram API credentials" onClick={() => setGuideOpen(true)} className="min-h-[44px] sm:min-h-0 px-2 inline-flex items-center text-ink-2 hover:text-ink underline">Edit</button>
            </div>
            <div ref={containerRef} role="tablist" aria-label="Sign-in method" onKeyDown={(e) => { if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') { e.preventDefault(); const next = tab === 'qr' ? 'phone' : 'qr'; setTab(next); document.getElementById(next === 'qr' ? 'login-tab-qr' : 'login-tab-phone')?.focus(); } }} className="relative grid grid-cols-2 p-1 rounded-xl bg-elevated border border-[var(--border-subtle)]">
              <div style={indicatorStyle} className="aero-pill-indicator absolute top-0 left-0 rounded-lg bg-[var(--accent-drive-soft)] border border-[var(--accent-drive-border)] pointer-events-none" />
              <button ref={registerItem('qr')} id="login-tab-qr" type="button" role="tab" aria-selected={tab === 'qr'} aria-controls="login-auth-panel" tabIndex={tab === 'qr' ? 0 : -1} onClick={() => setTab('qr')} className="relative z-10 min-h-[44px] sm:min-h-[40px] rounded-lg text-xs font-medium flex items-center justify-center gap-1.5"><QrCode aria-hidden="true" className="w-4 h-4" /> QR Code</button>
              <button ref={registerItem('phone')} id="login-tab-phone" type="button" role="tab" aria-selected={tab === 'phone'} aria-controls="login-auth-panel" tabIndex={tab === 'phone' ? 0 : -1} onClick={() => setTab('phone')} className="relative z-10 min-h-[44px] sm:min-h-[40px] rounded-lg text-xs font-medium flex items-center justify-center gap-1.5"><Smartphone aria-hidden="true" className="w-4 h-4" /> Phone / OTP</button>
            </div>
            <div id="login-auth-panel" role="tabpanel" aria-labelledby={tab === 'qr' ? 'login-tab-qr' : 'login-tab-phone'}>
            {tab === 'qr' ? (
              <div className="text-center space-y-3">
                <div className="mx-auto w-[236px] h-[236px] rounded-2xl bg-white p-2 flex items-center justify-center">
                  {qrDataUrl ? (
                    <img src={qrDataUrl} alt="Telegram QR Login" className="w-[220px] h-[220px]" />
                  ) : (
                    <QrCode className="w-16 h-16 text-ink-muted" />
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
              <PhoneOtpForm
                phoneStep={phoneStep}
                phone={phone}
                otp={otp}
                busy={busy}
                onPhoneChange={setPhone}
                onOtpChange={setOtp}
                onSubmit={(e) => void handlePhoneSubmit(e)}
                onChangePhone={() => { if (busy) return; setPhoneStep('phone'); setOtp(''); setError(null); }}
                onResendCode={async () => {
                  if (phoneSubmittingRef.current || busy) return false;
                  phoneSubmittingRef.current = true;
                  setBusy(true); setError(null);
                  try { await apiRequest('/api/v1/auth/phone', { method: 'POST', body: JSON.stringify({ phone }) }); return true; }
                  catch (err) { setError(formatUserError(err, 'Failed to resend code')); return false; }
                  finally { phoneSubmittingRef.current = false; setBusy(false); }
                }}
              />
            )}
            </div>
          </>
        )}

        {error && <p role="alert" className="text-xs text-[var(--status-danger)] text-center">{error}</p>}
      </div>

      {guideOpen && (
        <ApiGuideModal
          initialApiId={savedApiId}
          savedHashHint={savedHashHint}
          onClose={() => setGuideOpen(false)}
          onSaved={(newId, newHint) => {
            void apiRequest('/api/v1/auth/qr/cancel', { method: 'POST' }).catch(() => undefined);
            useUiStore.getState().setQrUri(''); setQrDataUrl(null);
            qrAutoTriedRef.current = false; setSavedApiId(newId); setSavedHashHint(newHint);
            setHasCredentials(true); setError(null); setGuideOpen(false);
          }}
        />
      )}
      <TwoFactorModal
        open={twoFactorOpen}
        hint={hint}
        onSuccess={() => {
          setTwoFactorOpen(false);
          onAuthenticated();
        }}
        onClose={() => { twoFactorDismissedRef.current = true; setTwoFactorOpen(false); }}
      />
    </div>
  );
}
