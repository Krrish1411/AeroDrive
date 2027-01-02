import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

const src = (rel: string) => readFileSync(resolve(process.cwd(), 'src', rel), 'utf8');

describe('Batch 21 CSS cascade, z-index tiers, motion, and high-contrast borders', () => {
  it('M-M69, M-L22, M-L23, M2-M40, M2-M42, M2-L25: motion.css cascade and keyframes', () => {
    const motion = src('styles/motion.css');
    expect(motion).toContain('@layer base {\n  button:not(:disabled),\n  [role="button"]');
    expect(motion).toContain('@layer components {');
    expect(motion).toContain('.aero-dropdown {');
    expect(motion).not.toContain('transform-origin: top center;');
    expect(motion).not.toContain('aero-sheet-up');
    expect(motion).not.toContain('aero-icon-pop');
    expect(motion).not.toContain('aero-nav-active');
    expect(motion).toContain('.aero-backdrop-exit');
    expect(motion).toContain('transform-origin: left top;');
    expect(motion).toContain('.aero-skeleton-delayed { background: var(--bg-surface-elevated); opacity: 0; animation: aero-skel-fade 0.01ms linear 150ms forwards; }');
  });

  it('M-M70 & M-M72: tokens.css layers global resets and standardizes modal backdrop z-index to 60', () => {
    const tokens = src('styles/tokens.css');
    expect(tokens).toContain('z-index: var(--z-modal);');
    expect(tokens).not.toContain('z-index: 50;');
    expect(tokens.indexOf('* {\n    box-sizing: border-box;')).toBeGreaterThan(tokens.indexOf('@layer base {'));
    expect(src('features/drive/CommandPalette.tsx')).toContain('z-[var(--z-modal)]');
    expect(src('features/drive/CommandPalette.tsx')).toContain('aero-backdrop-exit');
    expect(src('features/drive/FileActionMenu.tsx')).toContain('z-[var(--z-menu)]');
    expect(src('features/drive/OptimizeFolderModal.tsx')).toContain('z-[var(--z-nested-modal)]');
    expect(src('features/drive/OptimizeFolderModal.tsx')).toContain('aero-backdrop-exit');
    expect(src('features/settings/QrConfigTransferModal.tsx')).toContain('z-[var(--z-modal)]');
    expect(src('features/settings/QrConfigTransferModal.tsx')).toContain('aero-backdrop-exit');
    expect(src('features/vault/VaultSetupWizard.tsx')).toContain('aero-backdrop-exit');
  });

  it('M2-L27 & M-L22: high-contrast border opacity and GPU scaleX pill', () => {
    const themes = src('styles/tokens-themes.css');
    expect(themes).toContain('--border-subtle: rgba(255, 255, 255, 0.42);');
    expect(themes).not.toContain('--border-subtle: rgba(255, 255, 255, 0.35);');

    const pill = src('hooks/useSlidingPill.ts');
    expect(pill).toContain('scaleX(');
    expect(pill).toContain("width: '100px'");
  });
});
