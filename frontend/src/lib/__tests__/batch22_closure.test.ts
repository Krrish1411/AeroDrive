import { beforeEach, describe, expect, it, vi } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { useTransferStore } from '../../stores/useTransferStore';

vi.mock('../platform', () => ({
  isDesktopPlatform: () => true,
  isAndroidNative: () => false,
}));

const apiRequestMock = vi.fn().mockResolvedValue({ queued: true, name: 'report.pdf', saved_path: '' });
vi.mock('../api', () => ({
  apiRequest: (...args: unknown[]) => apiRequestMock(...args),
}));

import { downloadDriveFile } from '../download';

describe('Batch 22 frontend closure', () => {
  beforeEach(() => {
    useTransferStore.getState().clearAll();
    apiRequestMock.mockClear();
  });

  it('M-M77: deduplicates active downloads by node_id, not fileName', async () => {
    const r1 = await downloadDriveFile('normal', 'node-1', 'report.pdf');
    expect(r1).toContain('Downloading');
    expect(apiRequestMock).toHaveBeenCalledTimes(1);

    // Same fileName, different nodeId -> must NOT falsely deduplicate
    const r2 = await downloadDriveFile('normal', 'node-2', 'report.pdf');
    expect(r2).toContain('Downloading');
    expect(apiRequestMock).toHaveBeenCalledTimes(2);

    // Same drive + same nodeId -> MUST deduplicate
    const r3 = await downloadDriveFile('normal', 'node-1', 'report.pdf');
    expect(r3).toContain('Already downloading');
    expect(apiRequestMock).toHaveBeenCalledTimes(2);

    // Propagates node_id in applyProgressBatch
    useTransferStore.getState().upsertProgress({
      job_id: 'ws-dl-99',
      node_id: 'node-99',
      name: 'photo.jpg',
      drive: 'normal',
      direction: 'download',
      status: 'completed',
      bytes_done: 100,
      bytes_total: 100,
    });
    const job = useTransferStore.getState().jobs.find((j) => j.id === 'ws-dl-99');
    expect(job?.node_id).toBe('node-99');
  });

  it('M2-L18: MobileTransferBanner uses role={isFailed ? alert : status} and aria-live instead of nested button in role="button"', () => {
    const src = readFileSync(resolve(__dirname, '../../layout/MobileTransferBanner.tsx'), 'utf8');
    expect(src).toContain("role={isFailed ? 'alert' : 'status'}");
    expect(src).toContain("aria-live={isFailed ? 'assertive' : 'polite'}");
    expect(src).not.toContain('role="button"');
  });
});
