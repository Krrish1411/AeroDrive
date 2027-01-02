import { beforeEach, describe, expect, it } from 'vitest';
import { useTransferStore } from './useTransferStore';

describe('useTransferStore.pauseAllActive', () => {
  beforeEach(() => {
    useTransferStore.getState().clearAll();
    useTransferStore.getState().setQueuePaused(false);
  });

  it('pauses running and queued transfers on fgsTimeout without altering terminal jobs', () => {
    const s = useTransferStore.getState();
    s.addJob({
      id: 'run-1',
      name: 'video.mp4',
      drive: 'normal',
      direction: 'upload',
      bytes_done: 100,
      bytes_total: 1000,
      speed_bps: 500,
      parts_done: 0,
      parts_total: 1,
      status: 'running',
      updated_at: 1,
    });
    s.addJob({
      id: 'q-1',
      name: 'photo.jpg',
      drive: 'vault',
      direction: 'download',
      bytes_done: 0,
      bytes_total: 500,
      speed_bps: 0,
      parts_done: 0,
      parts_total: 1,
      status: 'queued',
      updated_at: 2,
    });
    s.addJob({
      id: 'done-1',
      name: 'notes.txt',
      drive: 'normal',
      direction: 'upload',
      bytes_done: 200,
      bytes_total: 200,
      speed_bps: 0,
      parts_done: 1,
      parts_total: 1,
      status: 'completed',
      updated_at: 3,
    });

    useTransferStore.getState().pauseAllActive('Android background limit reached.');
    const next = useTransferStore.getState();

    expect(next.queuePaused).toBe(true);
    expect(next.activeCount).toBe(0);
    expect(next.totalSpeedBps).toBe(0);
    expect(next.jobs.find((j) => j.id === 'run-1')?.status).toBe('paused');
    expect(next.jobs.find((j) => j.id === 'run-1')?.speed_bps).toBe(0);
    expect(next.jobs.find((j) => j.id === 'run-1')?.error_msg).toBe('Android background limit reached.');
    expect(next.jobs.find((j) => j.id === 'q-1')?.status).toBe('paused');
    expect(next.jobs.find((j) => j.id === 'done-1')?.status).toBe('completed');
  });

  it('preserves terminal statuses against out-of-order running frames', () => {
    const s = useTransferStore.getState();
    for (const st of ['completed', 'deduped', 'failed', 'cancelled'] as const) {
      s.addJob({
        id: `term-${st}`,
        name: `${st}.bin`,
        drive: 'normal',
        direction: 'upload',
        bytes_done: 500,
        bytes_total: 500,
        speed_bps: 0,
        parts_done: 1,
        parts_total: 1,
        status: st,
        updated_at: 1,
      });
      s.upsertProgress({ job_id: `term-${st}`, status: 'paused', bytes_done: 100, speed_bps: 999 });
    }
    const jobs = useTransferStore.getState().jobs;
    expect(jobs.find((j) => j.id === 'term-completed')?.status).toBe('completed');
    expect(jobs.find((j) => j.id === 'term-deduped')?.status).toBe('deduped');
    expect(jobs.find((j) => j.id === 'term-failed')?.status).toBe('failed');
    expect(jobs.find((j) => j.id === 'term-cancelled')?.status).toBe('cancelled');
  });
});
