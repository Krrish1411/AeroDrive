import type { CSSProperties } from 'react';

export interface FolderColorPreset {
  id: string;
  label: string;
  swatch: string;
  iconClass: string;
}

export const FOLDER_COLORS: FolderColorPreset[] = [
  { id: '', label: 'Default', swatch: 'bg-drive', iconClass: 'text-drive' },
  { id: 'cyan', label: 'Cyan', swatch: 'bg-cyan-500', iconClass: 'text-cyan-700 dark:text-cyan-400' },
  { id: 'emerald', label: 'Emerald', swatch: 'bg-emerald-500', iconClass: 'text-emerald-700 dark:text-emerald-400' },
  { id: 'violet', label: 'Violet', swatch: 'bg-violet-500', iconClass: 'text-violet-700 dark:text-violet-400' },
  { id: 'amber', label: 'Amber', swatch: 'bg-amber-500', iconClass: 'text-amber-700 dark:text-amber-400' },
  { id: 'rose', label: 'Rose', swatch: 'bg-rose-500', iconClass: 'text-rose-700 dark:text-rose-400' },
  { id: 'indigo', label: 'Indigo', swatch: 'bg-indigo-500', iconClass: 'text-indigo-700 dark:text-indigo-400' },
  { id: 'slate', label: 'Slate', swatch: 'bg-slate-500', iconClass: 'text-slate-600 dark:text-slate-400' },
  { id: 'teal', label: 'Teal', swatch: 'bg-teal-500', iconClass: 'text-teal-700 dark:text-teal-400' },
  { id: 'coral', label: 'Coral', swatch: 'bg-orange-500', iconClass: 'text-orange-700 dark:text-orange-400' },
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
