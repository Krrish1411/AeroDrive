export interface FolderColorPreset {
  id: string;
  label: string;
  swatch: string;
  iconClass: string;
}

export const FOLDER_COLORS: FolderColorPreset[] = [
  { id: '', label: 'Default', swatch: 'bg-drive', iconClass: 'text-drive' },
  { id: 'cyan', label: 'Cyan', swatch: 'bg-cyan-400', iconClass: 'text-cyan-400' },
  { id: 'blue', label: 'Blue', swatch: 'bg-blue-400', iconClass: 'text-blue-400' },
  { id: 'violet', label: 'Violet', swatch: 'bg-violet-400', iconClass: 'text-violet-400' },
  { id: 'emerald', label: 'Emerald', swatch: 'bg-emerald-400', iconClass: 'text-emerald-400' },
  { id: 'amber', label: 'Amber', swatch: 'bg-amber-400', iconClass: 'text-amber-400' },
  { id: 'rose', label: 'Rose', swatch: 'bg-rose-400', iconClass: 'text-rose-400' },
  { id: 'slate', label: 'Slate', swatch: 'bg-slate-400', iconClass: 'text-slate-400' },
];

export function folderIconColorClass(color?: string): string {
  const found = FOLDER_COLORS.find((c) => c.id === (color ?? ''));
  return found ? found.iconClass : 'text-drive';
}
