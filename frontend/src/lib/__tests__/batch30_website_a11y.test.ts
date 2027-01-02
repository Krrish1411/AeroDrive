import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

const web = (rel: string) => readFileSync(resolve(process.cwd(), '../website/src', rel), 'utf8');
const fe = (rel: string) => readFileSync(resolve(process.cwd(), 'src', rel), 'utf8');

describe('Batch 30 marketing website typography, a11y, contrast & polish', () => {
  it('M-H46: Light-mode website accents use WCAG AA shades paired with dark: overrides', () => {
    const bento = web('components/FeatureBento.tsx');
    expect(bento).toContain('text-amber-700 dark:text-amber-400');
    expect(bento).toContain('text-sky-700 dark:text-sky-400');
    expect(bento).toContain('text-[#0369a1] dark:text-[#38bdf8]');
    expect(bento).toContain('text-[#047857] dark:text-[#34d399]');

    const arch = web('components/ArchitectureSection.tsx');
    expect(arch).toContain('text-[#0369a1] dark:text-[#38bdf8]');
    expect(arch).toContain('text-[#047857] dark:text-[#34d399]');

    const dl = web('components/DownloadHub.tsx');
    expect(dl).toContain('text-[#0369a1] dark:text-[#38bdf8]');
  });

  it('M3-H35 & M3-M71: SetupAccordion uses full ARIA disclosure semantics and 6-Topic copy', () => {
    const acc = web('components/SetupAccordion.tsx');
    expect(acc).toContain('aria-expanded={isOpen}');
    expect(acc).toContain('aria-controls={panelId}');
    expect(acc).toContain('role="region"');
    expect(acc).toContain('aria-labelledby={btnId}');
    expect(acc).toContain('aria-hidden={!isOpen}');
    expect(acc).toContain('inert={!isOpen || undefined}');
    expect(acc).toContain('6-Topic Supergroup Provisioning');

    const storage = fe('features/storage/StorageChannelModal.tsx');
    expect(storage).toContain('6-topic forum drive');
    expect(storage).not.toContain('5-topic forum drive');
  });

  it('M-M65, M-M66, M-M70, M3-M49, M-L26 & M3-L22: website CSS/motion & sliding pill optimizations', () => {
    const indexCss = web('index.css');
    expect(indexCss).toContain('@theme {');
    expect(indexCss).toContain('--font-mono:');

    const motion = web('styles/motion.css');
    expect(motion).toContain('@layer base {');
    expect(motion).toContain('animation-duration: 0.01ms !important;');
    expect(motion).not.toContain('filter: blur(');
    expect(motion).not.toContain('will-change: transform;');
    expect(motion).not.toContain('grid-template-rows');

    const pill = web('hooks/useSlidingPill.ts');
    expect(pill).toContain("transformOrigin: 'left top'");
    expect(pill).toContain('scaleX(');
    expect(pill).not.toContain('width 220ms');

    const reveal = web('hooks/useScrollReveal.ts');
    expect(reveal).toContain('threshold: 0');
  });

  it('M2-M40, M2-M70, M3-M40, M3-M41, M3-M48, M-L23, M-L24, M-L25, M2-L24, M2-L30, M2-L42 & M3-L17', () => {
    const app = web('App.tsx');
    expect(app).toContain('href="#main-content"');
    expect(app).toContain('<main id="main-content">');

    const nav = web('components/Navbar.tsx');
    expect(nav).toContain('aria-label="Primary"');
    expect(nav).not.toContain('transition-[padding]');
    expect(nav).toContain('min-h-[44px] sm:min-h-[40px]');

    const footer = web('components/Footer.tsx');
    expect(footer).toContain('min-h-[44px] sm:min-h-0');

    const hero = web('components/HeroSection.tsx');
    expect(hero).toContain("'(prefers-reduced-motion: reduce)'");
    expect(hero).not.toContain('animate-pulse');
    expect(hero).not.toContain('transition-all');
    expect(hero).toContain('min-h-[44px] sm:min-h-0');

    const dl = web('components/DownloadHub.tsx');
    expect(dl).toContain('flex flex-wrap items-start justify-between gap-3');
    expect(dl).toContain('min-h-[44px] sm:min-h-[36px]');
    expect(dl).toContain('Copy failed');
    expect(dl).toContain('aria-live="polite"');

    const bento = web('components/FeatureBento.tsx');
    expect(bento).toContain('handlePointerEnter');
    expect(bento).toContain('requestAnimationFrame');

    const guide = fe('features/onboarding/ApiGuideModal.tsx');
    expect(guide).toContain('Could not copy URL');
    expect(guide).toContain('aria-live="polite"');
  });
});
