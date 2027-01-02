import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { probeStreamError } from '../../features/player/probeStreamError';
import { isAuthTicketError, readResponseChunksZeroed } from '../../features/player/pdfViewerFetch';

const src = (rel: string) => readFileSync(resolve(process.cwd(), 'src', rel), 'utf8');

describe('Batch 25 frontend media player — PDF, Image Lightbox & previewers', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('M-H23: probeStreamError sends GET Range bytes=0-0 and classifies 502/network errors as server_error', async () => {
    const cancel = vi.fn().mockResolvedValue(undefined);
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce({
      status: 502,
      body: { cancel },
    } as unknown as Response);

    const ctrl = new AbortController();
    const res = await probeStreamError('http://127.0.0.1/stream/x', ctrl.signal, false);
    expect(res).toBe('server_error');
    expect(fetchSpy).toHaveBeenCalledWith('http://127.0.0.1/stream/x', {
      method: 'GET',
      headers: { Range: 'bytes=0-0' },
      signal: ctrl.signal,
    });
    expect(cancel).toHaveBeenCalledTimes(1);

    vi.spyOn(globalThis, 'fetch').mockRejectedValueOnce(new TypeError('Failed to fetch'));
    expect(await probeStreamError('http://127.0.0.1/stream/x', ctrl.signal, false)).toBe('server_error');

    const aborted = new AbortController();
    aborted.abort();
    vi.spyOn(globalThis, 'fetch').mockRejectedValueOnce(new DOMException('Aborted', 'AbortError'));
    expect(await probeStreamError('http://127.0.0.1/stream/x', aborted.signal, false)).toBe('unsupported');
  });

  it('M-H48: ImageLightbox shows toast on Open Stream URL ticket error', () => {
    const code = src('features/player/ImageLightbox.tsx');
    expect(code).not.toContain('.catch(() => undefined);');
    expect(code).toContain(".catch((err) => useUiStore.getState().showToast(formatUserError(err, 'Failed to open stream URL')))");
  });

  it('M2-H09 & M3-H09: readResponseChunksZeroed wipes buffered Vault PDF chunks on mid-stream abort', async () => {
    const firstChunk = new Uint8Array([1, 2, 3, 4, 5]);
    const secondChunk = new Uint8Array([9, 8, 7, 6, 5]);
    let cancelled = false;
    let calls = 0;
    const body = {
      getReader: () => ({
        read: async () => {
          calls += 1;
          if (calls === 1) return { done: false, value: firstChunk };
          cancelled = true;
          return { done: false, value: secondChunk };
        },
        cancel: vi.fn().mockResolvedValue(undefined),
      }),
    } as unknown as ReadableStream<Uint8Array>;

    await expect(
      readResponseChunksZeroed(body, 10, () => cancelled, () => undefined),
    ).rejects.toThrow();

    expect(Array.from(firstChunk)).toEqual([0, 0, 0, 0, 0]);
    expect(Array.from(secondChunk)).toEqual([0, 0, 0, 0, 0]);
  });

  it('M2-H24: ImageLightbox repositions zoom pill in compact landscape viewports', () => {
    const code = src('features/player/ImageLightbox.tsx');
    expect(code).toContain('[@media(max-height:480px)]:bottom-[max(0.75rem,env(safe-area-inset-bottom,0px))]');
    expect(code).toContain('[@media(max-height:480px)]:right-4');
  });

  it('M2-M13: isAuthTicketError catches status and message 401/403 for PDF retry', () => {
    expect(isAuthTicketError({ status: 401 })).toBe(true);
    expect(isAuthTicketError({ status: 403 })).toBe(true);
    expect(isAuthTicketError(new Error('Unexpected server response (403) while retrieving PDF'))).toBe(true);
    expect(isAuthTicketError(new Error('Network offline'))).toBe(false);
    expect(src('features/player/PdfViewer.tsx')).toContain('if (!cancelled && isAuthTicketError(firstErr)) loaded = await openWithTicket(true);');
  });

  it('M3-M10: PdfPageCanvas cleanup releases canvas backing store and clears text layer', () => {
    const code = src('features/player/PdfPageCanvas.tsx');
    const cleanup = code.slice(code.indexOf('void render();'));
    expect(cleanup).toContain('effectCanvas.width = 0; effectCanvas.height = 0;');
    expect(cleanup).toContain("effectTextLayer.innerHTML = ''");
  });

  it('M3-M52: ImageLightbox loading pill uses high-contrast --border-subtle token', () => {
    const code = src('features/player/ImageLightbox.tsx');
    expect(code).toContain('aero-media-pill flex items-center gap-2 rounded-full px-3.5 py-2 text-xs font-medium text-white shadow-lg border border-[var(--border-subtle)]');
  });

  it('M2-L40: PdfViewer Invert and SettingsEngineAndSecurity cache preset buttons expose aria-pressed', () => {
    expect(src('features/player/PdfViewer.tsx')).toContain('aria-pressed={invert}');
    expect(src('features/settings/SettingsEngineAndSecurity.tsx')).toContain('aria-pressed={active}');
  });
});
