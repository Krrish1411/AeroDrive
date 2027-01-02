import { useState } from 'react';
import { Check } from 'lucide-react';
import { FOLDER_COLORS } from '../../lib/folderColors';

interface FolderColorPickerProps {
  value: string;
  onChange: (color: string) => void;
  compact?: boolean;
}

export function FolderColorPicker({ value, onChange, compact }: FolderColorPickerProps) {
  const [hexDraft, setHexDraft] = useState(value.startsWith('#') ? value : '');

  const applyHex = () => {
    const clean = hexDraft.trim();
    if (/^#[0-9a-fA-F]{6}$/.test(clean)) {
      onChange(clean);
    }
  };

  const validHex = /^#[0-9a-fA-F]{6}$/.test(hexDraft.trim())
    ? hexDraft.trim()
    : /^#[0-9a-fA-F]{6}$/.test(value)
      ? value
      : '#22d3ee';

  return (
    <div className="space-y-2" onClick={(e) => e.stopPropagation()} onKeyDown={(e) => e.stopPropagation()}>
      <div className={`grid gap-1.5 ${compact ? 'grid-cols-5' : 'grid-cols-5 sm:grid-cols-10'}`}>
        {FOLDER_COLORS.map((c) => {
          const active = value === c.id;
          return (
            <button
              key={c.id || 'default'}
              type="button"
              aria-label={c.label}
              aria-pressed={active}
              title={c.label}
              onClick={() => onChange(c.id)}
              className="min-h-[44px] min-w-[44px] md:min-h-0 md:min-w-0 inline-flex items-center justify-center rounded-full focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ink"
            >
              <span className={`w-6 h-6 rounded-full ${c.swatch} inline-flex items-center justify-center transition-transform duration-150 hover:scale-110 ${
                active ? 'ring-2 ring-ink ring-offset-2 ring-offset-surface' : ''
              }`}>
                {active && <Check className={`w-3 h-3 stroke-[3] ${['indigo', 'violet', 'rose', 'blue', 'purple', 'red', 'slate'].includes(c.id) ? 'text-white' : 'text-black/85'}`} />}
              </span>
            </button>
          );
        })}
      </div>
      <div className="flex items-center gap-1.5">
        <input
          type="color"
          aria-label="Custom folder color"
          value={validHex}
          onChange={(e) => setHexDraft(e.target.value)}
          className="w-6 h-6 shrink-0 rounded cursor-pointer border border-[var(--border-subtle)] bg-transparent p-0"
        />
        <input
          type="text"
          aria-label="Custom folder hex color"
          value={hexDraft}
          onChange={(e) => setHexDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing || e.keyCode === 229) return;
            if (e.key === 'Enter') {
              e.preventDefault();
              applyHex();
            }
          }}
          placeholder="#22d3ee"
          maxLength={7}
          className={`${compact ? 'w-20' : 'flex-1 min-w-0'} min-h-[44px] md:min-h-[28px] px-2 rounded-lg bg-elevated border border-[var(--border-subtle)] text-[11px] font-mono text-ink focus:border-drive focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-drive`}
        />
        <button
          type="button"
          onClick={applyHex}
          disabled={!/^#[0-9a-fA-F]{6}$/.test(hexDraft.trim())}
          className="min-h-[44px] md:min-h-[28px] px-2.5 rounded-lg bg-elevated border border-[var(--border-subtle)] text-[11px] font-medium text-ink-2 hover:bg-hover disabled:opacity-40 shrink-0"
        >
          Apply
        </button>
      </div>
    </div>
  );
}
