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
        className={`group relative shrink-0 w-11 h-6 rounded-full p-0.5 transition-colors duration-150 ${
          checked ? onBg : 'bg-hover border border-[var(--border-strong)]'
        }`}
      >
        <span
          className={`block h-5 w-5 group-active:w-[22px] rounded-full bg-white shadow transition-[transform,width] duration-150 ease-[cubic-bezier(0.23,1,0.32,1)] ${
            checked ? 'translate-x-5 group-active:translate-x-[18px]' : 'translate-x-0'
          }`}
        />
      </button>
    </label>
  );
}
