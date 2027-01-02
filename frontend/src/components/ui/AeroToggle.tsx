interface AeroToggleProps {
  checked: boolean;
  onChange: (checked: boolean) => void;
  label: string;
  description?: string;
  variant?: 'drive' | 'vault';
}

export function AeroToggle({
  checked,
  onChange,
  label,
  description,
  variant = 'drive',
}: AeroToggleProps) {
  const onBg = variant === 'vault' ? 'bg-vault' : 'bg-drive';

  return (
    <label className="flex items-center justify-between gap-3 cursor-pointer select-none py-1">
      <div className="min-w-0">
        <span className="block text-xs font-medium text-ink">{label}</span>
        {description && (
          <span className="block text-[11px] text-ink-2 leading-snug mt-0.5">{description}</span>
        )}
      </div>
      <button
        type="button"
        role="switch"
        aria-checked={checked}
        onClick={() => onChange(!checked)}
        className="group relative shrink-0 min-h-[44px] min-w-[44px] inline-flex items-center justify-center rounded-full"
      >
        <span
          className={`inline-flex items-center w-11 h-6 rounded-full p-0.5 transition-colors duration-150 ${
            checked ? onBg : 'bg-hover border border-[var(--border-strong)]'
          }`}
        >
          <span
            className={`block h-5 w-5 rounded-full bg-white shadow transition-transform duration-150 motion-reduce:transition-none ease-[cubic-bezier(0.23,1,0.32,1)] group-active:scale-x-110 ${
              checked ? 'translate-x-5 origin-right' : 'translate-x-0 origin-left'
            }`}
          />
        </span>
      </button>
    </label>
  );
}
