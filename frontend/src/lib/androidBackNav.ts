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

// LIFO overlay close-handler stack so a single Android Back press closes only the topmost overlay.
const overlayCloseStack: Array<() => boolean | void> = [];

export function registerOverlayCloseHandler(handler: () => boolean | void): () => void {
  overlayCloseStack.push(handler);
  return () => {
    const idx = overlayCloseStack.lastIndexOf(handler);
    if (idx >= 0) overlayCloseStack.splice(idx, 1);
  };
}

export function closeTopOverlay(): boolean {
  while (overlayCloseStack.length > 0) {
    const top = overlayCloseStack[overlayCloseStack.length - 1];
    const result = top();
    if (result !== false) return true;
    overlayCloseStack.pop();
  }
  return false;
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

  const appPlugin = (Capacitor as unknown as { Plugins?: { App?: CapAppPlugin; EngineBridge?: { exitApp?: () => void } } }).Plugins?.App;
  const engineBridge = (Capacitor as unknown as { Plugins?: { EngineBridge?: { exitApp?: () => void } } }).Plugins?.EngineBridge;

  let lastBackAt = 0;
  let lastDispatchAt = 0;
  let removed = false;
  let handle: { remove: () => Promise<void> } | null = null;

  const handleBack = () => {
    const dispatchNow = Date.now();
    if (dispatchNow - lastDispatchAt < 250) return;
    lastDispatchAt = dispatchNow;
    // Tier 1: Local overlays (LIFO stack first so only the topmost overlay closes), modals, and active viewer
    if (opts.closeLocalModals?.()) return;
    if (closeTopOverlay()) return;
    if (!window.dispatchEvent(new CustomEvent('aerodrive:close-local-overlays', { cancelable: true }))) return;

    const ui = useUiStore.getState();
    // Check global modals rendered above the media player before closing playerNode.
    if (ui.noticeOpen) { ui.setNoticeOpen(false); return; }
    if (ui.qrConfigOpen) { ui.setQrConfigOpen(false); return; }
    if (ui.vaultWizardOpen) { ui.setVaultWizardOpen(false); return; }
    if (ui.channelModalOpen) { ui.setChannelModalOpen(false); return; }
    if (ui.uploadModalOpen) { ui.closeUploadModal(); return; }
    if (ui.playerNode) {
      if (document.fullscreenElement) {
        void document.exitFullscreen?.();
        return;
      }
      ui.closePlayer();
      return;
    }

    const drive = useDriveStore.getState();
    // Tier 1.5: Clear active multi-selection before filters/navigation/exit
    if (drive.selectedIds.length > 0) {
      drive.clearSelection();
      return;
    }

    // Tier 2: Active filters, search, or subfolders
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
      } else if (prev === 'vault') {
        drive.setDrive('vault');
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
      if (engineBridge?.exitApp) engineBridge.exitApp();
      else appPlugin?.exitApp?.();
      return;
    }
    lastBackAt = now;
    ui.showToast('Press back again to exit');
  };

  window.addEventListener('aerodriveBackButton', handleBack);
  if (Capacitor.getPlatform() !== 'android' && appPlugin?.addListener) {
    void appPlugin
      .addListener('backButton', handleBack)
      .then((h) => {
        if (removed) void h.remove();
        else handle = h;
      })
      .catch(() => undefined);
  }

  return () => {
    removed = true;
    window.removeEventListener('aerodriveBackButton', handleBack);
    if (handle) {
      void handle.remove();
    }
    unsubViewTracker?.();
    unsubViewTracker = null;
    viewStack.length = 0;
    viewStack.push('drive');
  };
}
