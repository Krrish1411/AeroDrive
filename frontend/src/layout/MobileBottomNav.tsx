import { ArrowLeftRight, HardDrive, Lock, Settings } from 'lucide-react';
import { useDriveStore } from '../stores/useDriveStore';
import { useUiStore, type ActiveView } from '../stores/useUiStore';

const TABS: { id: ActiveView; label: string; icon: typeof HardDrive }[] = [
  { id: 'drive', label: 'Drive', icon: HardDrive },
  { id: 'vault', label: 'Vault', icon: Lock },
  { id: 'transfers', label: 'Transfers', icon: ArrowLeftRight },
  { id: 'settings', label: 'Settings', icon: Settings },
];

export function MobileBottomNav() {
  const activeView = useUiStore((s) => s.activeView);
  const setActiveView = useUiStore((s) => s.setActiveView);
  const setDrive = useDriveStore((s) => s.setDrive);
  const fetchNodes = useDriveStore((s) => s.fetchNodes);

  const onTap = (id: ActiveView) => {
    if (id === 'drive' || id === 'vault') {
      setDrive(id === 'vault' ? 'vault' : 'normal');
      void fetchNodes();
    }
    setActiveView(id);
  };

  return (
    <nav className="md:hidden fixed bottom-0 inset-x-0 z-30 bg-surface/95 border-t border-[var(--border-subtle)] grid grid-cols-4 pb-[env(safe-area-inset-bottom)]">
      {TABS.map(({ id, label, icon: Icon }) => {
        const active = activeView === id;
        const accent = id === 'vault' ? 'text-vault' : 'text-drive';
        return (
          <button
            key={id}
            type="button"
            onClick={() => onTap(id)}
            className={`min-h-[52px] flex flex-col items-center justify-center gap-0.5 text-[11px] font-medium ${
              active ? accent : 'text-ink-muted'
            }`}
          >
            <Icon className="w-5 h-5" />
            <span>{label}</span>
          </button>
        );
      })}
    </nav>
  );
}
