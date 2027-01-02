import { ArrowLeftRight, HardDrive, Lock, Settings, Trash2 } from 'lucide-react';
import { useDriveStore } from '../stores/useDriveStore';
import { useTransferStore } from '../stores/useTransferStore';
import { useUiStore, type ActiveView } from '../stores/useUiStore';

const TABS: { id: ActiveView; label: string; icon: typeof HardDrive }[] = [
  { id: 'drive', label: 'Drive', icon: HardDrive },
  { id: 'vault', label: 'Vault', icon: Lock },
  { id: 'trash', label: 'Trash', icon: Trash2 },
  { id: 'transfers', label: 'Transfers', icon: ArrowLeftRight },
  { id: 'settings', label: 'Settings', icon: Settings },
];

export function MobileBottomNav() {
  const activeView = useUiStore((s) => s.activeView);
  const setActiveView = useUiStore((s) => s.setActiveView);
  const setDrive = useDriveStore((s) => s.setDrive);
  const fetchNodes = useDriveStore((s) => s.fetchNodes);
  const activeTransfers = useTransferStore((s) => s.activeCount);

  const onTap = (id: ActiveView) => {
    if (id === 'drive' || id === 'vault') {
      setDrive(id === 'vault' ? 'vault' : 'normal');
      void fetchNodes();
    }
    setActiveView(id);
  };

  return (
    <nav className="md:hidden fixed bottom-0 inset-x-0 z-30 bg-surface/95 border-t border-[var(--border-subtle)] grid grid-cols-5 pl-[env(safe-area-inset-left,0px)] pr-[env(safe-area-inset-right,0px)] pb-[env(safe-area-inset-bottom,0px)]">
      {TABS.map(({ id, label, icon: Icon }) => {
        const active = activeView === id;
        const accent = id === 'vault' ? 'text-vault' : 'text-drive';
        return (
          <button
            key={id}
            type="button"
            aria-current={active ? 'page' : undefined}
            onClick={() => onTap(id)}
            className="relative min-h-[60px] py-1.5 flex flex-col items-center justify-center gap-0.5"
          >
            <div
              className={`relative w-14 h-8 rounded-full inline-flex items-center justify-center transition-colors duration-150 ${
                active
                  ? id === 'vault'
                    ? 'bg-[var(--accent-vault-soft)] text-vault'
                    : 'bg-[var(--accent-drive-soft)] text-drive'
                  : 'text-ink-muted'
              }`}
            >
              <Icon className="w-5 h-5" />
              {id === 'transfers' && activeTransfers > 0 && (
                <span className="absolute -top-0.5 right-1.5 min-w-[18px] h-[18px] px-1 rounded-full bg-drive text-canvas text-[11px] font-bold inline-flex items-center justify-center tabular-nums">
                  {activeTransfers}
                </span>
              )}
            </div>
            <span className={`text-[11px] leading-tight font-medium ${active ? accent : 'text-ink-muted'}`}>
              {label}
            </span>
          </button>
        );
      })}
    </nav>
  );
}
