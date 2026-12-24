import { Capacitor } from '@capacitor/core';
import { App as CapApp } from '@capacitor/app';
import { useDriveStore } from '../stores/useDriveStore';
import { useUiStore } from '../stores/useUiStore';

interface BackNavOptions {
  closeLocalModals?: () => boolean;
}

interface CapAppPlugin {
  addListener?: (
    event: 'backButton',
    cb: () => void
  ) => Promise<{ remove: () => Promise<void> }>;
  exitApp?: () => void;
}

// Track LIFO view navigation history (e.g. Home -> Settings -> Trash -> Settings -> Home).
const viewStack: string[] = ['drive'];
let unsubViewTracker: (() => void) | null = null;

export function bindAndroidBackNavigation(opts: BackNavOptions = {}): () => void {
  if (!Capacitor.isNativePlatform()) {
    return () => undefined;
  }

  if (!unsubViewTracker) {
    let prevView = useUiStore.getState().activeView;
    unsubViewTracker = useUiStore.subscribe((state) => {
      const next = state.activeView;
      if (next === prevView) return;
      prevView = next;
      if (next === 'drive') {
        viewStack.length = 0;
        viewStack.push('drive');
      } else if (viewStack[viewStack.length - 1] !== next) {
        viewStack.push(next);
      }
    });
  }

  const fallbackPlugin = (Capacitor as unknown as { Plugins?: { App?: CapAppPlugin } }).Plugins?.App;
  const appPlugin: CapAppPlugin = CapApp ?? fallbackPlugin ?? {};
  if (!appPlugin?.addListener) {
    return () => undefined;
  }

  let lastBackAt = 0;
  let removed = false;
  let handle: { remove: () => Promise<void> } | null = null;

  void appPlugin
    .addListener('backButton', () => {
      // Tier 1: Local overlays, modals, and active viewer
      if (opts.closeLocalModals?.()) return;

      const ui = useUiStore.getState();
      if (ui.playerNode) { ui.closePlayer(); return; }
      if (ui.uploadModalOpen) { ui.closeUploadModal(); return; }
      if (ui.channelModalOpen) { ui.setChannelModalOpen(false); return; }
      if (ui.vaultWizardOpen) { ui.setVaultWizardOpen(false); return; }
      if (ui.qrConfigOpen) { ui.setQrConfigOpen(false); return; }
      if (ui.noticeOpen) { ui.setNoticeOpen(false); return; }

      // Tier 2: Active filters, search, or subfolders
      const drive = useDriveStore.getState();
      if (drive.category !== 'all') {
        drive.setCategory('all');
        void drive.fetchNodes();
        return;
      }
      if (drive.searchQuery.trim() !== '') {
        drive.setSearchQuery('');
        void drive.fetchNodes();
        return;
      }
      if ((ui.activeView === 'drive' || ui.activeView === 'vault') && drive.breadcrumbs.length > 1) {
        drive.navigateBreadcrumb(drive.breadcrumbs.length - 2);
        void drive.fetchNodes();
        return;
      }

      // Tier 3: LIFO view history stack
      if (viewStack.length > 1) {
        viewStack.pop();
        const prev = viewStack[viewStack.length - 1] as typeof ui.activeView;
        if (prev === 'drive') {
          drive.setDrive('normal');
        }
        ui.setActiveView(prev);
        void drive.fetchNodes();
        return;
      }
      if (ui.activeView !== 'drive') {
        drive.setDrive('normal');
        ui.setActiveView('drive');
        void drive.fetchNodes();
        return;
      }

      // Tier 4: Exit only on root Home view
      const now = Date.now();
      if (now - lastBackAt < 2000) {
        appPlugin.exitApp?.();
        return;
      }
      lastBackAt = now;
      ui.showToast('Press back again to exit');
    })
    .then((h) => {
      if (removed) {
        void h.remove();
      } else {
        handle = h;
      }
    })
    .catch(() => undefined);

  return () => {
    removed = true;
    if (handle) {
      void handle.remove();
    }
  };
}
