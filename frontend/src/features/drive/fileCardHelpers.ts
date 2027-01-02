import { createElement } from 'react';
import { Capacitor } from '@capacitor/core';
import { Archive, File, FileText, Film, Folder, Image as ImageIcon, Music } from 'lucide-react';
import { folderIconColorClass, folderIconStyle } from '../../lib/folderColors';
import type { NodeDTO } from '../../lib/types';

export const loadedThumbUrls = new Set<string>();
export function clearLoadedThumbUrls(): void {
  loadedThumbUrls.clear();
}
export function markThumbLoaded(url: string): void {
  if (loadedThumbUrls.has(url)) return;
  if (loadedThumbUrls.size >= 300) {
    const oldest = loadedThumbUrls.values().next().value;
    if (oldest) loadedThumbUrls.delete(oldest);
  }
  loadedThumbUrls.add(url);
}

export const activeDraggedIds = new Set<string>();

if (typeof window !== 'undefined') {
  const g = globalThis as { __aeroFileCardListeners?: boolean };
  if (!g.__aeroFileCardListeners) {
    g.__aeroFileCardListeners = true;
    const onVaultLock = () => { loadedThumbUrls.clear(); };
    const clearDrag = () => { activeDraggedIds.clear(); };
    window.addEventListener('aerodrive:vault-locked', onVaultLock);
    window.addEventListener('dragend', clearDrag);
    window.addEventListener('drop', clearDrag);
    window.addEventListener('blur', clearDrag);
    import.meta.hot?.dispose(() => {
      window.removeEventListener('aerodrive:vault-locked', onVaultLock);
      window.removeEventListener('dragend', clearDrag);
      window.removeEventListener('drop', clearDrag);
      window.removeEventListener('blur', clearDrag);
      g.__aeroFileCardListeners = false;
    });
  }
}

export const isTouchDevice =
  Capacitor.isNativePlatform() ||
  (typeof window !== 'undefined' &&
    (window.matchMedia?.('(pointer: coarse)').matches || 'ontouchstart' in window));

export function NodeIcon({ node }: { node: NodeDTO }) {
  if (node.node_type === 'folder' || node.node_type === 'zip_folder') {
    return createElement(Folder, { className: `w-6 h-6 ${folderIconColorClass(node.color)}`, style: folderIconStyle(node.color) });
  }
  switch (node.category) {
    case 'photo': return createElement(ImageIcon, { className: 'w-6 h-6 text-drive' });
    case 'video': return createElement(Film, { className: 'w-6 h-6 text-drive' });
    case 'doc': return createElement(FileText, { className: 'w-6 h-6 text-ink-2' });
    case 'audio': return createElement(Music, { className: 'w-6 h-6 text-vault' });
    case 'archive': return createElement(Archive, { className: 'w-6 h-6 text-warn' });
    default: return createElement(File, { className: 'w-6 h-6 text-ink-2' });
  }
}
