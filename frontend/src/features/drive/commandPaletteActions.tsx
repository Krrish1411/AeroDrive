import type { ReactNode } from 'react';
import { FolderPlus, Grid3X3, HardDrive, Lock, Palette, RefreshCw, Settings, Trash2 } from 'lucide-react';
import type { DriveType, ThemeMode } from '../../lib/types';

export interface QuickActionItem {
  value: string;
  label: string;
  icon: ReactNode;
  onSelect: () => void;
}

const THEMES: ThemeMode[] = ['dark', 'light', 'high-contrast'];

export function buildQuickActions(opts: {
  drive: DriveType;
  vaultUnlocked: boolean;
  viewMode: 'grid' | 'list';
  theme: ThemeMode;
  onNewFolder: () => void;
  fetchNodes: () => Promise<void>;
  lockVault: () => void;
  switchDrive: (next: DriveType) => void;
  setViewMode: (mode: 'grid' | 'list') => void;
  setTheme: (theme: ThemeMode) => void;
  openView: (view: 'trash' | 'settings') => void;
}): QuickActionItem[] {
  const list: QuickActionItem[] = [
    { value: 'new-folder', label: 'New Folder', icon: <FolderPlus className="w-4 h-4 text-drive shrink-0" />, onSelect: opts.onNewFolder },
    { value: 'refresh-drive', label: 'Refresh Drive', icon: <RefreshCw className="w-4 h-4 text-drive shrink-0" />, onSelect: () => { void opts.fetchNodes(); } },
  ];
  if (opts.vaultUnlocked) {
    list.push({ value: 'lock-vault', label: 'Lock Vault', icon: <Lock className="w-4 h-4 text-vault shrink-0" />, onSelect: opts.lockVault });
  }
  const nextDrive: DriveType = opts.drive === 'normal' ? 'vault' : 'normal';
  list.push(
    {
      value: 'switch-drive',
      label: `Switch to ${opts.drive === 'normal' ? 'Encrypted Vault' : 'Normal Drive'}`,
      icon: opts.drive === 'normal' ? <Lock className="w-4 h-4 text-vault shrink-0" /> : <HardDrive className="w-4 h-4 text-drive shrink-0" />,
      onSelect: () => opts.switchDrive(nextDrive),
    },
    { value: 'toggle-view', label: 'Toggle Grid / List View', icon: <Grid3X3 className="w-4 h-4 shrink-0" />, onSelect: () => opts.setViewMode(opts.viewMode === 'grid' ? 'list' : 'grid') },
    {
      value: 'cycle-theme',
      label: `Cycle Theme (${opts.theme})`,
      icon: <Palette className="w-4 h-4 shrink-0" />,
      onSelect: () => opts.setTheme(THEMES[(THEMES.indexOf(opts.theme) + 1) % THEMES.length] ?? 'dark'),
    },
    { value: 'open-trash', label: 'Open Trash & Cleanup', icon: <Trash2 className="w-4 h-4 text-warn shrink-0" />, onSelect: () => opts.openView('trash') },
    { value: 'open-settings', label: 'Open Settings', icon: <Settings className="w-4 h-4 shrink-0" />, onSelect: () => opts.openView('settings') },
  );
  return list;
}
