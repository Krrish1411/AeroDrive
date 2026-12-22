import {
  Archive,
  Database,
  FileText,
  Film,
  HardDrive,
  Image as ImageIcon,
  Layers,
  Lock,
  LockOpen,
  Music,
  Plus,
  Settings,
  Trash2,
  Upload,
} from 'lucide-react';
import { formatBytes } from '../lib/api';
import { useDriveStore } from '../stores/useDriveStore';
import { useVaultStore } from '../stores/useVaultStore';
import { useUiStore } from '../stores/useUiStore';
import type { FileCategory } from '../lib/types';

interface SidebarProps {
  onTriggerUpload: () => void;
}

const CATEGORIES: { id: FileCategory | 'all'; label: string; icon: typeof ImageIcon }[] = [
  { id: 'all', label: 'All Files', icon: Layers },
  { id: 'photo', label: 'Photos', icon: ImageIcon },
  { id: 'video', label: 'Videos', icon: Film },
  { id: 'doc', label: 'Documents', icon: FileText },
  { id: 'audio', label: 'Audio', icon: Music },
  { id: 'archive', label: 'Archives', icon: Archive },
];

export function Sidebar({ onTriggerUpload }: SidebarProps) {
  const drive = useDriveStore((s) => s.drive);
  const category = useDriveStore((s) => s.category);
  const stats = useDriveStore((s) => s.stats);
  const setDrive = useDriveStore((s) => s.setDrive);
  const setCategory = useDriveStore((s) => s.setCategory);
  const fetchNodes = useDriveStore((s) => s.fetchNodes);
  const vaultUnlocked = useVaultStore((s) => s.unlocked);
  const activeView = useUiStore((s) => s.activeView);
  const setActiveView = useUiStore((s) => s.setActiveView);

  const switchDrive = (target: 'normal' | 'vault') => {
    setDrive(target);
    setActiveView(target === 'vault' ? 'vault' : 'drive');
    void fetchNodes();
  };

  const selectCategory = (cat: FileCategory | 'all') => {
    setCategory(cat);
    setActiveView(drive === 'vault' ? 'vault' : 'drive');
    void fetchNodes();
  };

  return (
    <aside className="hidden md:flex flex-col w-[240px] shrink-0 bg-surface border-r border-[var(--border-subtle)] p-4 gap-4">
      <div className="flex items-center justify-between px-1">
        <div className="flex items-center gap-2">
          <div className="w-7 h-7 rounded-lg bg-[var(--accent-drive-soft)] border border-[var(--accent-drive-border)] flex items-center justify-center">
            <HardDrive className="w-4 h-4 text-drive" />
          </div>
          <span className="font-semibold text-sm tracking-tight">AeroDrive</span>
        </div>
        <span className="text-[10px] font-mono px-1.5 py-0.5 rounded bg-elevated text-ink-2">
          v2.0
        </span>
      </div>

      <button
        type="button"
        onClick={onTriggerUpload}
        className="w-full min-h-[44px] rounded-xl bg-drive text-canvas font-semibold text-xs flex items-center justify-center gap-2 hover:opacity-95 active:scale-[0.98]"
      >
        <Plus className="w-4 h-4" />
        Upload File / Folder
      </button>

      <div className="space-y-1">
        <p className="px-2 text-[10px] font-semibold uppercase tracking-wider text-ink-muted">
          Drives
        </p>
        <button
          type="button"
          onClick={() => switchDrive('normal')}
          className={`w-full min-h-[40px] px-2.5 rounded-xl text-xs font-medium flex items-center gap-2.5 ${
            activeView === 'drive' && drive === 'normal'
              ? 'bg-[var(--accent-drive-soft)] text-drive border border-[var(--accent-drive-border)]'
              : 'text-ink-2 hover:bg-hover'
          }`}
        >
          <HardDrive className="w-4 h-4" />
          Normal Drive
        </button>
        <button
          type="button"
          onClick={() => switchDrive('vault')}
          className={`w-full min-h-[40px] px-2.5 rounded-xl text-xs font-medium flex items-center justify-between ${
            activeView === 'vault' || drive === 'vault'
              ? 'bg-[var(--accent-vault-soft)] text-vault border border-[var(--accent-vault-border)]'
              : 'text-ink-2 hover:bg-hover'
          }`}
        >
          <span className="flex items-center gap-2.5">
            {vaultUnlocked ? <LockOpen className="w-4 h-4" /> : <Lock className="w-4 h-4" />}
            Encrypted Vault
          </span>
          <span
            className={`text-[10px] font-mono px-1.5 py-0.5 rounded ${
              vaultUnlocked ? 'bg-[var(--accent-vault-soft)] text-vault' : 'bg-elevated text-ink-muted'
            }`}
          >
            {vaultUnlocked ? 'Open' : 'Lock'}
          </span>
        </button>
      </div>

      <div className="space-y-1">
        <p className="px-2 text-[10px] font-semibold uppercase tracking-wider text-ink-muted">
          Categories
        </p>
        {CATEGORIES.map(({ id, label, icon: Icon }) => (
          <button
            key={id}
            type="button"
            onClick={() => selectCategory(id)}
            className={`w-full min-h-[36px] px-2.5 rounded-lg text-xs flex items-center gap-2.5 ${
              category === id && (activeView === 'drive' || activeView === 'vault')
                ? 'bg-elevated text-ink font-medium'
                : 'text-ink-2 hover:bg-hover'
            }`}
          >
            <Icon className="w-3.5 h-3.5" />
            {label}
          </button>
        ))}
      </div>

      <div className="space-y-1">
        <p className="px-2 text-[10px] font-semibold uppercase tracking-wider text-ink-muted">
          System
        </p>
        <button
          type="button"
          onClick={() => setActiveView('transfers')}
          className={`w-full min-h-[36px] px-2.5 rounded-lg text-xs flex items-center gap-2.5 ${
            activeView === 'transfers' ? 'bg-elevated text-ink font-medium' : 'text-ink-2 hover:bg-hover'
          }`}
        >
          <Upload className="w-3.5 h-3.5" /> Transfers
        </button>
        <button
          type="button"
          onClick={() => setActiveView('trash')}
          className={`w-full min-h-[36px] px-2.5 rounded-lg text-xs flex items-center gap-2.5 ${
            activeView === 'trash' ? 'bg-elevated text-ink font-medium' : 'text-ink-2 hover:bg-hover'
          }`}
        >
          <Trash2 className="w-3.5 h-3.5" /> Trash &amp; Repack
        </button>
        <button
          type="button"
          onClick={() => useUiStore.getState().setChannelModalOpen(true)}
          className="w-full min-h-[36px] px-2.5 rounded-lg text-xs flex items-center gap-2.5 text-ink-2 hover:bg-hover"
        >
          <Database className="w-3.5 h-3.5" /> Switch Storage Channel
        </button>
        <button
          type="button"
          onClick={() => setActiveView('settings')}
          className={`w-full min-h-[36px] px-2.5 rounded-lg text-xs flex items-center gap-2.5 ${
            activeView === 'settings' ? 'bg-elevated text-ink font-medium' : 'text-ink-2 hover:bg-hover'
          }`}
        >
          <Settings className="w-3.5 h-3.5" /> Settings
        </button>
      </div>

      <div className="mt-auto rounded-xl bg-elevated border border-[var(--border-subtle)] p-3 space-y-1.5">
        <div className="flex items-center justify-between text-[11px]">
          <span className="text-ink-2">Cloud Storage</span>
          <span className="font-mono text-vault">Unlimited</span>
        </div>
        <p className="text-xs font-mono font-medium tabular-nums text-ink">
          {formatBytes(stats?.total_bytes ?? 0)} used
        </p>
        {(stats?.dedup_saved_bytes ?? 0) > 0 && (
          <p className="text-[10px] font-mono text-vault tabular-nums">
            Saved {formatBytes(stats!.dedup_saved_bytes)} via BLAKE3 dedup
          </p>
        )}
      </div>
    </aside>
  );
}
