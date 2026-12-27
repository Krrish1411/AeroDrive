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
  return (
    <form onSubmit={onSubmit} className="space-y-3">
      {phoneStep === 'phone' && (
        <input
          type="tel"
          autoComplete="tel"
          enterKeyHint="go"
          value={phone}
          onChange={(e) => onPhoneChange(e.target.value)}
          onFocus={(e) => e.currentTarget.scrollIntoView({ block: 'center', behavior: 'smooth' })}
          placeholder="+91 98765 43210"
          className="w-full min-h-[48px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm font-mono focus:outline-none focus:border-drive"
        />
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
