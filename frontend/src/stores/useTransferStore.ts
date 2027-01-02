import { create } from 'zustand';
import { markUploadJobCancelled } from '../lib/uploadRunner';
import type { TransferJobDTO } from '../lib/types';

const MAX_TERMINAL_JOBS = 150;
const TOMBSTONE_TTL_MS = 30_000;
const PROGRESS_THROTTLE_MS = 120;
const clearedTombstones = new Map<string, number>();
const pendingProgress = new Map<string, Record<string, unknown>>();
let progressFlushTimer: number | null = null;

function recordTombstone(id: string, now = Date.now()): void {
  if (id) clearedTombstones.set(id, now + TOMBSTONE_TTL_MS);
}

function isTombstoned(id: string, now = Date.now()): boolean {
  const exp = clearedTombstones.get(id);
  if (exp === undefined) return false;
  if (now >= exp) {
    clearedTombstones.delete(id);
    return false;
  }
  return true;
}

function pruneTombstones(now = Date.now()): void {
  if (clearedTombstones.size < 64) return;
  for (const [id, exp] of clearedTombstones) {
    if (now >= exp) clearedTombstones.delete(id);
  }
}

function pruneAndSummarize(jobs: TransferJobDTO[]) {
  const active: TransferJobDTO[] = [];
  const terminal: TransferJobDTO[] = [];
  let totalSpeedBps = 0;
  let activeCount = 0;
  let activeVaultCount = 0;
  let activeOrPausedCount = 0;
  let activeOrPausedVaultCount = 0;
  let activeBytesTotal = 0;
  let activeBytesDone = 0;
  let firstRunning: TransferJobDTO | undefined;
  let firstQueued: TransferJobDTO | undefined;
  for (const j of jobs) {
    if (j.status === 'running' || j.status === 'queued' || j.status === 'paused') {
      active.push(j);
      activeOrPausedCount++;
      if (j.drive === 'vault') activeOrPausedVaultCount++;
      if (j.status === 'running' || j.status === 'queued') {
        activeCount++;
        if (j.drive === 'vault') activeVaultCount++;
        activeBytesTotal += Math.max(0, j.bytes_total);
        activeBytesDone += Math.max(0, j.bytes_done);
        if (j.status === 'running' && !firstRunning) firstRunning = j;
        if (j.status === 'queued' && !firstQueued) firstQueued = j;
      }
      if (j.status === 'running') totalSpeedBps += j.speed_bps;
    } else {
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
    activeVaultCount,
    activeOrPausedCount,
    activeOrPausedVaultCount,
    activePct,
    bannerJobId: banner?.id ?? '',
    bannerJobStatus: banner?.status ?? '',
    bannerJobName: banner?.name ?? '',
    bannerJobDirection: banner?.direction ?? 'upload',
  };
}

interface TransferState {
  jobs: TransferJobDTO[];
  ramUsedMB: number;
  ramCapMB: number;
  totalSpeedBps: number;
  activeCount: number;
  activeVaultCount: number;
  activeOrPausedCount: number;
  activeOrPausedVaultCount: number;
  activePct: number;
  bannerJobId: string;
  bannerJobStatus: string;
  bannerJobName: string;
  bannerJobDirection: TransferJobDTO['direction'];
  activeBotCount: number;
  floodWaitSec: number;
  queuePaused: boolean;
  setRamUsedMB: (mb: number) => void;
  setRamCapMB: (mb: number) => void;
  setActiveBotCount: (count: number) => void;
  setFloodWaitSec: (sec: number) => void;
  setQueuePaused: (paused: boolean) => void;
  upsertProgress: (payload: Record<string, unknown>) => void;
  addJob: (job: TransferJobDTO) => void;
  updateJobStatus: (id: string, status: TransferJobDTO['status'], errorMsg?: string, force?: boolean) => void;
  pauseAllActive: (reason?: string) => void;
  clearCompleted: () => void;
  clearAll: () => void;
}

export const useTransferStore = create<TransferState>((set) => {
  const applyProgressBatch = (batch: Record<string, unknown>[]) =>
    set((state) => {
      if (batch.length === 0) return state;
      const nextJobs = [...state.jobs];
      const idxById = new Map<string, number>();
      for (let i = 0; i < nextJobs.length; i++) idxById.set(nextJobs[i].id, i);
      let ramUsedMB = state.ramUsedMB;
      const nowMs = Date.now();
      pruneTombstones(nowMs);
      for (const payload of batch) {
        const id = String(payload.job_id ?? '');
        if (!id) continue;
        const hasBytesDone = typeof payload.bytes_done === 'number' && Number.isFinite(payload.bytes_done);
        const hasBytesTotal = typeof payload.bytes_total === 'number' && Number.isFinite(payload.bytes_total);
        const bytesDone = hasBytesDone ? Number(payload.bytes_done) : 0;
        const bytesTotal = hasBytesTotal ? Number(payload.bytes_total) : 0;
        const speedBps = Number(payload.speed_bps ?? 0);
        const incomingStatus = (payload.status as TransferJobDTO['status']) ?? 'running';
        const incomingPhase = typeof payload.phase === 'string' ? payload.phase : undefined;
        const errorMsg = typeof payload.error_msg === 'string' ? payload.error_msg : typeof payload.error === 'string' ? payload.error : undefined;
        const partsDone = typeof payload.parts_done === 'number' ? payload.parts_done : undefined;
        const partsTotal = typeof payload.parts_total === 'number' ? payload.parts_total : undefined;
        const incomingNodeId = typeof payload.node_id === 'string' && payload.node_id ? payload.node_id : undefined;
        const existingIdx = idxById.get(id) ?? -1;
        if (existingIdx < 0 && (incomingStatus === 'running' || incomingStatus === 'queued' || incomingStatus === 'paused') && isTombstoned(id, nowMs)) continue;
        if (existingIdx >= 0) {
          const j = nextJobs[existingIdx];
          const isExistingTerminal =
            j.status === 'cancelled' || j.status === 'completed' || j.status === 'deduped' || j.status === 'failed';
          const isIncomingTerminal =
            incomingStatus === 'cancelled' || incomingStatus === 'completed' || incomingStatus === 'deduped' || incomingStatus === 'failed';
          const nextStatus =
            j.status === 'cancelled'
              ? 'cancelled'
              : isExistingTerminal && !isIncomingTerminal
                ? j.status
                : incomingStatus;
          const keepTerminal = isExistingTerminal && nextStatus === j.status;
          const nextBytesDone = nextStatus === 'cancelled' || keepTerminal ? Math.max(j.bytes_done, hasBytesDone ? bytesDone : 0) : hasBytesDone ? bytesDone : j.bytes_done;
          nextJobs[existingIdx] = { ...j, id, node_id: incomingNodeId ?? j.node_id, bytes_done: nextBytesDone, bytes_total: hasBytesTotal && Number(payload.bytes_total) > 0 ? Number(payload.bytes_total) : j.bytes_total, speed_bps: nextStatus === 'cancelled' || keepTerminal ? 0 : speedBps, parts_done: partsDone ?? j.parts_done, parts_total: partsTotal ?? j.parts_total, status: nextStatus, phase: keepTerminal ? j.phase : incomingPhase ?? j.phase, error_msg: errorMsg ?? (nextStatus === 'failed' ? j.error_msg : undefined), updated_at: nowMs };
        } else {
          // Ignore status-only control frames for unknown job IDs to avoid phantom normal/upload entries.
          if (typeof payload.direction !== 'string' || typeof payload.name !== 'string' || payload.name === '') {
            continue;
          }
          nextJobs.unshift({ id, node_id: incomingNodeId, name: payload.name, drive: payload.drive === 'vault' ? 'vault' : 'normal', direction: payload.direction === 'download' ? 'download' : payload.direction === 'repack' ? 'repack' : 'upload', bytes_done: bytesDone, bytes_total: bytesTotal, speed_bps: speedBps, parts_done: Number(payload.parts_done ?? 0), parts_total: Number(payload.parts_total ?? 0), status: incomingStatus, phase: incomingPhase, error_msg: errorMsg, updated_at: nowMs });
          for (let i = 0; i < nextJobs.length; i++) idxById.set(nextJobs[i].id, i);
        }
        if (typeof payload.ram_used_bytes === 'number') ramUsedMB = Math.round(payload.ram_used_bytes / (1024 * 1024));
      }
      return { ...pruneAndSummarize(nextJobs), ramUsedMB };
    });

  const flushPending = () => {
    if (progressFlushTimer !== null) { window.clearTimeout(progressFlushTimer); progressFlushTimer = null; }
    if (pendingProgress.size === 0) return;
    const batch = Array.from(pendingProgress.values());
    pendingProgress.clear();
    applyProgressBatch(batch);
  };

  return ({
  jobs: [],
  ramUsedMB: 0,
  ramCapMB: 256,
  totalSpeedBps: 0,
  activeCount: 0,
  activeVaultCount: 0,
  activeOrPausedCount: 0,
  activeOrPausedVaultCount: 0,
  activePct: 0,
  bannerJobId: '',
  bannerJobStatus: '',
  bannerJobName: '',
  bannerJobDirection: 'upload',
  activeBotCount: 0,
  floodWaitSec: 0,
  queuePaused: false,

  setRamUsedMB: (ramUsedMB) => set({ ramUsedMB }),
  setRamCapMB: (ramCapMB) => set({ ramCapMB }),
  setActiveBotCount: (activeBotCount) => set({ activeBotCount }),
  setFloodWaitSec: (floodWaitSec) => set({ floodWaitSec }),
  setQueuePaused: (queuePaused) => set({ queuePaused }),

  upsertProgress: (payload) => {
    const id = String(payload.job_id ?? '');
    if (!id) return;
    const st = String(payload.status ?? 'running');
    const isTerminal = st === 'completed' || st === 'deduped' || st === 'failed' || st === 'cancelled' || st === 'paused';
    pendingProgress.set(id, payload);
    if (isTerminal) { flushPending(); return; }
    if (progressFlushTimer === null) {
      progressFlushTimer = window.setTimeout(flushPending, PROGRESS_THROTTLE_MS);
    }
  },

  addJob: (job) =>
    set((state) => {
      if (state.jobs.some((j) => j.id === job.id)) return state;
      return pruneAndSummarize([{ ...job, updated_at: job.updated_at ?? Date.now() }, ...state.jobs]);
    }),

  updateJobStatus: (id, status, errorMsg, force = false) => {
    if (force) {
      clearedTombstones.delete(id);
    } else if (status === 'cancelled') {
      markUploadJobCancelled(id);
      recordTombstone(id);
    }
    set((state) => {
      const jobs = state.jobs.map((j) => {
        if (j.id !== id) return j;
        if (!force && j.status === 'cancelled' && status !== 'cancelled') return j;
        return {
          ...j,
          status,
          error_msg: errorMsg ?? (status === 'failed' ? j.error_msg : undefined),
          speed_bps: status === 'running' ? j.speed_bps : 0,
          bytes_done:
            status === 'completed' || status === 'deduped'
              ? j.bytes_total
              : status === 'cancelled'
                ? Math.max(j.bytes_done, 0)
                : j.bytes_done,
          parts_done: status === 'completed' || status === 'deduped' ? Math.max(1, j.parts_total) : j.parts_done,
          updated_at: Date.now(),
        };
      });
      return pruneAndSummarize(jobs);
    });
  },

  pauseAllActive: (reason = 'Paused — background time limit reached. Reopen to resume.') =>
    set((state) => {
      const now = Date.now();
      let changed = false;
      const jobs = state.jobs.map((j) => {
        if (j.status !== 'running' && j.status !== 'queued') return j;
        changed = true;
        return { ...j, status: 'paused' as const, speed_bps: 0, error_msg: reason, updated_at: now };
      });
      if (!changed && state.queuePaused) return state;
      return { ...pruneAndSummarize(jobs), queuePaused: true };
    }),

  clearCompleted: () =>
    set((state) => {
      const now = Date.now();
      for (const j of state.jobs) {
        if (j.status !== 'running' && j.status !== 'queued' && j.status !== 'paused') {
          pendingProgress.delete(j.id);
          if (j.status === 'cancelled') recordTombstone(j.id, now);
        }
      }
      if (pendingProgress.size === 0 && progressFlushTimer !== null) {
        window.clearTimeout(progressFlushTimer);
        progressFlushTimer = null;
      }
      return pruneAndSummarize(
        state.jobs.filter((j) => j.status === 'running' || j.status === 'queued' || j.status === 'paused')
      );
    }),

  clearAll: () =>
    set((state) => {
      const now = Date.now();
      pendingProgress.clear();
      if (progressFlushTimer !== null) {
        window.clearTimeout(progressFlushTimer);
        progressFlushTimer = null;
      }
      for (const j of state.jobs) {
        if (j.status === 'cancelled') recordTombstone(j.id, now);
      }
      return { jobs: [], totalSpeedBps: 0, activeCount: 0, activeVaultCount: 0, activeOrPausedCount: 0, activeOrPausedVaultCount: 0, activePct: 0, bannerJobId: '', bannerJobStatus: '', bannerJobName: '', bannerJobDirection: 'upload' };
    }),
  });
});
