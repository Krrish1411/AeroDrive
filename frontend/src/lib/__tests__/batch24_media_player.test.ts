import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';
import {
  clearExternalVaultMediaActive,
  isExternalVaultMediaActive,
  markExternalVaultMediaActive,
} from '../../features/player/openExternalMedia';
import { shouldIgnoreVideoKey } from '../../features/player/videoKeyHandler';

const src = (rel: string) => readFileSync(resolve(process.cwd(), 'src', rel), 'utf8');

describe('Batch 24 frontend media player — video & audio playback', () => {
  it('M2-H22: MediaPlayerModal, MediaPlayerFooter, and VideoControlsBar include landscape safe-area insets', () => {
    for (const rel of [
      'features/player/MediaPlayerModal.tsx',
      'features/player/MediaPlayerFooter.tsx',
      'features/player/VideoControlsBar.tsx',
    ]) {
      const code = src(rel);
      expect(code, rel).toContain('env(safe-area-inset-left,0px)');
      expect(code, rel).toContain('env(safe-area-inset-right,0px)');
    }
  });

  it('M2-H23: VideoControlsBar seek scrubber touch target is 44px on mobile (h-11 md:h-5)', () => {
    const code = src('features/player/VideoControlsBar.tsx');
    expect(code).toContain('className="relative h-11 md:h-5 flex items-center group"');
    expect(code).toContain('className="relative w-full h-11 md:h-5 opacity-0 cursor-pointer z-10"');
  });

  it('M2-H39: MediaPlayerModal confirms Delete and handles Undo restore failure', () => {
    const code = src('features/player/MediaPlayerModal.tsx');
    expect(code).toContain('setConfirmTrash(true)');
    expect(code).toContain('role="alertdialog"');
    expect(code).toContain(".catch((err) => showToast(formatUserError(err, 'Restore failed')))");
    expect(code).not.toContain('window.confirm(');
  });

  it('M-M03: clearExternalVaultMediaActive resets Vault keepalive and is wired on lock', () => {
    markExternalVaultMediaActive(Date.now() + 60_000);
    expect(isExternalVaultMediaActive()).toBe(true);
    clearExternalVaultMediaActive();
    expect(isExternalVaultMediaActive()).toBe(false);
    expect(src('stores/useVaultStore.ts')).toContain('clearExternalVaultMediaActive();');
  });

  it('M-M11 & M-M12 & M3-M13 & M3-L20: VideoExternalFallback and VideoPlayer playback guards', () => {
    const ext = src('features/player/VideoExternalFallback.tsx');
    expect(ext).toContain('if (!autoLaunchExt || !onOpenExternal || !mediaSupport?.has_external_player || !extUrl) return;');
    expect(ext).toContain('const launchKey = nodeId || name;');
    expect(ext).toContain('if (launchedRef.current === launchKey) return;');

    const vp = src('features/player/VideoPlayer.tsx');
    expect(vp).toContain('initialResumeAppliedRef');
    expect(vp).toContain('if (!playing || blockInline) return;');
    expect(vp).toContain('if (!v || !Number.isFinite(v.duration) || v.duration <= 0) return;');
    expect(vp).toContain('if (!v || !Number.isFinite(time) || !Number.isFinite(v.duration) || v.duration <= 0) return;');
  });

  it('M-M72: Hidden VideoControlsBar and ImageLightbox zoom toolbar are inert and aria-hidden', () => {
    const bar = src('features/player/VideoControlsBar.tsx');
    expect(bar).toContain('inert={!visible || undefined}');
    expect(bar).toContain('aria-hidden={!visible}');

    const lb = src('features/player/ImageLightbox.tsx');
    expect(lb).toContain('inert={!hudVisible || undefined}');
    expect(lb).toContain('aria-hidden={!hudVisible}');
  });

  it('M2-M51 & M3-M46 & M2-L26: MediaPlayerModal uses backdrop z-60, narrow nav selector, and 44px fallback buttons', () => {
    const modal = src('features/player/MediaPlayerModal.tsx');
    expect(modal).not.toContain('fixed inset-0 z-50 aero-modal-backdrop');
    expect(modal).not.toContain('const items = useDriveStore((s) => s.items);');
    expect(modal).not.toContain('min-h-[42px]');
    expect(modal).toContain('min-h-[44px] md:min-h-[40px]');
  });

  it('M-L10 & M-L27: Uses detected player label without hardcoded vlc:// and adds tabular-nums', () => {
    expect(src('features/player/MediaPlayerFooter.tsx')).not.toContain('Play in VLC');
    expect(src('features/player/VideoExternalFallback.tsx')).not.toContain('vlc://');
    expect(src('features/player/VideoPlayerStates.tsx')).not.toContain('vlc://');
    expect(src('features/player/MediaPlayerModal.tsx')).toContain('text-[11px] font-mono tabular-nums text-ink-muted');
    expect(src('features/player/PdfViewer.tsx')).toContain('text-xs text-ink-muted tabular-nums');
    expect(src('features/drive/UploadDecisionModal.tsx')).toContain('tabular-nums');
  });

  it('M2-L06: shouldIgnoreVideoKey ignores contentEditable and role=textbox targets', () => {
    const mk = (tagName: string, isContentEditable: boolean, role: string | null) =>
      ({
        ctrlKey: false,
        metaKey: false,
        altKey: false,
        target: { tagName, isContentEditable, getAttribute: (k: string) => (k === 'role' ? role : null) },
      }) as unknown as KeyboardEvent;

    expect(shouldIgnoreVideoKey(mk('DIV', true, null), false)).toBe(true);
    expect(shouldIgnoreVideoKey(mk('DIV', false, 'textbox'), false)).toBe(true);
    expect(shouldIgnoreVideoKey(mk('DIV', false, null), false)).toBe(false);
  });
});
