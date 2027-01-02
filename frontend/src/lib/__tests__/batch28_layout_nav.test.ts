import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

const src = (rel: string) => readFileSync(resolve(process.cwd(), 'src', rel), 'utf8');

describe('Batch 28 frontend layout, navigation, sidebar & 360px mobile chrome', () => {
  it('M-H50 & M3-M38 & M-L21: MobileTransferBanner uses live region, restores on return, and keeps 44px hit target', () => {
    const code = src('layout/MobileTransferBanner.tsx');
    expect(code).toContain("role={isFailed ? 'alert' : 'status'}");
    expect(code).toContain("aria-live={isFailed ? 'assertive' : 'polite'}");
    expect(code).toContain('returningFromTransfers && runningCount > 0 && sig !== dismissedSig');
    expect(code).toContain('min-h-[44px] min-w-0 flex-1');
  });

  it('M2-H25: AppModals and LoginScreen pass open prop directly to keep exit animations alive', () => {
    const modals = src('layout/AppModals.tsx');
    expect(modals).toContain('<NewFolderModal open={newFolderOpen}');
    expect(modals).toContain('<AppNoticeModal open={noticeOpen}');
    expect(modals).toContain('<StorageChannelModal');
    expect(modals).not.toContain('{noticeOpen && <AppNoticeModal');
    expect(modals).not.toContain('{channelModalOpen && (');

    const login = src('features/onboarding/LoginScreen.tsx');
    expect(login).not.toContain('{twoFactorOpen && (');
    expect(login).toContain('<TwoFactorModal\n        open={twoFactorOpen}');
  });

  it('M2-H28 & M-M71: SyncDiagnosticsPopover renders in document.body portal at z-50 with useFocusTrap', () => {
    const pop = src('layout/SyncDiagnosticsPopover.tsx');
    expect(pop).toContain('createPortal(');
    expect(pop).toContain('document.body');
    expect(pop).toContain('z-50');
    expect(pop).toContain('useFocusTrap(popoverRef, true)');
  });

  it('M-M73: CloudMismatchBanner declares role="alert" and busyAction guard', () => {
    const code = src('layout/CloudMismatchBanner.tsx');
    expect(code).toContain('role="alert"');
    expect(code).toContain("useState<'clear' | 'push' | null>(null)");
    expect(code).toContain('disabled={busyAction !== null}');
  });

  it('M2-M42 & M3-M32 & M3-M44: TopCommandBar & MobileBottomNav safe areas, closeMobileSearch, and RamUsagePill isolation', () => {
    const bar = src('layout/TopCommandBar.tsx');
    expect(bar).toContain('env(safe-area-inset-left,0px)');
    expect(bar).toContain('env(safe-area-inset-right,0px)');
    expect(bar).toContain('closeMobileSearch');
    expect(bar).toContain('<RamUsagePill />');
    expect(bar).not.toContain('useTransferStore((s) => s.ramUsedMB)');
    expect(bar).toContain('cmdOpenRef');

    const nav = src('layout/MobileBottomNav.tsx');
    expect(nav).toContain('pl-[env(safe-area-inset-left,0px)]');
    expect(nav).toContain('pr-[env(safe-area-inset-right,0px)]');
  });

  it('M3-M36: Sidebar supports drag-and-drop onto Normal Drive root and Trash & Cleanup', () => {
    const sb = src('layout/Sidebar.tsx');
    expect(sb).toContain('dropNodesToRoot');
    expect(sb).toContain('dropNodesToTrash');
    expect(sb).toContain("dragTarget === 'normal'");
    expect(sb).toContain("dragTarget === 'trash'");
  });
});
