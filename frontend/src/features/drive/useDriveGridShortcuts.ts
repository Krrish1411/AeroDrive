import { useEffect } from 'react';
import { useDriveStore } from '../../stores/useDriveStore';
import type { NodeDTO } from '../../lib/types';

interface UseDriveGridShortcutsOpts {
  menuState: { node: NodeDTO; x: number; y: number } | null;
  renameTarget: NodeDTO | null;
  moveTargets: string[] | null;
  setMenuState: (next: { node: NodeDTO; x: number; y: number } | null) => void;
  setRenameTarget: (next: NodeDTO | null) => void;
  setMoveTargets: (next: string[] | null) => void;
  setSelectedIds: (next: string[] | ((prev: string[]) => string[])) => void;
  onTrash: (ids: string[]) => void;
  onCopy: (ids: string[]) => void;
  onCut: (ids: string[]) => void;
  onPaste: () => void;
}

export function useDriveGridShortcuts({
  menuState,
  renameTarget,
  moveTargets,
  setMenuState,
  setRenameTarget,
  setMoveTargets,
  setSelectedIds,
  onTrash,
  onCopy,
  onCut,
  onPaste,
}: UseDriveGridShortcutsOpts): void {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      if (
        document.querySelector('[role="dialog"], [role="menu"], [role="listbox"]') ||
        menuState ||
        renameTarget ||
        moveTargets
      ) {
        return;
      }
      if (useDriveStore.getState().selectedIds.length > 0) {
        setSelectedIds([]);
      }
    };
    const onClose = (e: Event) => {
      if (e.defaultPrevented || document.querySelector('[role="dialog"]')) return;
      if (menuState) { e.preventDefault(); setMenuState(null); }
      else if (renameTarget) { e.preventDefault(); setRenameTarget(null); }
      else if (moveTargets) { e.preventDefault(); setMoveTargets(null); }
    };
    const onTrashEv = () => {
      if (document.querySelector('[role="dialog"], [role="menu"], [role="listbox"]') || menuState || renameTarget || moveTargets) return;
      const ids = useDriveStore.getState().selectedIds; if (ids.length > 0) onTrash(ids);
    };
    const onRenameEv = () => {
      if (document.querySelector('[role="dialog"], [role="menu"], [role="listbox"]') || menuState || renameTarget || moveTargets) return;
      const { selectedIds: ids, items: list } = useDriveStore.getState();
      const t = ids.length === 1 ? list.find((n) => n.id === ids[0]) : undefined;
      if (t) setRenameTarget(t);
    };
    const onCopyEv = () => {
      if (document.querySelector('[role="dialog"], [role="menu"], [role="listbox"]') || menuState || renameTarget || moveTargets) return;
      const ids = useDriveStore.getState().selectedIds; if (ids.length > 0) onCopy(ids);
    };
    const onCutEv = () => {
      if (document.querySelector('[role="dialog"], [role="menu"], [role="listbox"]') || menuState || renameTarget || moveTargets) return;
      const ids = useDriveStore.getState().selectedIds; if (ids.length > 0) onCut(ids);
    };
    const onPasteEv = () => {
      if (document.querySelector('[role="dialog"], [role="menu"], [role="listbox"]') || menuState || renameTarget || moveTargets) return;
      onPaste();
    };

    window.addEventListener('aerodrive:close-local-overlays', onClose);
    window.addEventListener('keydown', onKey);
    window.addEventListener('aerodrive:shortcut-trash', onTrashEv);
    window.addEventListener('aerodrive:shortcut-rename', onRenameEv);
    window.addEventListener('aerodrive:shortcut-copy', onCopyEv);
    window.addEventListener('aerodrive:shortcut-cut', onCutEv);
    window.addEventListener('aerodrive:shortcut-paste', onPasteEv);
    return () => {
      window.removeEventListener('aerodrive:close-local-overlays', onClose);
      window.removeEventListener('keydown', onKey);
      window.removeEventListener('aerodrive:shortcut-trash', onTrashEv);
      window.removeEventListener('aerodrive:shortcut-rename', onRenameEv);
      window.removeEventListener('aerodrive:shortcut-copy', onCopyEv);
      window.removeEventListener('aerodrive:shortcut-cut', onCutEv);
      window.removeEventListener('aerodrive:shortcut-paste', onPasteEv);
    };
  }, [menuState, renameTarget, moveTargets, setMenuState, setRenameTarget, setMoveTargets, setSelectedIds, onTrash, onCopy, onCut, onPaste]);
}
