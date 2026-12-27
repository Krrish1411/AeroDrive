import type { CSSProperties } from 'react';

export interface FolderColorPreset {
  id: string;
  label: string;
  swatch: string;
  iconClass: string;
}

export const FOLDER_COLORS: FolderColorPreset[] = [
  { id: '', label: 'Default', swatch: 'bg-drive', iconClass: 'text-drive' },
  { id: 'cyan', label: 'Cyan', swatch: 'bg-cyan-400', iconClass: 'text-cyan-400' },
  { id: 'emerald', label: 'Emerald', swatch: 'bg-emerald-400', iconClass: 'text-emerald-400' },
  { id: 'violet', label: 'Violet', swatch: 'bg-violet-400', iconClass: 'text-violet-400' },
  { id: 'amber', label: 'Amber', swatch: 'bg-amber-400', iconClass: 'text-amber-400' },
  { id: 'rose', label: 'Rose', swatch: 'bg-rose-400', iconClass: 'text-rose-400' },
  { id: 'indigo', label: 'Indigo', swatch: 'bg-indigo-400', iconClass: 'text-indigo-400' },
  { id: 'slate', label: 'Slate', swatch: 'bg-slate-400', iconClass: 'text-slate-400' },
  { id: 'teal', label: 'Teal', swatch: 'bg-teal-400', iconClass: 'text-teal-400' },
  { id: 'coral', label: 'Coral', swatch: 'bg-orange-400', iconClass: 'text-orange-400' },
];

const HEX_COLOR_RE = /^#[0-9a-fA-F]{6}$/;

export function folderIconColorClass(color?: string): string {
  if (color && HEX_COLOR_RE.test(color)) return '';
  const found = FOLDER_COLORS.find((c) => c.id === (color ?? ''));
  return found ? found.iconClass : 'text-drive';
}

export function folderIconStyle(color?: string): CSSProperties | undefined {
  return color && HEX_COLOR_RE.test(color) ? { color } : undefined;
}
