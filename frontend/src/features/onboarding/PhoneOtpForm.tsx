import { useState } from 'react';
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
  onResendCode: () => void;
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

  return (
    <form onSubmit={onSubmit} className="space-y-3">
      {phoneStep === 'phone' && (
        <div className="flex items-center gap-2">
          <select
            aria-label="Country code"
            value={dialCode}
            onChange={(e) => {
              const nextDial = e.target.value;
              setDialCode(nextDial);
              onPhoneChange(composeE164Phone(nextDial, localNumber));
            }}
            className="min-h-[48px] px-2.5 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm font-mono text-ink shrink-0 focus:outline-none focus:border-drive"
          >
            {COUNTRY_CODES.map((c) => (
              <option key={c.iso} value={c.dial}>
                {c.flag} {c.dial}
              </option>
            ))}
          </select>
          <input
            type="tel"
            inputMode="tel"
            autoComplete="tel-national"
            enterKeyHint="go"
            value={localNumber}
            onChange={(e) => {
              const nextLocal = e.target.value;
              setLocalNumber(nextLocal);
              onPhoneChange(composeE164Phone(dialCode, nextLocal));
            }}
            onFocus={(e) => e.currentTarget.scrollIntoView({ block: 'center', behavior: 'smooth' })}
            placeholder="98765 43210"
            className="flex-1 min-w-0 min-h-[48px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm font-mono focus:outline-none focus:border-drive"
          />
        </div>
      )}
      {phoneStep === 'otp' && (
        <input
          type="text"
          inputMode="numeric"
          autoComplete="one-time-code"
          enterKeyHint="done"
          maxLength={6}
          value={otp}
          onChange={(e) => onOtpChange(e.target.value.replace(/\D/g, '').slice(0, 6))}
          onFocus={(e) => e.currentTarget.scrollIntoView({ block: 'center', behavior: 'smooth' })}
          placeholder="Enter 6-digit Telegram code"
          className="w-full min-h-[48px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm font-mono tracking-widest text-center aero-otp-pop focus:outline-none focus:border-drive"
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
            onClick={onChangePhone}
            className="min-h-[36px] text-xs text-ink-2 hover:text-ink"
          >
            ← Change phone number
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={onResendCode}
            className="min-h-[36px] text-xs text-drive hover:underline disabled:opacity-50"
          >
            Send code again
          </button>
        </div>
      )}
    </form>
  );
}
