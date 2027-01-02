import { beforeEach, describe, expect, it, vi } from 'vitest';
import { shouldIgnoreVideoKey, toggleVideoFullscreen } from '../../features/player/videoKeyHandler';
import * as platform from '../platform';
import { downloadDriveFile } from '../download';
import { runUploadBatch } from '../uploadRunner';
import { useTransferStore } from '../../stores/useTransferStore';

describe('Batch 19 players, download, upload, and trash safety', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    useTransferStore.getState().clearAll();
  });

  it('M2-H17: VideoPlayer ignores modifier keys, focused buttons, and fallback view', () => {
    const bodyEl = { tagName: 'BODY' };
    const btnEl = { tagName: 'BUTTON' };
    expect(shouldIgnoreVideoKey({ ctrlKey: true, metaKey: false, altKey: false, target: bodyEl } as unknown as KeyboardEvent, false)).toBe(true);
    expect(shouldIgnoreVideoKey({ ctrlKey: false, metaKey: true, altKey: false, target: bodyEl } as unknown as KeyboardEvent, false)).toBe(true);
    expect(shouldIgnoreVideoKey({ ctrlKey: false, metaKey: false, altKey: false, target: btnEl } as unknown as KeyboardEvent, false)).toBe(true);
    expect(shouldIgnoreVideoKey({ ctrlKey: false, metaKey: false, altKey: false, target: bodyEl } as unknown as KeyboardEvent, true)).toBe(true);
    expect(shouldIgnoreVideoKey({ ctrlKey: false, metaKey: false, altKey: false, target: bodyEl } as unknown as KeyboardEvent, false)).toBe(false);

    const reqFs = vi.fn().mockResolvedValue(undefined);
    toggleVideoFullscreen({ requestFullscreen: reqFs } as unknown as HTMLVideoElement);
    expect(reqFs).toHaveBeenCalledTimes(1);
  });

  it('M-H26: web download fallback uses ticketed anchor URL instead of buffering via res.blob()', async () => {
    vi.spyOn(platform, 'isDesktopPlatform').mockReturnValue(false);
    vi.spyOn(platform, 'isAndroidNative').mockReturnValue(false);
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(JSON.stringify({ ticket: 'tkt_123', expires_at: Date.now() + 60_000 }), { status: 200 })
    );
    const click = vi.fn();
    const remove = vi.fn();
    const anchor = { href: '', download: '', rel: '', click, remove };
    vi.stubGlobal('document', {
      createElement: () => anchor,
      body: { appendChild: vi.fn() },
    });

    try {
      const msg = await downloadDriveFile('normal', 'n1', 'movie.mp4');
      expect(msg).toBe('Downloading movie.mp4');
      expect(fetchSpy).toHaveBeenCalledTimes(1);
      expect(String(fetchSpy.mock.calls[0]?.[0])).toContain('/ticket');
      expect(anchor.href).toContain('ticket=tkt_123');
      expect(click).toHaveBeenCalledTimes(1);
      expect(remove).toHaveBeenCalledTimes(1);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it('M-H30: ensureSubfolders failure aborts file upload instead of dumping into ancestor folder', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(JSON.stringify({ error: 'Transient 500' }), { status: 500 })
    );
    const file = new File(['hello'], 'nested.txt', { type: 'text/plain' });
    Object.defineProperty(file, 'webkitRelativePath', { value: 'sub/dir/nested.txt' });
    const showToast = vi.fn();

    await runUploadBatch({
      mode: 'individual',
      files: [file],
      drive: 'normal',
      parentId: 'root',
      showToast,
      refreshAfter: async () => undefined,
    });

    expect(fetchSpy).toHaveBeenCalledTimes(1);
    expect(String(fetchSpy.mock.calls[0]?.[0])).toContain('/api/v1/nodes/folder');
    expect(useTransferStore.getState().jobs[0]?.status).toBe('failed');
  });
});
