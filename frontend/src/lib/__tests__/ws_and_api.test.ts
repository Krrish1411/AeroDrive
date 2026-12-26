import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError, formatBytes, formatDuration } from '../api';
import { downloadDriveFile } from '../download';

describe('formatBytes & formatDuration', () => {
  it('formats byte values safely including zero and NaN', () => {
    expect(formatBytes(0)).toBe('0 B');
    expect(formatBytes(512)).toBe('512 B');
    expect(formatBytes(1024)).toBe('1.00 KB');
    expect(formatBytes(1048576)).toBe('1.00 MB');
    expect(formatBytes(Number.NaN)).toBe('0 B');
  });

  it('formats durations as MM:SS', () => {
    expect(formatDuration(0)).toBe('00:00');
    expect(formatDuration(65)).toBe('01:05');
    expect(formatDuration(3600)).toBe('60:00');
  });
});

describe('ApiError', () => {
  it('preserves status, code, message, and retryAfterSec', () => {
    const err = new ApiError(429, 'FLOOD_WAIT', 'Slow down', 42);
    expect(err).toBeInstanceOf(Error);
    expect(err.name).toBe('ApiError');
    expect(err.status).toBe(429);
    expect(err.code).toBe('FLOOD_WAIT');
    expect(err.message).toBe('Slow down');
    expect(err.retryAfterSec).toBe(42);
  });
});

describe('downloadDriveFile platform routing', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('routes desktop downloads through /api/v1/transfers/download', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce(
      new Response(JSON.stringify({ saved_path: '/tmp/movie.mp4', name: 'movie.mp4' }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      })
    );

    const msg = await downloadDriveFile('normal', 'node-1', 'movie.mp4');
    expect(msg).toBe('Saved to Downloads: movie.mp4');
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const calledUrl = String(fetchMock.mock.calls[0][0]);
    expect(calledUrl).toContain('/api/v1/transfers/download');
  });
});
