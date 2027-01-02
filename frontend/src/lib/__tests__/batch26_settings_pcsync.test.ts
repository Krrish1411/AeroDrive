import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

const src = (rel: string) => readFileSync(resolve(process.cwd(), 'src', rel), 'utf8');

describe('Batch 26 frontend settings & PC Sync UI', () => {
  it('M-H31 & M2-H38: Logout and Cache Reset expose force_discard action on 409 SYNC_FLUSH_FAILED', () => {
    const eng = src('features/settings/SettingsEngineAndSecurity.tsx');
    expect(eng).toContain('force_discard: true');
    expect(eng).toContain('setSyncFlushBlocked(true)');
    expect(eng).toContain('Force Logout (Discard Unsynced)');

    const rst = src('features/settings/LocalCacheResetSection.tsx');
    expect(rst).toContain('force_discard: true');
    expect(rst).toContain('setSyncFlushBlocked(true)');
    expect(rst).toContain('Force Reset (Discard Unsynced)');
  });

  it('M2-H26: QrConfigTransferModal, VaultSetupWizard, and ConflictDiffModal track and clear closeTimerRef', () => {
    for (const rel of [
      'features/settings/QrConfigTransferModal.tsx',
      'features/vault/VaultSetupWizard.tsx',
      'features/sync/ConflictDiffModal.tsx',
    ]) {
      const code = src(rel);
      expect(code, rel).toContain('closeTimerRef');
      expect(code, rel).toContain('window.clearTimeout(closeTimerRef.current)');
    }
  });

  it('M2-H35: Collapsed Multi-Bot Speed Pool accordion is inert, aria-hidden, and linked via aria-controls', () => {
    const eng = src('features/settings/SettingsEngineAndSecurity.tsx');
    expect(eng).toContain('aria-controls="bot-pool-panel"');
    expect(eng).toContain('id="bot-pool-panel"');
    expect(eng).toContain('inert={!showBots || undefined}');
    expect(eng).toContain('aria-hidden={!showBots}');
  });

  it('M2-H36: .aeroconfig file input uses sr-only with focus-within ring for keyboard access', () => {
    const qr = src('features/settings/QrConfigTransferModal.tsx');
    expect(qr).toContain('focus-within:ring-2 focus-within:ring-drive');
    expect(qr).toContain('className="sr-only" onChange={handleImportFile}');
  });

  it('M-M41 & M3-L32: PcSyncSection and BotPoolSection guard concurrent mutations', () => {
    const pc = src('features/settings/PcSyncSection.tsx');
    expect(pc).toContain('addLockRef');
    expect(pc).toContain('scanLockRef');
    expect(pc).toContain('removeLockRef');
    expect(pc).toContain('repackLockRef');
    expect(pc).toContain('disabled={removingId === f.id}');

    expect(src('features/settings/BotPoolSection.tsx')).toContain('if (testingId) return;');
  });

  it('M-M53 & M2-M72 & M2-M68: Reserved nav keys, Quit confirmation, and contextual aria-labels', () => {
    const ds = src('features/settings/SettingsDesktopAndShortcuts.tsx');
    for (const k of ["'f2'", "'arrowup'", "'arrowdown'", "'arrowleft'", "'arrowright'", "'home'", "'end'"]) {
      expect(ds).toContain(k);
    }
    expect(ds).toContain('Confirm Quit');
    expect(ds).toContain('aria-label={`Rebind ${s.label} shortcut');
    expect(ds).toContain('role="status" aria-live="polite" className="sr-only"');

    expect(src('features/settings/BotPoolSection.tsx')).toContain('aria-label={`Test worker bot ${b.label}`}');
  });

  it('M-M74 & M-M75 & M2-M71 & M3-M42: Recovery status error, Update error/status live region, offline snapshot state & 44px buttons', () => {
    const rec = src('features/settings/VfsRecoverySection.tsx');
    expect(rec).toContain('statusError');
    expect(rec).toContain('role="alert"');
    expect(rec).toContain('min-h-[44px] sm:min-h-[40px]');

    const upd = src('features/settings/UpdateAndNoticeSection.tsx');
    expect(upd).toContain("formatUserError(err, 'Unable to check for updates right now.')");
    expect(upd).toContain('role="status" aria-live="polite"');

    expect(src('features/settings/VfsSnapshotPicker.tsx')).toContain('Offline — reconnect to load cloud snapshots');
    expect(src('features/settings/LocalCacheResetSection.tsx')).toContain('min-h-[44px] sm:min-h-[40px]');
  });

  it('M2-M41 & M2-M43 & M2-M69 & M3-M76 & M-L29 & M3-L19: Safe areas, bot wrap, ARIA alerts, QR busyRef, theme tokens & truncate', () => {
    expect(src('features/settings/QrConfigTransferModal.tsx')).toContain('env(safe-area-inset-top,0px)');
    expect(src('features/settings/QrConfigTransferModal.tsx')).toContain('if (busyRef.current || busy) return;');
    expect(src('features/drive/OptimizeFolderModal.tsx')).toContain('var(--aero-kb-inset,0px)');
    expect(src('features/settings/BotPoolSection.tsx')).toContain('flex flex-wrap items-center gap-x-2 gap-y-1 min-w-0');
    expect(src('features/settings/MountStatusSection.tsx')).toContain('role="alert"');
    expect(src('features/onboarding/LoginScreen.tsx')).toContain('role="alert"');
    expect(src('features/drive/CommandPalette.tsx')).toContain('role="alert"');
    expect(src('features/player/MediaPlayerModal.tsx')).toContain('role="alert"');
    expect(src('features/player/PdfViewer.tsx')).toContain('role="status" aria-live="polite"');
    expect(src('features/vault/VaultSetupMnemonicStep.tsx')).toContain('role="status" aria-live="polite"');

    const app = src('features/settings/SettingsAppearanceAndStorage.tsx');
    expect(app).not.toContain('bg-[#0b0f17]');
    expect(app).toContain('data-theme={t.themeAttr}');
    expect(app).toContain('min-w-0 flex-1');
    expect(app).toContain('title={channelTitle}');
  });
});
