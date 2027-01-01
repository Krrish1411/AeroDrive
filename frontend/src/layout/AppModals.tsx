import { Suspense, lazy } from 'react';
import { SafTransfer } from '../lib/download';
import { skipUpdateVersion } from '../lib/bootChecks';
import { useDriveStore } from '../stores/useDriveStore';
import { useUiStore } from '../stores/useUiStore';
import { NewFolderModal } from '../features/drive/NewFolderModal';
import { UploadDecisionModal } from '../features/drive/UploadDecisionModal';
import { ConflictDiffModal } from '../features/sync/ConflictDiffModal';

const MediaPlayerModal = lazy(() => import('../features/player/MediaPlayerModal'));
const VaultSetupWizard = lazy(() => import('../features/vault/VaultSetupWizard'));
const QrConfigTransferModal = lazy(() => import('../features/settings/QrConfigTransferModal'));
const UpdateAvailableModal = lazy(() => import('../features/system/UpdateAvailableModal').then((m) => ({ default: m.UpdateAvailableModal })));
const AppNoticeModal = lazy(() => import('../features/system/AppNoticeModal').then((m) => ({ default: m.AppNoticeModal })));
const StorageChannelModal = lazy(() => import('../features/storage/StorageChannelModal').then((m) => ({ default: m.StorageChannelModal })));

interface AppModalsProps {
  newFolderOpen: boolean;
  onCloseNewFolder: () => void;
  onCreateFolder: (name: string, color?: string) => Promise<void>;
  onConfirmUpload: (mode: 'individual' | 'zip_folder') => Promise<void>;
}

export function AppModals({
  newFolderOpen,
  onCloseNewFolder,
  onCreateFolder,
  onConfirmUpload,
}: AppModalsProps) {
  const playerNode = useUiStore((s) => s.playerNode);
  const playerDrive = useUiStore((s) => s.playerDrive);
  const closePlayer = useUiStore((s) => s.closePlayer);
  const uploadModalOpen = useUiStore((s) => s.uploadModalOpen);
  const pendingFiles = useUiStore((s) => s.pendingFiles);
  const pendingUploadIsFolder = useUiStore((s) => s.pendingUploadIsFolder);
  const pendingLocalDir = useUiStore((s) => s.pendingLocalDir);
  const pendingLocalDirs = useUiStore((s) => s.pendingLocalDirs);
  const pendingLooseFiles = useUiStore((s) => s.pendingLooseFiles);
  const closeUploadModal = useUiStore((s) => s.closeUploadModal);
  const qrConfigOpen = useUiStore((s) => s.qrConfigOpen);
  const setQrConfigOpen = useUiStore((s) => s.setQrConfigOpen);
  const vaultWizardOpen = useUiStore((s) => s.vaultWizardOpen);
  const setVaultWizardOpen = useUiStore((s) => s.setVaultWizardOpen);
  const noticeOpen = useUiStore((s) => s.noticeOpen);
  const setNoticeOpen = useUiStore((s) => s.setNoticeOpen);
  const channelModalOpen = useUiStore((s) => s.channelModalOpen);
  const setChannelModalOpen = useUiStore((s) => s.setChannelModalOpen);
  const updateModalInfo = useUiStore((s) => s.updateModalInfo);
  const setUpdateModalInfo = useUiStore((s) => s.setUpdateModalInfo);
  const conflicts = useUiStore((s) => s.conflicts);
  const showToast = useUiStore((s) => s.showToast);

  const drive = useDriveStore((s) => s.drive);
  const fetchNodes = useDriveStore((s) => s.fetchNodes);
  const fetchStats = useDriveStore((s) => s.fetchStats);

  return (
    <>
      {uploadModalOpen && (
        <UploadDecisionModal
          files={pendingFiles}
          isFolder={pendingUploadIsFolder}
          localDir={pendingLocalDir}
          localDirs={pendingLocalDirs}
          looseFileCount={pendingLooseFiles.length}
          onCancel={() => {
            const dirs = pendingLocalDirs.length > 0 ? pendingLocalDirs : pendingLocalDir ? [pendingLocalDir] : [];
            for (const d of dirs) {
              if (d.path.startsWith('content://')) {
                void SafTransfer.releaseTreeUri({ treeUri: d.path }).catch(() => undefined);
              }
            }
            closeUploadModal();
          }}
          onConfirm={(m) => void onConfirmUpload(m)}
        />
      )}

      {conflicts[0] && <ConflictDiffModal key={conflicts[0].id} conflict={conflicts[0]} />}

      {newFolderOpen && (
        <NewFolderModal open onClose={onCloseNewFolder} onSubmit={onCreateFolder} />
      )}

      <Suspense fallback={null}>
        {playerNode && (
          <MediaPlayerModal node={playerNode} drive={playerDrive ?? drive} onClose={closePlayer} />
        )}
        {vaultWizardOpen && <VaultSetupWizard onClose={() => setVaultWizardOpen(false)} />}
        {qrConfigOpen && <QrConfigTransferModal onClose={() => setQrConfigOpen(false)} />}
        {noticeOpen && <AppNoticeModal open={noticeOpen} onClose={() => setNoticeOpen(false)} />}
        {channelModalOpen && (
          <StorageChannelModal
            open={channelModalOpen}
            onClose={() => setChannelModalOpen(false)}
            onConnected={(title) => {
              setChannelModalOpen(false);
              void Promise.all([fetchNodes(), fetchStats()]);
              showToast(`Connected: ${title}`);
            }}
          />
        )}
        {!noticeOpen && !channelModalOpen && updateModalInfo && (
          <UpdateAvailableModal
            open
            info={updateModalInfo}
            onClose={() => setUpdateModalInfo(null)}
            onSkipVersion={skipUpdateVersion}
          />
        )}
      </Suspense>
    </>
  );
}
