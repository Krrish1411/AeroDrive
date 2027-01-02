import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useTransferStore } from '../stores/useTransferStore';

describe('Batch 11 transfer store contract (M3-H32)', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.stubGlobal('window', {
      setTimeout: globalThis.setTimeout.bind(globalThis),
      clearTimeout: globalThis.clearTimeout.bind(globalThis),
    });
    useTransferStore.setState({ jobs: [] });
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it('ignores status-only control frames for unknown job IDs', () => {
    const store = useTransferStore.getState();
    store.upsertProgress({ job_id: 'dl-9', phase: 'cancelled', status: 'cancelled' });
    store.upsertProgress({ job_id: 'dl-9', phase: 'paused', status: 'paused', speed_bps: 0 });
    store.upsertProgress({ job_id: 'dl-9', status: 'running' });
    vi.runAllTimers();

    expect(useTransferStore.getState().jobs).toHaveLength(0);
  });

  it('accepts full progress frames with name and direction', () => {
    useTransferStore.getState().upsertProgress({
      job_id: 'dl-10',
      name: 'video.mp4',
      drive: 'vault',
      direction: 'download',
      status: 'running',
      bytes_done: 10,
      bytes_total: 100,
    });
    vi.runAllTimers();
    const jobs = useTransferStore.getState().jobs;
    expect(jobs).toHaveLength(1);
    expect(jobs[0].drive).toBe('vault');
    expect(jobs[0].direction).toBe('download');
  });
});
