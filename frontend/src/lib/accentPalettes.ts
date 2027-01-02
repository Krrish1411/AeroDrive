import type { AccentColor, ThemeMode } from './types';

export interface AccentTokens {
  drive: string;
  hover: string;
  soft: string;
  border: string;
}

export interface AccentPalette {
  id: AccentColor;
  label: string;
  swatch: string;
  dark: AccentTokens;
  light: AccentTokens;
  'high-contrast': AccentTokens;
}

export const ACCENT_PALETTES: AccentPalette[] = [
  {
    id: 'cyan',
    label: 'Cyan',
    swatch: '#38bdf8',
    dark: { drive: '#38bdf8', hover: '#7dd3fc', soft: 'rgba(56,189,248,0.14)', border: 'rgba(56,189,248,0.38)' },
    light: { drive: '#0369a1', hover: '#075985', soft: 'rgba(3,105,161,0.10)', border: 'rgba(3,105,161,0.32)' },
    'high-contrast': { drive: '#38bdf8', hover: '#7dd3fc', soft: 'rgba(56,189,248,0.22)', border: '#38bdf8' },
  },
  {
    id: 'indigo',
    label: 'Indigo',
    swatch: '#818cf8',
    dark: { drive: '#818cf8', hover: '#a5b4fc', soft: 'rgba(129,140,248,0.15)', border: 'rgba(129,140,248,0.40)' },
    light: { drive: '#4f46e5', hover: '#4338ca', soft: 'rgba(79,70,229,0.10)', border: 'rgba(79,70,229,0.32)' },
    'high-contrast': { drive: '#a5b4fc', hover: '#c7d2fe', soft: 'rgba(129,140,248,0.24)', border: '#a5b4fc' },
  },
  {
    id: 'emerald',
    label: 'Emerald',
    swatch: '#34d399',
    dark: { drive: '#34d399', hover: '#6ee7b7', soft: 'rgba(52,211,153,0.14)', border: 'rgba(52,211,153,0.38)' },
    light: { drive: '#046c4e', hover: '#03543f', soft: 'rgba(4,108,78,0.10)', border: 'rgba(4,108,78,0.32)' },
    'high-contrast': { drive: '#34d399', hover: '#6ee7b7', soft: 'rgba(52,211,153,0.22)', border: '#34d399' },
  },
  {
    id: 'violet',
    label: 'Violet',
    swatch: '#a78bfa',
    dark: { drive: '#a78bfa', hover: '#c4b5fd', soft: 'rgba(167,139,250,0.15)', border: 'rgba(167,139,250,0.40)' },
    light: { drive: '#7c3aed', hover: '#6d28d9', soft: 'rgba(124,58,237,0.10)', border: 'rgba(124,58,237,0.32)' },
    'high-contrast': { drive: '#c4b5fd', hover: '#ddd6fe', soft: 'rgba(167,139,250,0.24)', border: '#c4b5fd' },
  },
  {
    id: 'rose',
    label: 'Rose',
    swatch: '#fb7185',
    dark: { drive: '#fb7185', hover: '#fda4af', soft: 'rgba(251,113,133,0.14)', border: 'rgba(251,113,133,0.38)' },
    light: { drive: '#be123c', hover: '#9f1239', soft: 'rgba(190,18,60,0.10)', border: 'rgba(190,18,60,0.32)' },
    'high-contrast': { drive: '#fda4af', hover: '#fecdd3', soft: 'rgba(251,113,133,0.24)', border: '#fda4af' },
  },
  {
    id: 'amber',
    label: 'Amber',
    swatch: '#fbbf24',
    dark: { drive: '#fbbf24', hover: '#fcd34d', soft: 'rgba(251,191,36,0.14)', border: 'rgba(251,191,36,0.38)' },
    light: { drive: '#9a4407', hover: '#7c3605', soft: 'rgba(154,68,7,0.10)', border: 'rgba(154,68,7,0.32)' },
    'high-contrast': { drive: '#fcd34d', hover: '#fde68a', soft: 'rgba(251,191,36,0.24)', border: '#fcd34d' },
  },
];

const HEX_RE = /^#[0-9a-fA-F]{6}$/;

function hexToRgb(hex: string): [number, number, number] {
  const n = parseInt(hex.slice(1), 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

function hexToRgba(hex: string, alpha: number): string {
  const [r, g, b] = hexToRgb(hex);
  return `rgba(${r},${g},${b},${alpha})`;
}

function darkenHex(hex: string, pct: number): string {
  const [r, g, b] = hexToRgb(hex);
  const f = Math.max(0, 1 - pct / 100);
  const toHex = (v: number) => Math.round(v * f).toString(16).padStart(2, '0');
  return `#${toHex(r)}${toHex(g)}${toHex(b)}`;
}

function relativeLuminance(hex: string): number {
  const [r, g, b] = hexToRgb(hex).map((v) => {
    const s = v / 255;
    return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4);
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function contrastRatio(hexA: string, hexB: string): number {
  const l1 = relativeLuminance(hexA);
  const l2 = relativeLuminance(hexB);
  const hi = Math.max(l1, l2);
  const lo = Math.min(l1, l2);
  return (hi + 0.05) / (lo + 0.05);
}

function lightenHex(hex: string, pct: number): string {
  const [r, g, b] = hexToRgb(hex);
  const f = Math.min(1, Math.max(0, pct / 100));
  const toHex = (v: number) => Math.round(v + (255 - v) * f).toString(16).padStart(2, '0');
  return `#${toHex(r)}${toHex(g)}${toHex(b)}`;
}

function clampAccentContrast(hex: string, theme: ThemeMode): string {
  const bg = theme === 'light' ? '#f8fafc' : theme === 'high-contrast' ? '#000000' : '#0b1220';
  let candidate = hex;
  for (let i = 0; i < 12; i++) {
    if (contrastRatio(candidate, bg) >= 4.5) return candidate;
    candidate = theme === 'light' ? darkenHex(candidate, 14) : lightenHex(candidate, 16);
  }
  return candidate;
}

export function resolveAccentPalette(accent: string, theme: ThemeMode): AccentTokens {
  const preset = ACCENT_PALETTES.find((p) => p.id === accent);
  if (preset) return preset[theme] ?? preset.dark;
  if (HEX_RE.test(accent)) {
    const clean = accent.toLowerCase();
    const drive = clampAccentContrast(theme === 'light' ? darkenHex(clean, 28) : clean, theme);
    return {
      drive,
      hover: theme === 'light' ? darkenHex(drive, 12) : lightenHex(drive, 14),
      soft: hexToRgba(clean, theme === 'light' ? 0.12 : 0.15),
      border: hexToRgba(clean, 0.36),
    };
  }
  return ACCENT_PALETTES[0][theme] ?? ACCENT_PALETTES[0].dark;
}

export function applyAccentPalette(accent: AccentColor, theme: ThemeMode): void {
  if (typeof document === 'undefined') return;
  const preset = ACCENT_PALETTES.find((p) => p.id === accent);
  const tokens = resolveAccentPalette(accent, theme);
  const root = document.documentElement;
  root.setAttribute('data-accent', preset ? preset.id : HEX_RE.test(accent) ? 'custom' : 'cyan');
  root.style.setProperty('--accent-drive', tokens.drive);
  root.style.setProperty('--accent-drive-hover', tokens.hover);
  root.style.setProperty('--accent-drive-soft', tokens.soft);
  root.style.setProperty('--accent-drive-border', tokens.border);
}
