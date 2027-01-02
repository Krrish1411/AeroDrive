import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

const src = (rel: string) => readFileSync(resolve(process.cwd(), 'src', rel), 'utf8');

describe('Batch 20 frontend hooks, render-storm & mobile performance', () => {
  it('M-H43: useDesktopShortcuts guards Ctrl+Shift/Alt combos and Delete/F2 modifiers', () => {
    const code = src('hooks/useDesktopShortcuts.ts');
    expect(code).toContain('(e.metaKey || e.ctrlKey) && !e.shiftKey && !e.altKey');
    expect(code).toContain('const noMods = !e.shiftKey && !e.altKey && !e.ctrlKey && !e.metaKey;');
    expect(code).toContain("noMods && (ui.activeView === 'drive' || ui.activeView === 'vault') && e.key === 'Delete'");
    expect(code).toContain("noMods && (ui.activeView === 'drive' || ui.activeView === 'vault') && e.key === 'F2'");
  });

  it('M-H44 & M-H45: useAuthedMediaUrl deduplicates in-flight fetches and protects refcounted URLs', () => {
    const code = src('hooks/useAuthedMediaUrl.ts');
    expect(code).toContain('const inFlightByKey = new Map<string, Promise<string>>();');
    expect(code).toContain('(blobRefCounts.get(key) ?? 0) > 1');
    expect(code).not.toContain('blobCache.size > MAX_CACHE * 2');
    expect(code).toContain("document.visibilityState !== 'hidden'");
  });

  it('M2-H20: useNativeFileDrop gates safety timer cleanly and warns on skipped extra items', () => {
    const code = src('hooks/useNativeFileDrop.ts');
    expect(code).not.toContain('}, 450);');
    expect(code).toContain('}, 2500);');
    expect(code).toContain('if (e.relatedTarget === null)');
    expect(code).toContain('extra dropped item');
  });

  it('M2-H27 & M-L17: useFocusTrap enforces modal trapStack and checks prevFocused.isConnected', () => {
    const code = src('hooks/useFocusTrap.ts');
    expect(code).toContain('const trapStack: HTMLElement[] = [];');
    expect(code).toContain('if (trapStack[trapStack.length - 1] !== container) return;');
    expect(code).toContain('prevFocused.isConnected');
    expect(code).toContain('!focusMovedOutside');
  });

  it('M3-H23 & M-M07: useVaultAutoLock and VaultTopBanner use O(1) activeOrPausedVaultCount and vault-only media check', () => {
    const autoLock = src('hooks/useVaultAutoLock.ts');
    const banner = src('features/vault/VaultTopBanner.tsx');
    expect(autoLock).toContain('s.activeOrPausedVaultCount > 0');
    expect(banner).toContain('s.activeOrPausedVaultCount > 0');
    expect(autoLock).not.toContain('s.jobs.some');
    expect(banner).not.toContain('s.jobs.some');
    expect(autoLock).toContain('/api/v1/stream/vault/');
    expect(autoLock).toContain("el.getAttribute('data-aero-drive') === 'vault'");
  });

  it('M-M33: useAppLifecycle cancels blurPurgeTimer on window focus', () => {
    const code = src('hooks/useAppLifecycle.ts');
    expect(code).toContain('const onWindowFocus = () => {');
    expect(code).toContain("window.addEventListener('focus', onWindowFocus);");
    expect(code).toContain("window.removeEventListener('focus', onWindowFocus);");
  });

  it('M-M54 & M2-M45: useMarqueeSelect cancels on Escape/blur and throttles mousemove via rAF', () => {
    const code = src('hooks/useMarqueeSelect.ts');
    expect(code).toContain('window.requestAnimationFrame(flushMove)');
    expect(code).toContain('window.cancelAnimationFrame(rafId)');
    expect(code).toContain("if (ev.key === 'Escape') onCancel();");
    expect(code).toContain("window.addEventListener('blur', onCancel);");
    expect(code).toContain("window.addEventListener('keydown', onKeyDown);");
    expect(code).toContain('if (nextKey !== prevHitKey)');
  });

  it('M-M55: useDriveKeyboardNav moves DOM focus to navigated card', () => {
    const code = src('hooks/useDriveKeyboardNav.ts');
    expect(code).toContain('cardEl?.focus({ preventScroll: true });');
  });

  it('M-M61, M3-M57 & M-L22: usePdfThumbFallback refcounts LRU, caps/prunes queue, cancels renderTask, and lowers mobile cap', () => {
    const code = src('hooks/usePdfThumbFallback.ts');
    expect(code).toContain('const lruRefCounts = new Map<string, number>();');
    expect(code).toContain('(lruRefCounts.get(candidate) ?? 0) === 0');
    expect(code).toContain('MAX_QUEUE_ENTRIES = 32');
    expect(code).toContain('activeRenderTask?.cancel?.()');
    expect(code).toContain('page?.cleanup?.()');
    expect(code).toContain('6 * 1024 * 1024');
  });

  it('M2-M38: useTouchDrag cancels pending timer on unmount', () => {
    const code = src('hooks/useTouchDrag.ts');
    expect(code).toMatch(/useEffect\(\(\) => \{\s*return \(\) => \{\s*cancel\(\);\s*\};\s*\}, \[cancel\]\);/);
  });

  it('M2-M48: useAnimatedPresence guards redundant setState on open mount', () => {
    const code = src('hooks/useAnimatedPresence.ts');
    expect(code).toContain('if (!rendered) setRendered(true);');
    expect(code).toContain('if (exiting) setExiting(false);');
  });

  it('M3-M12 & M3-L06: usePhotoGestures ignores horizontal wheel and exposes zoom200', () => {
    const code = src('hooks/usePhotoGestures.ts');
    const lightbox = src('features/player/ImageLightbox.tsx');
    expect(code).toContain('if (e.deltaY === 0) return;');
    expect(code).toContain('zoom200: () => setZoomClamped(2)');
    expect(code).not.toContain('zoom100');
    expect(lightbox).toContain('onClick={g.zoom200}');
  });
});
