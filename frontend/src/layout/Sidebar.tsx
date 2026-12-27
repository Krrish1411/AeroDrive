import {
  Archive,
  Database,
  FileText,
  FileUp,
  Film,
  FolderUp,
  HardDrive,
  Image as ImageIcon,
  Layers,
  Lock,
  LockOpen,
  Music,
  MoreHorizontal,
  Settings,
  Trash2,
  Upload,
} from 'lucide-react';
import { Badge } from '../components/ui/badge';
import { AnimatedCounter } from '../components/ui/AnimatedCounter';
import { formatBytes } from '../lib/api';
import { APP_VERSION } from '../lib/version';
import { useDriveStore } from '../stores/useDriveStore';
import { useVaultStore } from '../stores/useVaultStore';
import { useUiStore } from '../stores/useUiStore';
import type { FileCategory } from '../lib/types';

interface SidebarProps {
  onTriggerUpload: () => void;
  onTriggerFolderUpload?: () => void;
}

const CATEGORIES: { id: FileCategory | 'all'; label: string; icon: typeof ImageIcon }[] = [
  { id: 'all', label: 'All Files', icon: Layers },
  { id: 'photo', label: 'Photos', icon: ImageIcon },
  { id: 'video', label: 'Videos', icon: Film },
  { id: 'doc', label: 'Documents', icon: FileText },
  { id: 'audio', label: 'Audio', icon: Music },
  { id: 'archive', label: 'Archives', icon: Archive },
  { id: 'other', label: 'Others', icon: MoreHorizontal },
];

const DRIVE_ACTIVE_BAR =
  "aero-nav-active before:content-[''] before:absolute before:left-0 before:top-1.5 before:bottom-1.5 before:w-[3px] before:rounded-r-full before:bg-drive";
const VAULT_ACTIVE_BAR =
  "aero-nav-active before:content-[''] before:absolute before:left-0 before:top-1.5 before:bottom-1.5 before:w-[3px] before:rounded-r-full before:bg-vault";

export function Sidebar({ onTriggerUpload, onTriggerFolderUpload }: SidebarProps) {
  const drive = useDriveStore((s) => s.drive);
  const category = useDriveStore((s) => s.category);
  const stats = useDriveStore((s) => s.stats);
  const setDrive = useDriveStore((s) => s.setDrive);
  const setCategory = useDriveStore((s) => s.setCategory);
  const fetchNodes = useDriveStore((s) => s.fetchNodes);
  const vaultUnlocked = useVaultStore((s) => s.unlocked);
  const activeView = useUiStore((s) => s.activeView);
  const setActiveView = useUiStore((s) => s.setActiveView);
  const sidebarCollapsed = useUiStore((s) => s.sidebarCollapsed);
  const setTransferWidgetOpen = useUiStore((s) => s.setTransferWidgetOpen);

  const switchDrive = (target: 'normal' | 'vault') => {
    setDrive(target);
    setCategory('all');
    setActiveView(target === 'vault' ? 'vault' : 'drive');
    void fetchNodes();
  };

  const selectCategory = (cat: FileCategory | 'all') => {
    setCategory(category === cat ? 'all' : cat);
    setActiveView(drive === 'vault' ? 'vault' : 'drive');
    void fetchNodes();
  };

  const align = sidebarCollapsed ? 'w-10 h-10 justify-center px-0 mx-auto' : 'w-full px-2.5';
  const isNormalActive = activeView === 'drive' && drive === 'normal';
  const isVaultActive = activeView === 'vault' || drive === 'vault';

  return (
    <aside
      className={`hidden md:flex flex-col shrink-0 bg-surface border-r border-[var(--border-subtle)] gap-4 transition-[width] duration-200 ease-[cubic-bezier(0.23,1,0.32,1)] overflow-hidden ${
        sidebarCollapsed ? 'w-[68px] px-2 py-4 items-center' : 'w-[240px] p-4'
      }`}
    >
      <div className={`flex items-center ${sidebarCollapsed ? 'justify-center' : 'justify-between px-1'}`}>
        <div className="flex items-center gap-2" title="AeroDrive">
          <div className="w-7 h-7 rounded-lg bg-[var(--accent-drive-soft)] border border-[var(--accent-drive-border)] flex items-center justify-center shrink-0">
            <HardDrive className="w-4 h-4 text-drive" />
          </div>
          {!sidebarCollapsed && <span className="font-semibold text-sm tracking-tight">AeroDrive</span>}
        </div>
        {!sidebarCollapsed && (
          <span className="text-[10px] font-mono px-1.5 py-0.5 rounded bg-elevated text-ink-2">
            v{APP_VERSION}
          </span>
        )}
      </div>

      <div className={sidebarCollapsed ? 'flex flex-col gap-1.5 items-center' : 'grid grid-cols-2 gap-1.5 w-full'}>
        <button
          type="button"
          onClick={onTriggerUpload}
          title="Upload Files"
          className={`${
            sidebarCollapsed ? 'w-10 h-10 rounded-xl' : 'min-h-[40px] px-2 rounded-xl gap-1.5'
          } bg-drive text-canvas font-semibold text-[11px] flex items-center justify-center hover:opacity-95 active:scale-[0.96] transition-all duration-150`}
        >
          <FileUp className="w-3.5 h-3.5 shrink-0" />
          {!sidebarCollapsed && 'Upload Files'}
        </button>
        <button
          type="button"
          onClick={onTriggerFolderUpload ?? onTriggerUpload}
          title="Upload Folder"
          className={`${
            sidebarCollapsed ? 'w-10 h-10 rounded-xl' : 'min-h-[40px] px-2 rounded-xl gap-1.5'
          } bg-elevated border border-[var(--border-subtle)] text-ink font-medium text-[11px] flex items-center justify-center hover:bg-hover active:scale-[0.96] transition-all duration-150`}
        >
          <FolderUp className="w-3.5 h-3.5 shrink-0" />
          {!sidebarCollapsed && 'Upload Folder'}
        </button>
      </div>

      <div className="space-y-1 w-full">
        {!sidebarCollapsed && (
          <p className="px-2 text-[10px] font-semibold uppercase tracking-wider text-ink-muted">
            Drives
          </p>
        )}
        <button
          type="button"
          title="Normal Drive"
          onClick={() => switchDrive('normal')}
          className={`${align} min-h-[40px] rounded-xl text-xs font-medium flex items-center gap-2.5 relative transition-all duration-150 active:scale-[0.96] ${
            isNormalActive
              ? `${DRIVE_ACTIVE_BAR} bg-[var(--accent-drive-soft)] text-drive border border-[var(--accent-drive-border)]`
              : 'text-ink-2 hover:bg-hover'
          }`}
        >
          <HardDrive className="w-4 h-4 shrink-0" />
          {!sidebarCollapsed && 'Normal Drive'}
        </button>
        <button
          type="button"
          title="Encrypted Vault"
          onClick={() => switchDrive('vault')}
          className={`${align} min-h-[40px] rounded-xl text-xs font-medium flex items-center relative transition-all duration-150 active:scale-[0.96] ${
            sidebarCollapsed ? '' : 'justify-between'
          } ${
            isVaultActive
              ? `${VAULT_ACTIVE_BAR} bg-[var(--accent-vault-soft)] text-vault border border-[var(--accent-vault-border)]`
              : 'text-ink-2 hover:bg-hover'
          }`}
        >
          <span className="flex items-center gap-2 min-w-0">
            {vaultUnlocked ? <LockOpen className="w-4 h-4 shrink-0" /> : <Lock className="w-4 h-4 shrink-0" />}
            {!sidebarCollapsed && (
              <>
                <span className="truncate">Encrypted Vault</span>
                <Badge variant="outline" className="px-1.5 py-0 h-auto text-[9px] font-mono font-semibold uppercase tracking-wider bg-[var(--accent-vault-soft)] text-vault border-[var(--accent-vault-border)]">
                  Beta
                </Badge>
              </>
            )}
          </span>
          {!sidebarCollapsed && (
            <span
              className={`text-[10px] font-mono px-1.5 py-0.5 rounded ${
                vaultUnlocked ? 'bg-[var(--accent-vault-soft)] text-vault' : 'bg-elevated text-ink-muted'
              }`}
            >
              {vaultUnlocked ? 'Open' : 'Lock'}
            </span>
          )}
        </button>
      </div>

      <div className="space-y-1 w-full">
        {!sidebarCollapsed && (
          <p className="px-2 text-[10px] font-semibold uppercase tracking-wider text-ink-muted">
            Categories
          </p>
        )}
        {CATEGORIES.map(({ id, label, icon: Icon }) => {
          const active = category === id && (activeView === 'drive' || activeView === 'vault');
          return (
            <button
              key={id}
              type="button"
              title={label}
              onClick={() => selectCategory(id)}
              className={`${align} min-h-[36px] rounded-lg text-xs flex items-center gap-2.5 relative transition-all duration-150 active:scale-[0.96] ${
                active ? `${DRIVE_ACTIVE_BAR} bg-elevated text-ink font-medium` : 'text-ink-2 hover:bg-hover'
              }`}
            >
              <Icon className="w-3.5 h-3.5 shrink-0" />
              {!sidebarCollapsed && label}
            </button>
          );
        })}
      </div>

      <div className="space-y-1 w-full">
        {!sidebarCollapsed && (
          <p className="px-2 text-[10px] font-semibold uppercase tracking-wider text-ink-muted">
            System
          </p>
        )}
        <button
          type="button"
          title="Transfers"
          onClick={() => {
            setActiveView('transfers');
            setTransferWidgetOpen(false);
          }}
          className={`${align} min-h-[36px] rounded-lg text-xs flex items-center gap-2.5 relative transition-all duration-150 active:scale-[0.96] ${
            activeView === 'transfers' ? `${DRIVE_ACTIVE_BAR} bg-elevated text-ink font-medium` : 'text-ink-2 hover:bg-hover'
          }`}
        >
          <Upload className="w-3.5 h-3.5 shrink-0" />
          {!sidebarCollapsed && 'Transfers'}
        </button>
        <button
          type="button"
          title="Trash & Cleanup"
          onClick={() => setActiveView('trash')}
          className={`${align} min-h-[36px] rounded-lg text-xs flex items-center gap-2.5 relative transition-all duration-150 active:scale-[0.96] ${
            activeView === 'trash' ? `${DRIVE_ACTIVE_BAR} bg-elevated text-ink font-medium` : 'text-ink-2 hover:bg-hover'
          }`}
        >
          <Trash2 className="w-3.5 h-3.5 shrink-0" />
          {!sidebarCollapsed && 'Trash & Cleanup'}
        </button>
        <button
          type="button"
          title="Switch Storage Channel"
          onClick={() => useUiStore.getState().setChannelModalOpen(true)}
          className={`${align} min-h-[36px] rounded-lg text-xs flex items-center gap-2.5 relative transition-all duration-150 active:scale-[0.96] text-ink-2 hover:bg-hover`}
        >
          <Database className="w-3.5 h-3.5 shrink-0" />
          {!sidebarCollapsed && 'Switch Storage Channel'}
        </button>
        <button
          type="button"
          title="Settings"
          onClick={() => setActiveView('settings')}
          className={`${align} min-h-[36px] rounded-lg text-xs flex items-center gap-2.5 relative transition-all duration-150 active:scale-[0.96] ${
            activeView === 'settings' ? `${DRIVE_ACTIVE_BAR} bg-elevated text-ink font-medium` : 'text-ink-2 hover:bg-hover'
          }`}
        >
          <Settings className="w-3.5 h-3.5 shrink-0" />
          {!sidebarCollapsed && 'Settings'}
        </button>
      </div>

      {!sidebarCollapsed && (
        <div className="mt-auto rounded-xl bg-elevated border border-[var(--border-subtle)] p-3 space-y-1.5">
          <div className="flex items-center justify-between text-[11px]">
            <span className="text-ink-2">Cloud Storage</span>
            <span className="font-mono text-vault">Unlimited</span>
          </div>
          <p className="text-xs font-mono font-medium tabular-nums text-ink flex items-center justify-between gap-1">
            <span>
              {(stats?.total_bytes ?? 0) >= 1024 * 1024 * 1024 ? (
                <AnimatedCounter
                  value={(stats?.total_bytes ?? 0) / (1024 * 1024 * 1024)}
                  format={{ maximumFractionDigits: 2 }}
                  suffix=" GB used"
                />
              ) : (
                <AnimatedCounter
                  value={(stats?.total_bytes ?? 0) / (1024 * 1024)}
                  format={{ maximumFractionDigits: 1 }}
                  suffix=" MB used"
                />
              )}
            </span>
            <span className="text-[10px] text-ink-muted">
              <AnimatedCounter value={stats?.total_files ?? 0} suffix=" files" />
            </span>
          </p>
          {(stats?.dedup_saved_bytes ?? 0) > 0 && (
            <p className="text-[10px] font-mono text-vault tabular-nums">
              Saved {formatBytes(stats!.dedup_saved_bytes)} by skipping duplicates
            </p>
          )}
        </div>
      )}
    </aside>
  );
}
