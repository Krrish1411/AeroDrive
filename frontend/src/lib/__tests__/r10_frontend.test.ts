import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

const src = (rel: string) => readFileSync(resolve(process.cwd(), 'src', rel), 'utf8');

describe('Batch R10 frontend regressions', () => {
  it('R10.1: useVaultAutoLock keeps listeners stable without autoLockSec in deps', () => {
    const code = src('hooks/useVaultAutoLock.ts');
    expect(code).toContain('const hasAutoLock = useVaultStore((s) => s.autoLockSec > 0);');
    expect(code).toContain('const autoLockSecRef = useRef(autoLockSec);');
    expect(code).toContain('const lastBackendTouchRef = useRef(0);');
    expect(code).not.toContain('}, [unlocked, autoLockSec,');
  });

  it('R10.2: useVaultStore blur auto-lock honors isExternalVaultMediaActive', () => {
    const code = src('stores/useVaultStore.ts');
    expect(code).toContain('!isExternalVaultMediaActive()');
  });

  it('R10.3: desktop batch ZIP download registers and aborts AbortController on cancel', () => {
    const batch = src('lib/downloadBatch.ts');
    const drawer = src('features/transfers/TransferDrawer.tsx');
    expect(batch).toContain('export function abortDesktopBatchDownload(');
    expect(batch).toContain('desktopBatchControllers.set(jobId, desktopAbortCtrl)');
    expect(batch).toContain('desktopBatchControllers.delete(jobId)');
    expect(drawer).toContain('abortDesktopBatchDownload(id)');
  });

  it('R10.4: useAuthedMediaUrl ref-counts singleflight subscribers before aborting', () => {
    const code = src('hooks/useAuthedMediaUrl.ts');
    expect(code).toContain('existing.subscribers++;');
    expect(code).toContain('if (sharedEntry.subscribers <= 0)');
    expect(code).toContain('sharedEntry.ctrl.abort();');
  });

  it('R10.5: extractImageThumbWebP preserves aspect ratio when downscaling', () => {
    const code = src('lib/clientThumb.ts');
    expect(code).toContain("resizeWidth: 640, resizeQuality: 'medium'");
    expect(code).not.toContain('resizeWidth: 640, resizeHeight: 640');
  });

  it('R10.6: VideoPlayer handles ticket refresh rejection and VideoExternalFallback gates play button', () => {
    const player = src('features/player/VideoPlayer.tsx');
    const fallback = src('features/player/VideoExternalFallback.tsx');
    expect(player).toContain("setStreamErrorMsg('Failed to refresh stream ticket — Retry')");
    expect(fallback).toContain('{onOpenExternal && (');
  });
});
