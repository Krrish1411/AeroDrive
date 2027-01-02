import { useEffect, useState } from 'react';
import { ChevronDown } from 'lucide-react';
import { scrollIntoViewRespectingMotion } from '../../lib/scrollIntoViewRespectingMotion';
import { COUNTRY_CODES, composeE164Phone } from './countryCodes';

interface PhoneOtpFormProps {
  phoneStep: 'phone' | 'otp';
  phone: string;
  otp: string;
  busy: boolean;
  onPhoneChange: (val: string) => void;
  onOtpChange: (val: string) => void;
  onSubmit: (e: React.FormEvent) => void;
  onChangePhone: () => void;
  onResendCode: () => Promise<boolean>;
}

export function PhoneOtpForm({
  phoneStep,
  phone,
  otp,
  busy,
  onPhoneChange,
  onOtpChange,
  onSubmit,
  onChangePhone,
  onResendCode,
}: PhoneOtpFormProps) {
  const [dialCode, setDialCode] = useState('+91');
  const [localNumber, setLocalNumber] = useState(() =>
    phone.startsWith('+91') ? phone.slice(3) : phone.replace(/^\+\d{1,3}/, '')
  );
  const [resendCooldown, setResendCooldown] = useState(0);

  useEffect(() => {
    if (phoneStep !== 'otp') setResendCooldown(0);
    else setResendCooldown(30);
  }, [phoneStep]);

  useEffect(() => {
    if (resendCooldown <= 0) return;
    const id = window.setTimeout(() => setResendCooldown((c) => Math.max(0, c - 1)), 1000);
    return () => window.clearTimeout(id);
  }, [resendCooldown]);

  return (
    <form onSubmit={onSubmit} className="space-y-3">
      {phoneStep === 'phone' && (
        <div className="flex items-center gap-2">
          <div className="relative shrink-0">
            <select
              aria-label="Country code"
              value={dialCode}
              onChange={(e) => {
                const nextDial = e.target.value;
                setDialCode(nextDial);
                onPhoneChange(composeE164Phone(nextDial, localNumber));
              }}
              className="min-h-[48px] pl-3 pr-8 rounded-xl appearance-none bg-elevated border border-[var(--border-subtle)] text-sm font-mono text-ink dark:[color-scheme:dark] focus:border-drive focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-drive/50 cursor-pointer"
            >
              {COUNTRY_CODES.map((c) => (
                <option key={c.iso} value={c.dial} className="bg-surface text-ink">
                  {c.flag} {c.dial}
                </option>
              ))}
            </select>
            <ChevronDown
              aria-hidden="true"
              className="pointer-events-none absolute right-2.5 top-1/2 -translate-y-1/2 w-4 h-4 text-ink-2"
            />
          </div>
          <input
            type="tel"
            aria-label="Phone number"
            inputMode="tel"
            autoComplete="tel-national"
            enterKeyHint="go"
            value={localNumber}
            onChange={(e) => {
              const nextLocal = e.target.value;
              setLocalNumber(nextLocal);
              onPhoneChange(composeE164Phone(dialCode, nextLocal));
            }}
            onFocus={(e) => scrollIntoViewRespectingMotion(e.currentTarget)}
            placeholder="98765 43210"
            className="flex-1 min-w-0 min-h-[48px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm font-mono focus:border-drive focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-drive/50"
          />
        </div>
      )}
      {phoneStep === 'otp' && (
        <input
          type="text"
          aria-label="Telegram verification code"
          inputMode="numeric"
          autoComplete="one-time-code"
          enterKeyHint="done"
          maxLength={6}
          value={otp}
          onChange={(e) => onOtpChange(e.target.value.replace(/\D/g, '').slice(0, 6))}
          onFocus={(e) => scrollIntoViewRespectingMotion(e.currentTarget, { block: 'center', behavior: 'smooth' })}
          placeholder="Enter 5 or 6-digit Telegram code"
          className="w-full min-h-[48px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm font-mono tracking-widest text-center aero-otp-pop focus:border-drive focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-drive/50"
        />
      )}
      <button
        type="submit"
        disabled={busy}
        className="w-full min-h-[48px] rounded-xl bg-drive text-canvas font-semibold text-sm disabled:opacity-50"
      >
        {busy ? 'Verifying...' : phoneStep === 'phone' ? 'Send Login Code' : 'Verify Code'}
      </button>
      {phoneStep === 'otp' && (
        <div className="flex items-center justify-between gap-2">
          <button
            type="button"
            disabled={busy}
            onClick={onChangePhone}
            className="min-h-[44px] md:min-h-[36px] text-xs text-ink-2 hover:text-ink disabled:opacity-50"
          >
            ← Change phone number
          </button>
          <button
            type="button"
            disabled={busy || resendCooldown > 0}
            onClick={() => {
              void onResendCode().then((ok) => {
                if (ok) setResendCooldown(30);
              });
            }}
            className="min-h-[44px] md:min-h-[36px] text-xs text-drive hover:underline disabled:opacity-50"
          >
            {resendCooldown > 0 ? `Resend in ${resendCooldown}s` : 'Send code again'}
          </button>
        </div>
      )}
    </form>
  );
}
