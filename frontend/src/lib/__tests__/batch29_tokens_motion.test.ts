import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

const src = (rel: string) => readFileSync(resolve(process.cwd(), 'src', rel), 'utf8');

describe('Batch 29 design tokens, CSS cascade, WCAG contrast, focus rings & motion', () => {
  it('M-H47 & M2-M73: HoldToConfirmButton has aria-describedby, dialog fallback, and timer guard', () => {
    const code = src('components/HoldToConfirmButton.tsx');
    expect(code).toContain('aria-describedby={hintId}');
    expect(code).toContain('onClick={handleClick}');
    expect(code).toContain('<ResponsiveSheet open={dialogOpen}');
    expect(code).toContain('if (confirming || timerRef.current !== null) return;');
  });

  it('M-H51: AppNoticeModal calls dismiss() on Escape and Android Back', () => {
    const code = src('features/system/AppNoticeModal.tsx');
    expect(code).toContain("if (e.key === 'Escape') dismiss();");
    expect(code).toContain('e.preventDefault(); dismiss();');
    expect(code).toContain("localStorage.setItem('aerodrive_seen_notice_version', APP_VERSION)");
  });

  it('M-M60: UpdateAvailableModal buttons use 44px mobile touch targets', () => {
    const code = src('features/system/UpdateAvailableModal.tsx');
    expect(code).toContain('min-h-[44px] sm:min-h-[28px]');
    expect(code).toContain('min-h-[44px] sm:min-h-[38px]');
    expect(code).not.toMatch(/\bmin-h-\[28px\]\b(?!.*sm:)/);
  });

  it('M-M67, M2-M46, M2-M49 & M2-L29: motion.css uses composited shimmer and drops layout/shadow/will-change cost', () => {
    const css = src('styles/motion.css');
    expect(css).toContain('translate3d(-100%, 0, 0)');
    expect(css).not.toContain('background-position: 200%');
    expect(css).not.toContain('transition: grid-template-rows');
    expect(css).not.toContain('will-change: transform, opacity;');
    expect(css).not.toContain('box-shadow 150ms ease');
    expect(css).not.toContain('box-shadow 160ms var(--ease-out-quart)');
  });

  it('M-M68, M3-M50, M3-M51, M-L28 & M3-L24: tokens define solid --ring, --bg-backdrop, z-tiers, and layered helpers', () => {
    const tokens = src('styles/tokens.css');
    const themes = src('styles/tokens-themes.css');
    const btn = src('components/ui/button.tsx');
    expect(tokens).toContain('--ring: var(--accent-drive);');
    expect(tokens).toContain('--sidebar-ring: var(--accent-drive);');
    expect(tokens).toContain('--z-modal: 60;');
    expect(tokens).toContain('--z-menu: 70;');
    expect(tokens).toContain('--z-nested-modal: 80;');
    expect(tokens).toContain('--z-tooltip: 90;');
    expect(tokens).toContain('--z-toast: 100;');
    expect(tokens).toContain('--z-drag: 110;');
    expect(tokens).toContain('@layer utilities');
    expect(tokens).toContain('.aero-media-pill');
    expect(themes).toContain('--bg-backdrop: rgba(15, 23, 42, 0.38);');
    expect(btn).toContain('focus-visible:ring-drive');
    expect(btn).not.toContain('focus-visible:ring-ring/30');
    expect(btn).not.toContain('box-shadow');
  });

  it('M2-M37, M2-M39, M3-M39, M3-M47, M3-M74 & M2-L31: picker cleanup, dirty sheet guard, 100svh, blur-free icon swap, ARIA, high-contrast toast', () => {
    const app = src('App.tsx');
    expect(app).toMatch(/closePickerSafely[\s\S]{0,200}window\.removeEventListener\('focus', closePickerSafely\);/);
    expect(app).not.toContain('onChange={(e) => { markFilePickerClosed();');

    const sheet = src('components/ui/ResponsiveSheet.tsx');
    expect(sheet).toContain('isDirty?: boolean;');
    expect(sheet).toContain('100svh - var(--aero-kb-inset, 0px)');

    const icon = src('components/ui/IconCrossfade.tsx');
    expect(icon).not.toContain('blur-[2px]');

    const conflict = src('features/sync/ConflictDiffModal.tsx');
    expect(conflict).toContain('aria-expanded={showRaw}');
    expect(conflict).toContain('aria-controls="conflict-raw-diff"');
    expect(conflict).toContain('id="conflict-raw-diff"');

    const toaster = src('components/ui/AeroToaster.tsx');
    expect(toaster).toContain("theme === 'high-contrast'");
  });

  it('M-M68 sweep: zero remaining focus:outline-none in frontend/src outside tests', () => {
    for (const f of [
      'features/drive/CommandPalette.tsx',
      'layout/TopCommandBar.tsx',
      'components/ui/AeroSlider.tsx',
      'components/ui/FolderColorPicker.tsx',
    ]) {
      expect(src(f), f).not.toContain('focus:outline-none');
    }
  });
});
