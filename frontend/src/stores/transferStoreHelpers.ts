import type { TransferJobDTO } from '../lib/types';

export const MAX_TERMINAL_JOBS = 150;
export const TOMBSTONE_TTL_MS = 30_000;
export const PROGRESS_THROTTLE_MS = 120;

const clearedTombstones = new Map<string, number>();

export function recordTombstone(id: string, now = Date.now()): void {
  if (id) clearedTombstones.set(id, now + TOMBSTONE_TTL_MS);
}

export function deleteTombstone(id: string): void {
  clearedTombstones.delete(id);
}

export function isTombstoned(id: string, now = Date.now()): boolean {
  const exp = clearedTombstones.get(id);
  if (exp === undefined) return false;
  if (now >= exp) {
    clearedTombstones.delete(id);
    return false;
  }
  return true;
}

export function pruneTombstones(now = Date.now()): void {
  if (clearedTombstones.size < 64) return;
  for (const [id, exp] of clearedTombstones) {
    if (now >= exp) clearedTombstones.delete(id);
  }
}

export function isTerminalStatus(status: string): boolean {
  return status === 'completed' || status === 'deduped' || status === 'failed' || status === 'cancelled';
}

export function pruneAndSummarize(jobs: TransferJobDTO[]) {
  const active: TransferJobDTO[] = [];
  const terminal: TransferJobDTO[] = [];
  let totalSpeedBps = 0;
  let activeCount = 0;
  let activeDlCount = 0;
  let activeUpCount = 0;
  let activeVaultCount = 0;
  let activeOrPausedCount = 0;
  let activeOrPausedVaultCount = 0;
  let activeBytesTotal = 0;
  let activeBytesDone = 0;
  let hasFailed = false;
  let firstRunning: TransferJobDTO | undefined;
  let firstQueued: TransferJobDTO | undefined;
  for (const j of jobs) {
    if (j.status === 'running' || j.status === 'queued' || j.status === 'paused') {
      active.push(j);
      activeOrPausedCount++;
      if (j.drive === 'vault') activeOrPausedVaultCount++;
      if (j.status === 'running' || j.status === 'queued') {
        activeCount++;
        if (j.direction === 'download') activeDlCount++;
        else if (j.direction === 'upload') activeUpCount++;
        if (j.drive === 'vault') activeVaultCount++;
        activeBytesTotal += Math.max(0, j.bytes_total);
        activeBytesDone += Math.max(0, j.bytes_done);
        if (j.status === 'running' && !firstRunning) firstRunning = j;
        if (j.status === 'queued' && !firstQueued) firstQueued = j;
      }
      if (j.status === 'running') totalSpeedBps += j.speed_bps;
    } else {
      if (j.status === 'failed') hasFailed = true;
      terminal.push(j);
    }
  }
  const capped = terminal.length > MAX_TERMINAL_JOBS ? terminal.slice(0, MAX_TERMINAL_JOBS) : terminal;
  const merged = [...active, ...capped];
  const banner = firstRunning ?? firstQueued ?? merged[0];
  const activePct = activeCount > 1
    ? (activeBytesTotal > 0 ? Math.min(100, Math.round((activeBytesDone / activeBytesTotal) * 100)) : 0)
    : (banner && banner.bytes_total > 0 ? Math.min(100, Math.round((banner.bytes_done / banner.bytes_total) * 100)) : 0);
  return {
    jobs: merged,
    totalSpeedBps,
    activeCount,
    activeDlCount,
    activeUpCount,
    activeVaultCount,
    activeOrPausedCount,
    activeOrPausedVaultCount,
    hasFailed,
    activePct,
    bannerJobId: banner?.id ?? '',
    bannerJobStatus: banner?.status ?? '',
    bannerJobName: banner?.name ?? '',
    bannerJobDirection: banner?.direction ?? 'upload',
  };
}
