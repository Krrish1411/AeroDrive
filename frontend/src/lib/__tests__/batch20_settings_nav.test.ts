import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { isValidTelegramApiHash } from '../../features/onboarding/apiValidation';
import { useDriveStore } from '../../stores/useDriveStore';

const src = (rel: string) => readFileSync(resolve(process.cwd(), 'src', rel), 'utf8');

describe('Batch 20 settings, PC sync UI, nav, and onboarding fixes', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it('M2-H23 & M2-M57: BotPoolSection requires inline confirmation before DELETE and includes a11y/loading/empty states', () => {
    const code = src('features/settings/BotPoolSection.tsx');
    expect(code).toContain('confirmRemoveId');
    expect(code).toContain('setConfirmRemoveId(b.id)');
    expect(code).toContain('Remove {b.label}?');
    expect(code).toContain('Confirm remove ${b.label}');
    expect(code).not.toContain('onClick={() => void handleRemove(b.id)}\n                aria-label={`Remove ${b.label}`}');
    expect(code).toContain('htmlFor="bot-pool-label"');
    expect(code).toContain('htmlFor="bot-pool-token"');
    expect(code).toContain('role="alert"');
    expect(code).toContain('Loading worker bots...');
    expect(code).toContain('No worker bots added yet.');
  });

  it('M2-L40: shared Telegram API hash validator enforces exact 32-char hex', () => {
    expect(isValidTelegramApiHash('0123456789abcdef0123456789ABCDEF')).toBe(true);
    expect(isValidTelegramApiHash('  0123456789abcdef0123456789abcdef  ')).toBe(true);
    expect(isValidTelegramApiHash('0123456789abcdef')).toBe(false);
    expect(isValidTelegramApiHash('0123456789abcdef0123456789abcdeg')).toBe(false);
    expect(src('features/onboarding/ApiGuideModal.tsx')).toContain('isValidTelegramApiHash');
    expect(src('features/onboarding/StepOneApiSetup.tsx')).toContain('isValidTelegramApiHash');
  });

  it('M-L45: useDriveStore.fetchNodes clamps search query to 256 chars and TopCommandBar sets maxLength={256}', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(JSON.stringify({ items: [], total_count: 0 }), { status: 200 })
    );
    const overlong = 'a'.repeat(320);
    useDriveStore.setState({ searchQuery: overlong, drive: 'normal', parentId: 'root', category: 'all' });
    await useDriveStore.getState().fetchNodes();
    const url = new URL(String(fetchSpy.mock.calls[0]?.[0]), 'http://127.0.0.1');
    expect(url.searchParams.get('q')?.length).toBe(256);
    expect(src('layout/TopCommandBar.tsx')).toContain('maxLength={256}');
  });

  it('M-M56, M-M58, M-M75, M-M79, M2-L29, M3-M15: command bar, shortcuts, snapshots, and theme previews', () => {
    const topBar = src('layout/TopCommandBar.tsx');
    expect(topBar).toContain('if (cmdOpenRef.current) { e.preventDefault(); setCmdOpen(false); return; }');
    expect(topBar).toContain('aria-expanded={syncOpen}');
    expect(topBar).toContain('aria-haspopup="dialog"');
    expect(topBar).toContain('useEffect(() => () => {');

    const pop = src('layout/SyncDiagnosticsPopover.tsx');
    expect(pop).toContain('role="dialog"');
    expect(pop).toContain('aria-label="Sync diagnostics"');

    const shortcuts = src('hooks/useDesktopShortcuts.ts');
    expect(shortcuts).toContain("drive.setDrive('normal'); drive.setCategory('all')");
    expect(shortcuts).toContain("drive.setDrive('vault'); drive.setCategory('all')");

    const snap = src('features/settings/VfsSnapshotPicker.tsx');
    expect(snap).toContain('loadSeqRef');
    expect(snap).toContain('if (seq !== loadSeqRef.current) return;');

    const appearance = src('features/settings/SettingsAppearanceAndStorage.tsx');
    expect(appearance).toContain('bg-[var(--bg-canvas)]');
    expect(appearance).toContain('bg-[var(--bg-surface)]');
    expect(appearance).toContain('aria-label="Custom accent hex color"');
    expect(appearance).toContain('aria-pressed={active}');

    expect(src('features/settings/SettingsView.tsx')).toContain('pb-[calc(5.5rem+env(safe-area-inset-bottom,0px))]');
    expect(src('layout/Sidebar.tsx')).toContain('aria-label="Main navigation"');
    expect(src('layout/Sidebar.tsx')).toContain('aria-current={isNormalActive ? \'page\' : undefined}');
    expect(src('features/drive/SelectionActionBar.tsx')).toContain('role="toolbar"');
    expect(src('layout/CloudMismatchBanner.tsx')).toContain('min-h-[44px] md:min-h-[30px]');
  });
});
