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

  return (
    <div className="space-y-2">
      <div className={`grid gap-1.5 ${compact ? 'grid-cols-5' : 'grid-cols-10 sm:grid-cols-10'}`}>
        {FOLDER_COLORS.map((c) => {
          const active = value === c.id;
          return (
            <button
              key={c.id || 'default'}
              type="button"
              aria-label={c.label}
              title={c.label}
              onClick={() => onChange(c.id)}
              className={`w-6 h-6 rounded-full ${c.swatch} inline-flex items-center justify-center transition-transform duration-150 hover:scale-110 focus:outline-none focus-visible:ring-2 focus-visible:ring-ink ${
                active ? 'ring-2 ring-ink ring-offset-2 ring-offset-surface' : ''
              }`}
            >
              {active && <Check className="w-3 h-3 text-black/80 stroke-[3]" />}
            </button>
          );
        })}
      </div>
      {!compact && (
        <div className="flex items-center gap-1.5">
          <input
            type="text"
            value={hexDraft}
            onChange={(e) => setHexDraft(e.target.value)}
            onKeyDown={(e) => { if (e.key === 'Enter') { e.preventDefault(); applyHex(); } }}
            placeholder="#22d3ee (optional hex)"
            maxLength={7}
            className="flex-1 min-h-[30px] px-2.5 rounded-lg bg-elevated border border-[var(--border-subtle)] text-[11px] font-mono text-ink focus:outline-none focus:border-drive"
          />
          <button
            type="button"
            onClick={applyHex}
            disabled={!/^#[0-9a-fA-F]{6}$/.test(hexDraft.trim())}
            className="min-h-[30px] px-2.5 rounded-lg bg-elevated border border-[var(--border-subtle)] text-[11px] font-medium text-ink-2 hover:bg-hover disabled:opacity-40"
          >
            Apply
          </button>
        </div>
      )}
    </div>
  );
}
