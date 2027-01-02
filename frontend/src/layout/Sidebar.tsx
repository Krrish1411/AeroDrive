import { useEffect, useState } from 'react';
import { Archive, FileText, FileUp, Film, FolderUp, HardDrive, Image as ImageIcon, Layers, Lock, LockOpen, MoreHorizontal, Music, Settings, Trash2, Upload } from 'lucide-react';
import { dropNodesToRoot, dropNodesToTrash, hasNodeDragType } from './sidebarDragDrop';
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
  const syncState = useUiStore((s) => s.syncState);
  const offline = useUiStore((s) => s.offline);
  const setTransferWidgetOpen = useUiStore((s) => s.setTransferWidgetOpen);
  const transfersPanelOpen = useUiStore((s) => s.transfersPanelOpen);
  const setTransfersPanelOpen = useUiStore((s) => s.setTransfersPanelOpen);
  const [dragTarget, setDragTarget] = useState<'normal' | 'vault' | 'trash' | null>(null);
  useEffect(() => {
    const clear = () => setDragTarget(null);
    window.addEventListener('dragend', clear);
    window.addEventListener('drop', clear);
    window.addEventListener('blur', clear);
    return () => { window.removeEventListener('dragend', clear); window.removeEventListener('drop', clear); window.removeEventListener('blur', clear); };
  }, []);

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

  const itemBase = sidebarCollapsed
    ? 'w-10 h-10 justify-center px-0 mx-auto rounded-xl'
    : 'w-full px-3 py-2 rounded-xl';
  const isNormalActive = activeView === 'drive' && drive === 'normal';
  const isVaultActive = activeView === 'vault' || drive === 'vault';
  const actualBytes = stats?.actual_bytes ?? Math.max(0, (stats?.total_bytes ?? 0) - (stats?.dedup_saved_bytes ?? 0));
  const totalFiles = stats?.total_files ?? 0;
  const usedLabel = `${formatBytes(actualBytes)} used`;
  const statusColor = offline ? 'bg-warn' : syncState === 'error' ? 'bg-danger' : 'bg-vault';
  const statusLabel = offline ? 'Offline' : syncState === 'pulling' ? 'Syncing' : syncState === 'error' ? 'Sync error' : 'Synced';

  return (
    <aside
      className={`hidden md:flex flex-col shrink-0 bg-surface border-r border-[var(--border-subtle)] overflow-hidden ${
        sidebarCollapsed ? 'w-[70px] px-2 py-4 items-center gap-4' : 'w-[248px] px-3.5 py-4 gap-4'
      }`}
    >
      {/* Brand header */}
      <div className={`flex items-center ${sidebarCollapsed ? 'justify-center' : 'justify-between px-1.5'}`}>
        <div className="flex items-center gap-2.5" title="AeroDrive">
          <div className="w-8 h-8 rounded-xl bg-[var(--accent-drive-soft)] border border-[var(--accent-drive-border)] flex items-center justify-center shrink-0">
            <HardDrive className="w-4 h-4 text-drive" />
          </div>
          {!sidebarCollapsed && (
            <div className="leading-tight">
              <span className="font-semibold text-sm tracking-tight text-ink block">AeroDrive</span>
              <span className="text-[10px] font-mono tabular-nums text-ink-muted">v{APP_VERSION}</span>
            </div>
          )}
        </div>
        {!sidebarCollapsed && (
          <span className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-full bg-elevated border border-[var(--border-subtle)] text-[10px] font-medium text-ink-2">
            <span className={`w-1.5 h-1.5 rounded-full ${statusColor}`} />
            {statusLabel}
          </span>
        )}
      </div>

      {/* Primary Upload Actions */}
      <div className={sidebarCollapsed ? 'flex flex-col gap-2 items-center' : 'space-y-1.5 w-full'}>
        <button
          type="button"
          onClick={onTriggerUpload}
          title="Upload Files"
          aria-label="Upload Files"
          className={`${
            sidebarCollapsed ? 'w-10 h-10 rounded-xl' : 'w-full min-h-[40px] px-3 rounded-xl gap-2'
          } bg-drive text-canvas font-semibold text-xs flex items-center justify-center shadow-sm hover:opacity-95 active:scale-[0.98] transition-colors duration-150`}
        >
          <FileUp className="w-4 h-4 shrink-0" />
          {!sidebarCollapsed && 'Upload Files'}
        </button>
        <button
          type="button"
          onClick={onTriggerFolderUpload ?? onTriggerUpload}
          title="Upload Folder"
          aria-label="Upload Folder"
          className={`${
            sidebarCollapsed ? 'w-10 h-10 rounded-xl' : 'w-full min-h-[34px] px-3 rounded-xl gap-2'
          } bg-elevated/80 border border-[var(--border-subtle)] text-ink-2 hover:text-ink hover:bg-hover font-medium text-[11px] flex items-center justify-center active:scale-[0.98] transition-colors duration-150`}
        >
          <FolderUp className="w-3.5 h-3.5 shrink-0" />
          {!sidebarCollapsed && 'Upload Folder'}
        </button>
      </div>

      {/* Scrollable Navigation Groups */}
      <nav aria-label="Main navigation" className="flex-1 min-h-0 overflow-y-auto no-scrollbar space-y-4 w-full">
        <div className="space-y-1">
          {!sidebarCollapsed && (
            <p className="px-3 pb-0.5 text-[10px] font-semibold uppercase tracking-[0.08em] text-ink-muted">
              Drive
            </p>
          )}
          <button
            type="button"
            title="Normal Drive"
            aria-label="Normal Drive"
            aria-current={isNormalActive ? 'page' : undefined}
            onClick={() => switchDrive('normal')}
            onDragOver={(e) => { if (!hasNodeDragType(e.dataTransfer)) return; e.preventDefault(); setDragTarget('normal'); }}
            onDragLeave={() => setDragTarget((t) => (t === 'normal' ? null : t))}
            onDrop={(e) => { e.preventDefault(); setDragTarget(null); void dropNodesToRoot(e.dataTransfer, 'normal'); }}
            className={`${itemBase} min-h-[38px] text-xs font-medium flex items-center gap-2.5 relative transition-colors duration-150 ${dragTarget === 'normal' ? 'ring-2 ring-drive bg-[var(--accent-drive-soft)] ' : ''}${isNormalActive ? 'bg-[var(--accent-drive-soft)] text-drive border border-[var(--accent-drive-border)] before:content-[""] before:absolute before:left-0 before:top-2 before:bottom-2 before:w-[3px] before:rounded-r-full before:bg-drive' : 'text-ink-2 border border-transparent hover:bg-hover hover:text-ink'}`}
          >
            <HardDrive className="w-4 h-4 shrink-0" />
            {!sidebarCollapsed && 'Normal Drive'}
          </button>
          <button
            type="button"
            title="Encrypted Vault"
            aria-label="Encrypted Vault"
            aria-current={isVaultActive ? 'page' : undefined}
            onClick={() => switchDrive('vault')}
            onDragOver={(e) => { if (!vaultUnlocked || !hasNodeDragType(e.dataTransfer)) return; e.preventDefault(); setDragTarget('vault'); }}
            onDragLeave={() => setDragTarget((t) => (t === 'vault' ? null : t))}
            onDrop={(e) => { e.preventDefault(); setDragTarget(null); if (!vaultUnlocked) { useUiStore.getState().showToast('Unlock Vault first to move items there.'); return; } void dropNodesToRoot(e.dataTransfer, 'vault'); }}
            className={`${itemBase} min-h-[38px] text-xs font-medium flex items-center relative transition-colors duration-150 ${
              sidebarCollapsed ? '' : 'justify-between'
            } ${dragTarget === 'vault' ? 'ring-2 ring-vault bg-[var(--accent-vault-soft)] ' : ''}${
              isVaultActive
                ? 'bg-[var(--accent-vault-soft)] text-vault border border-[var(--accent-vault-border)] before:content-[""] before:absolute before:left-0 before:top-2 before:bottom-2 before:w-[3px] before:rounded-r-full before:bg-vault'
                : 'text-ink-2 border border-transparent hover:bg-hover hover:text-ink'
            }`}
          >
            <span className="flex items-center gap-2.5 min-w-0">
              {vaultUnlocked ? <LockOpen className="w-4 h-4 shrink-0" /> : <Lock className="w-4 h-4 shrink-0" />}
              {!sidebarCollapsed && (
                <>
                  <span className="truncate">Vault</span>
                  <Badge variant="outline" className="px-1.5 py-0 h-auto text-[10px] font-mono font-semibold uppercase bg-[var(--accent-vault-soft)] text-vault border-[var(--accent-vault-border)]">
                    Beta
                  </Badge>
                </>
              )}
            </span>
            {!sidebarCollapsed && (
              <span className={`text-[10px] font-mono px-1.5 py-0.5 rounded-md ${vaultUnlocked ? 'bg-[var(--accent-vault-soft)] text-vault' : 'bg-elevated text-ink-muted'}`}>
                {vaultUnlocked ? 'Open' : 'Locked'}
              </span>
            )}
          </button>
        </div>

        <div className="space-y-0.5">
          {!sidebarCollapsed && (
            <p className="px-3 pb-0.5 text-[10px] font-semibold uppercase tracking-[0.08em] text-ink-muted">
              Browse
            </p>
          )}
          {CATEGORIES.map(({ id, label, icon: Icon }) => {
            const active = category === id && (activeView === 'drive' || activeView === 'vault');
            return (
              <button
                key={id}
                type="button"
                title={label}
                aria-label={label}
                aria-current={active ? 'page' : undefined}
                onClick={() => selectCategory(id)}
                className={`${itemBase} min-h-[34px] text-xs flex items-center gap-2.5 relative transition-colors duration-150 ${
                  active
                    ? 'bg-elevated text-ink font-medium before:content-[""] before:absolute before:left-0 before:top-2 before:bottom-2 before:w-[3px] before:rounded-r-full before:bg-drive'
                    : 'text-ink-2 hover:bg-hover hover:text-ink'
                }`}
              >
                <Icon className={`w-3.5 h-3.5 shrink-0 ${active ? 'text-drive' : ''}`} />
                {!sidebarCollapsed && label}
              </button>
            );
          })}
        </div>

        <div className="space-y-0.5">
          {!sidebarCollapsed && (
            <p className="px-3 pb-0.5 text-[10px] font-semibold uppercase tracking-[0.08em] text-ink-muted">
              Tools
            </p>
          )}
          <button
            type="button"
            title="Transfers"
            aria-label="Transfers"
            aria-pressed={transfersPanelOpen}
            onClick={() => {
              setTransfersPanelOpen(!transfersPanelOpen);
              setTransferWidgetOpen(false);
            }}
            className={`${itemBase} min-h-[34px] text-xs flex items-center gap-2.5 relative transition-colors duration-150 ${
              transfersPanelOpen
                ? 'bg-elevated text-ink font-medium before:content-[""] before:absolute before:left-0 before:top-2 before:bottom-2 before:w-[3px] before:rounded-r-full before:bg-drive'
                : 'text-ink-2 hover:bg-hover hover:text-ink'
            }`}
          >
            <Upload className={`w-3.5 h-3.5 shrink-0 ${transfersPanelOpen ? 'text-drive' : ''}`} />
            {!sidebarCollapsed && 'Transfers'}
          </button>
          <button
            type="button"
            title="Trash & Cleanup"
            aria-label="Trash & Cleanup"
            aria-current={activeView === 'trash' ? 'page' : undefined}
            onClick={() => setActiveView('trash')}
            onDragOver={(e) => { if (!hasNodeDragType(e.dataTransfer)) return; e.preventDefault(); setDragTarget('trash'); }}
            onDragLeave={() => setDragTarget((t) => (t === 'trash' ? null : t))}
            onDrop={(e) => { e.preventDefault(); setDragTarget(null); void dropNodesToTrash(e.dataTransfer); }}
            className={`${itemBase} min-h-[34px] text-xs flex items-center gap-2.5 relative transition-colors duration-150 ${dragTarget === 'trash' ? 'ring-2 ring-danger bg-[var(--status-danger-soft)] ' : ''}${activeView === 'trash' ? 'bg-elevated text-ink font-medium before:content-[""] before:absolute before:left-0 before:top-2 before:bottom-2 before:w-[3px] before:rounded-r-full before:bg-drive' : 'text-ink-2 hover:bg-hover hover:text-ink'}`}
          >
            <Trash2 className={`w-3.5 h-3.5 shrink-0 ${activeView === 'trash' ? 'text-drive' : ''}`} />
            {!sidebarCollapsed && 'Trash & Cleanup'}
          </button>
        </div>
      </nav>

      {/* Bottom Storage & Settings Card */}
      <div className={sidebarCollapsed ? 'pt-1' : 'pt-2 border-t border-[var(--border-subtle)] space-y-2.5'}>
        {!sidebarCollapsed && (
          <div className="rounded-2xl bg-elevated/70 border border-[var(--border-subtle)] p-3 space-y-2">
            <div className="flex items-center justify-between text-[11px]">
              <span className="font-medium text-ink-2">Storage</span>
              <span className="font-mono text-[10px] text-vault">Unlimited</span>
            </div>
            <div className="flex items-baseline justify-between text-[11px] font-mono tabular-nums">
              <span
                className="text-ink font-semibold"
                title={(stats?.dedup_saved_bytes ?? 0) > 0 ? `Saved ${formatBytes(stats!.dedup_saved_bytes)} via dedup` : undefined}
              >
                {usedLabel}
              </span>
              <span className="text-ink-muted"><AnimatedCounter value={totalFiles} />{'\u00A0'}files</span>
            </div>
            {(stats?.dedup_saved_bytes ?? 0) > 0 && (
              <p className="text-[10px] font-mono text-vault tabular-nums">
                Saved {formatBytes(stats!.dedup_saved_bytes)} via dedup
              </p>
            )}
          </div>
        )}
        <button
          type="button"
          title="Settings"
          aria-label="Settings"
          aria-current={activeView === 'settings' ? 'page' : undefined}
          onClick={() => setActiveView('settings')}
          className={`${itemBase} min-h-[36px] text-xs font-medium flex items-center gap-2.5 relative transition-colors duration-150 ${activeView === 'settings' ? 'bg-[var(--accent-drive-soft)] text-drive border border-[var(--accent-drive-border)]' : 'text-ink-2 border border-transparent hover:bg-hover hover:text-ink'}`}
        >
          <Settings className="w-4 h-4 shrink-0" />
          {!sidebarCollapsed && 'Settings'}
        </button>
      </div>
    </aside>
  );
}
