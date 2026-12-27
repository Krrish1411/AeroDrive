import { useEffect } from 'react';
import { isDesktopPlatform } from '../lib/platform';
import { useDriveStore } from '../stores/useDriveStore';
import { useUiStore } from '../stores/useUiStore';

interface DesktopShortcutHandlers {
  onUpload: () => void;
  onNewFolder: () => void;
}

export function useDesktopShortcuts({ onUpload, onNewFolder }: DesktopShortcutHandlers) {
  useEffect(() => {
    if (!isDesktopPlatform()) return;

    const onKeyDown = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null;
      const inField =
        target &&
        (target.tagName === 'INPUT' ||
          target.tagName === 'TEXTAREA' ||
          target.tagName === 'SELECT' ||
          target.isContentEditable);

      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'u') {
        e.preventDefault();
        onUpload();
        return;
      }
      if ((e.metaKey || e.ctrlKey) && e.shiftKey && e.key.toLowerCase() === 'n') {
        e.preventDefault();
        onNewFolder();
        return;
      }
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'a') {
        const ui = useUiStore.getState();
        if (!inField && !document.querySelector('[role="dialog"][aria-modal="true"]') && (ui.activeView === 'drive' || ui.activeView === 'vault')) {
          e.preventDefault();
          const drive = useDriveStore.getState();
          drive.setSelectedIds(drive.items.map((n) => n.id));
          return;
        }
      }
      if ((e.metaKey || e.ctrlKey) && !inField && !document.querySelector('[role="dialog"][aria-modal="true"]')) {
        const ui = useUiStore.getState();
        const drive = useDriveStore.getState();
        if (ui.activeView === 'drive' || ui.activeView === 'vault') {
          const key = e.key.toLowerCase();
          if (key === 'c' && drive.selectedIds.length > 0) {
            e.preventDefault();
            window.dispatchEvent(new CustomEvent('aerodrive:shortcut-copy'));
            return;
          }
          if (key === 'x' && drive.selectedIds.length > 0) {
            e.preventDefault();
            window.dispatchEvent(new CustomEvent('aerodrive:shortcut-cut'));
            return;
          }
          if (key === 'v') {
            e.preventDefault();
            window.dispatchEvent(new CustomEvent('aerodrive:shortcut-paste'));
            return;
          }
        }
      }
      if (inField || e.metaKey || e.ctrlKey || e.altKey) return;
      if (document.querySelector('[role="dialog"][aria-modal="true"]')) return;

      const drive = useDriveStore.getState();
      const ui = useUiStore.getState();

      switch (e.key.toLowerCase()) {
        case 'delete':
          if (drive.selectedIds.length > 0) window.dispatchEvent(new CustomEvent('aerodrive:shortcut-trash'));
          break;
        case 'f2':
          if (drive.selectedIds.length === 1) window.dispatchEvent(new CustomEvent('aerodrive:shortcut-rename'));
          break;
        case '1':
          drive.setDrive('normal');
          ui.setActiveView('drive');
          void drive.fetchNodes();
          break;
        case '2':
          drive.setDrive('vault');
          ui.setActiveView('vault');
          void drive.fetchNodes();
          break;
        case 'g':
          drive.setViewMode('grid');
          break;
        case 'l':
          drive.setViewMode('list');
          break;
        case 'r':
          void drive.fetchNodes();
          break;
        default:
          break;
      }
    };

    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [onUpload, onNewFolder]);
}
