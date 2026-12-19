import { Suspense, lazy, useEffect, useRef } from 'react';
import { apiRequest } from './lib/api';
import { connectWebSocket, disconnectWebSocket } from './lib/ws';
import { bindVaultBlurAutoLock, useVaultStore } from './stores/useVaultStore';
import { useDriveStore } from './stores/useDriveStore';
import { useUiStore } from './stores/useUiStore';
import { Sidebar } from './layout/Sidebar';
import { TopCommandBar } from './layout/TopCommandBar';
import { MobileBottomNav } from './layout/MobileBottomNav';
import { VirtualFileGrid } from './features/drive/VirtualFileGrid';
import { UploadDecisionModal } from './features/drive/UploadDecisionModal';
import { TransferDrawer } from './features/transfers/TransferDrawer';
import { VaultTopBanner } from './features/vault/VaultTopBanner';
import { VaultUnlockGate } from './features/vault/VaultUnlockGate';
import { ConflictDiffModal } from './features/sync/ConflictDiffModal';

const MediaPlayerModal = lazy(() => import('./features/player/MediaPlayerModal'));
const SettingsView = lazy(() => import('./features/settings/SettingsView'));
const TrashAndRepackView = lazy(() => import('./features/trash/TrashAndRepackView'));
const VaultSetupWizard = lazy(() => import('./features/vault/VaultSetupWizard'));
const QrConfigTransferModal = lazy(() => import('./features/settings/QrConfigTransferModal'));

export default function App() {
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const activeView = useUiStore((s) => s.activeView);
  const playerNode = useUiStore((s) => s.playerNode);
  const closePlayer = useUiStore((s) => s.closePlayer);
  const uploadModalOpen = useUiStore((s) => s.uploadModalOpen);
  const pendingFiles = useUiStore((s) => s.pendingFiles);
  const openUploadModal = useUiStore((s) => s.openUploadModal);
  const closeUploadModal = useUiStore((s) => s.closeUploadModal);
  const qrConfigOpen = useUiStore((s) => s.qrConfigOpen);
  const setQrConfigOpen = useUiStore((s) => s.setQrConfigOpen);
  const vaultWizardOpen = useUiStore((s) => s.vaultWizardOpen);
  const setVaultWizardOpen = useUiStore((s) => s.setVaultWizardOpen);
  const conflicts = useUiStore((s) => s.conflicts);
  const toast = useUiStore((s) => s.toast);
  const showToast = useUiStore((s) => s.showToast);

  const drive = useDriveStore((s) => s.drive);
  const parentId = useDriveStore((s) => s.parentId);
  const fetchNodes = useDriveStore((s) => s.fetchNodes);
  const fetchStats = useDriveStore((s) => s.fetchStats);
  const vaultUnlocked = useVaultStore((s) => s.unlocked);
  const markFilePickerOpened = useVaultStore((s) => s.markFilePickerOpened);
  const markFilePickerClosed = useVaultStore((s) => s.markFilePickerClosed);

  useEffect(() => {
    const unbind = bindVaultBlurAutoLock();
    connectWebSocket();
    void fetchNodes();
    void fetchStats();
    return () => {
      unbind();
      disconnectWebSocket();
    };
  }, [fetchNodes, fetchStats]);

  const triggerUploadPicker = () => {
    markFilePickerOpened();
    window.addEventListener('focus', () => markFilePickerClosed(), { once: true });
    fileInputRef.current?.click();
  };

  const handleCreateFolder = async () => {
    const name = window.prompt('New folder name:');
    if (!name?.trim()) return;
    try {
      await apiRequest('/api/v1/nodes/folder', {
        method: 'POST',
        body: JSON.stringify({ drive, parent_id: parentId, name: name.trim() }),
      });
      await fetchNodes();
      showToast(`Created "${name.trim()}"`);
    } catch (err) {
      showToast(err instanceof Error ? err.message : 'Unable to create folder');
    }
  };

  const handleConfirmUpload = (mode: 'individual' | 'zip_folder') => {
    closeUploadModal();
    showToast(`Queued ${pendingFiles.length} file(s) (${mode}).`);
  };

  const showVaultGate = activeView === 'vault' && !vaultUnlocked;

  return (
    <div className="h-screen w-screen overflow-hidden flex bg-canvas text-ink">
      <input
        ref={fileInputRef}
        type="file"
        multiple
        className="hidden"
        onChange={(e) => {
          markFilePickerClosed();
          const list = Array.from(e.target.files ?? []);
          if (list.length > 0) openUploadModal(list);
          e.target.value = '';
        }}
      />

      <Sidebar onTriggerUpload={triggerUploadPicker} />

      <main className="flex-1 flex flex-col min-w-0 min-h-0">
        <TopCommandBar onCreateFolder={() => void handleCreateFolder()} />
        {activeView === 'vault' && <VaultTopBanner />}

        <Suspense
          fallback={
            <div className="flex-1 flex items-center justify-center text-xs text-ink-muted">
              Loading view...
            </div>
          }
        >
          {activeView === 'settings' ? (
            <SettingsView />
          ) : activeView === 'trash' ? (
            <TrashAndRepackView />
          ) : activeView === 'transfers' ? (
            <TransferDrawer compact />
          ) : showVaultGate ? (
            <VaultUnlockGate />
          ) : (
            <VirtualFileGrid />
          )}
        </Suspense>
      </main>

      <TransferDrawer />
      <MobileBottomNav />

      {uploadModalOpen && (
        <UploadDecisionModal
          files={pendingFiles}
          onCancel={closeUploadModal}
          onConfirm={handleConfirmUpload}
        />
      )}

      {conflicts[0] && <ConflictDiffModal conflict={conflicts[0]} />}

      <Suspense fallback={null}>
        {playerNode && (
          <MediaPlayerModal node={playerNode} drive={drive} onClose={closePlayer} />
        )}
        {vaultWizardOpen && <VaultSetupWizard onClose={() => setVaultWizardOpen(false)} />}
        {qrConfigOpen && <QrConfigTransferModal onClose={() => setQrConfigOpen(false)} />}
      </Suspense>

      {toast && (
        <div className="fixed bottom-16 md:bottom-5 left-1/2 -translate-x-1/2 z-50 px-4 py-2 rounded-full bg-elevated border border-[var(--border-strong)] text-xs font-medium text-ink shadow-xl aero-enter">
          {toast}
        </div>
      )}
    </div>
  );
}
