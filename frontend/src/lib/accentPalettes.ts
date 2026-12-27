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
    light: { drive: '#0284c7', hover: '#0369a1', soft: 'rgba(2,132,199,0.10)', border: 'rgba(2,132,199,0.32)' },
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
    light: { drive: '#059669', hover: '#047857', soft: 'rgba(5,150,105,0.10)', border: 'rgba(5,150,105,0.32)' },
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
    light: { drive: '#e11d48', hover: '#be123c', soft: 'rgba(225,29,72,0.10)', border: 'rgba(225,29,72,0.32)' },
    'high-contrast': { drive: '#fda4af', hover: '#fecdd3', soft: 'rgba(251,113,133,0.24)', border: '#fda4af' },
  },
  {
    id: 'amber',
    label: 'Amber',
    swatch: '#fbbf24',
    dark: { drive: '#fbbf24', hover: '#fcd34d', soft: 'rgba(251,191,36,0.14)', border: 'rgba(251,191,36,0.38)' },
    light: { drive: '#d97706', hover: '#b45309', soft: 'rgba(217,119,6,0.10)', border: 'rgba(217,119,6,0.32)' },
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

export function resolveAccentPalette(accent: string, theme: ThemeMode): AccentTokens {
  const preset = ACCENT_PALETTES.find((p) => p.id === accent);
  if (preset) return preset[theme] ?? preset.dark;
  if (HEX_RE.test(accent)) {
    const clean = accent.toLowerCase();
    const drive = theme === 'light' ? darkenHex(clean, 14) : clean;
    return {
      drive,
      hover: darkenHex(drive, 12),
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
