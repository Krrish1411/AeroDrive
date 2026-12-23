import { Capacitor } from '@capacitor/core';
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

export function bindAndroidBackNavigation(opts: BackNavOptions = {}): () => void {
  if (!Capacitor.isNativePlatform()) {
    return () => undefined;
  }
  const cap = Capacitor as unknown as { Plugins?: { App?: CapAppPlugin } };
  const appPlugin = cap.Plugins?.App;
  if (!appPlugin?.addListener) {
    return () => undefined;
  }

  let lastBackAt = 0;
  let removed = false;
  let handle: { remove: () => Promise<void> } | null = null;

  void appPlugin
    .addListener('backButton', () => {
      if (opts.closeLocalModals?.()) return;

      const ui = useUiStore.getState();
      if (ui.playerNode) { ui.closePlayer(); return; }
      if (ui.uploadModalOpen) { ui.closeUploadModal(); return; }
      if (ui.channelModalOpen) { ui.setChannelModalOpen(false); return; }
      if (ui.vaultWizardOpen) { ui.setVaultWizardOpen(false); return; }
      if (ui.qrConfigOpen) { ui.setQrConfigOpen(false); return; }
      if (ui.noticeOpen) { ui.setNoticeOpen(false); return; }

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
      if (ui.activeView !== 'drive') {
        drive.setDrive('normal');
        ui.setActiveView('drive');
        void drive.fetchNodes();
        return;
      }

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
