import { useEffect } from 'react';
import { isDesktopPlatform } from '../lib/platform';
import { useDriveStore } from '../stores/useDriveStore';
import { useUiStore } from '../stores/useUiStore';

interface DesktopShortcutHandlers {
  onUpload: () => void;
  onNewFolder: () => void;
}

const DEFAULT_BINDINGS: Record<string, string> = {
  upload: 'Ctrl+U',
  new_folder: 'Ctrl+Shift+N',
  normal_drive: '1',
  vault_drive: '2',
  grid_view: 'G',
  list_view: 'L',
  refresh: 'R',
};

function matchesCombo(e: KeyboardEvent, combo: string): boolean {
  const parts = combo.split('+').map((p) => p.trim().toLowerCase());
  const rawKeyPart = parts[parts.length - 1];
  const keyPart = rawKeyPart === 'space' ? ' ' : rawKeyPart;
  const wantCtrl = parts.includes('ctrl') || parts.includes('cmd');
  const wantShift = parts.includes('shift');
  const wantAlt = parts.includes('alt');
  if (Boolean(e.ctrlKey || e.metaKey) !== wantCtrl) return false;
  if (e.shiftKey !== wantShift) return false;
  if (e.altKey !== wantAlt) return false;
  return e.key.toLowerCase() === keyPart;
}

export function useDesktopShortcuts({ onUpload, onNewFolder }: DesktopShortcutHandlers) {
  useEffect(() => {
    if (!isDesktopPlatform()) return;

    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || e.keyCode === 229) return;
      const target = e.target as HTMLElement | null;
      const inField =
        target &&
        (target.tagName === 'INPUT' ||
          target.tagName === 'TEXTAREA' ||
          target.tagName === 'SELECT' ||
          target.isContentEditable);
      const overlayOpen = Boolean(document.querySelector('[role="dialog"], [role="menu"], [role="listbox"]'));
      const ui = useUiStore.getState();
      const drive = useDriveStore.getState();
      const bindings = { ...DEFAULT_BINDINGS, ...ui.customShortcuts };

      if (!inField && !overlayOpen && matchesCombo(e, bindings.upload)) {
        e.preventDefault();
        onUpload();
        return;
      }
      if (!inField && !overlayOpen && matchesCombo(e, bindings.new_folder)) {
        e.preventDefault();
        onNewFolder();
        return;
      }
      if ((e.metaKey || e.ctrlKey) && !e.shiftKey && !e.altKey && !inField && !overlayOpen && (ui.activeView === 'drive' || ui.activeView === 'vault')) {
        const key = e.key.toLowerCase();
        if (key === 'a') { e.preventDefault(); drive.selectAllLoaded(); return; }
        if (key === 'c' && drive.selectedIds.length > 0 && !window.getSelection()?.toString()) { e.preventDefault(); window.dispatchEvent(new CustomEvent('aerodrive:shortcut-copy')); return; }
        if (key === 'x' && drive.selectedIds.length > 0 && !window.getSelection()?.toString()) { e.preventDefault(); window.dispatchEvent(new CustomEvent('aerodrive:shortcut-cut')); return; }
        if (key === 'v') {
          if (drive.clipboard && drive.clipboard.ids.length > 0) e.preventDefault();
          window.dispatchEvent(new CustomEvent('aerodrive:shortcut-paste'));
          return;
        }
      }
      if (inField || overlayOpen) return;

      const noMods = !e.shiftKey && !e.altKey && !e.ctrlKey && !e.metaKey;
      if (noMods && (ui.activeView === 'drive' || ui.activeView === 'vault') && e.key === 'Delete' && drive.selectedIds.length > 0) { e.preventDefault(); window.dispatchEvent(new CustomEvent('aerodrive:shortcut-trash')); return; }
      if (noMods && (ui.activeView === 'drive' || ui.activeView === 'vault') && e.key === 'F2' && drive.selectedIds.length === 1) { e.preventDefault(); window.dispatchEvent(new CustomEvent('aerodrive:shortcut-rename')); return; }
      if (matchesCombo(e, bindings.normal_drive)) { drive.setDrive('normal'); drive.setCategory('all'); ui.setActiveView('drive'); void drive.fetchNodes(); return; }
      if (matchesCombo(e, bindings.vault_drive)) { drive.setDrive('vault'); drive.setCategory('all'); ui.setActiveView('vault'); void drive.fetchNodes(); return; }
      if ((ui.activeView === 'drive' || ui.activeView === 'vault') && matchesCombo(e, bindings.grid_view)) { drive.setViewMode('grid'); return; }
      if ((ui.activeView === 'drive' || ui.activeView === 'vault') && matchesCombo(e, bindings.list_view)) { drive.setViewMode('list'); return; }
      if ((ui.activeView === 'drive' || ui.activeView === 'vault') && matchesCombo(e, bindings.refresh)) { void drive.fetchNodes(); }
    };

    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [onUpload, onNewFolder]);
}
