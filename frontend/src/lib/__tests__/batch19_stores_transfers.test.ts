import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '../api';
import * as api from '../api';
import { cancelNativeUpload, SafTransfer } from '../download';
import { useDriveStore } from '../../stores/useDriveStore';
import { useTransferStore } from '../../stores/useTransferStore';
import { useVaultStore } from '../../stores/useVaultStore';
import { useUiStore } from '../../stores/useUiStore';

const src = (rel: string) => readFileSync(resolve(process.cwd(), 'src', rel), 'utf8');

describe('Batch 19 frontend stores & transfers drawer/queue', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    Object.defineProperty(globalThis, 'window', {
      configurable: true,
      value: {
        setTimeout: globalThis.setTimeout.bind(globalThis),
        clearTimeout: globalThis.clearTimeout.bind(globalThis),
        dispatchEvent: vi.fn(),
        CustomEvent: class { constructor(public type: string, public detail?: unknown) {} },
      },
    });
    useTransferStore.getState().clearAll();
    useDriveStore.setState({
      drive: 'normal',
      parentId: 'root',
      breadcrumbs: [{ id: 'root', name: 'Normal Drive' }],
      category: 'all',
      searchQuery: '',
      items: [],
      totalCount: 0,
      hasMore: false,
      stats: null,
      loading: false,
      loadingMore: false,
      error: null,
      selectedIds: [],
      clipboard: null,
    });
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
    Reflect.deleteProperty(globalThis, 'window');
  });

  it('M-H22: invalidates stale in-flight fetchNodes/fetchStats on drive switch and vault lock', async () => {
    let resolveVaultNodes!: (v: unknown) => void;
    let resolveVaultStats!: (v: unknown) => void;
    vi.spyOn(api, 'apiRequest').mockImplementation((url: string) => {
      if (url.startsWith('/api/v1/nodes')) {
        return new Promise((res) => { resolveVaultNodes = res; });
      }
      return new Promise((res) => { resolveVaultStats = res; });
    });

    useDriveStore.setState({ drive: 'vault', parentId: 'vault_root' });
    const nodesP = useDriveStore.getState().fetchNodes();
    const statsP = useDriveStore.getState().fetchStats();

    // Switch back to normal drive before vault response resolves
    useDriveStore.getState().setDrive('normal');
    expect(useDriveStore.getState().loading).toBe(false);

    resolveVaultNodes({
      items: [{ id: 'v1', name: 'secret.pdf', is_folder: false, size_bytes: 10, mime_type: 'application/pdf' }],
      total_count: 1,
    });
    resolveVaultStats({ used_bytes: 10, file_count: 1 });
    await Promise.all([nodesP, statsP]);

    expect(useDriveStore.getState().items).toEqual([]);
    expect(useDriveStore.getState().stats).toBeNull();
  });

  it('M-H22: clearVaultNodes invalidates in-flight vault fetch and clears loading flags', async () => {
    let resolveReq!: (v: unknown) => void;
    vi.spyOn(api, 'apiRequest').mockImplementation(
      () => new Promise((res) => { resolveReq = res; })
    );

    useDriveStore.setState({ drive: 'vault', parentId: 'vault_root' });
    const p = useDriveStore.getState().fetchNodes();
    useDriveStore.getState().clearVaultNodes();
    expect(useDriveStore.getState().loading).toBe(false);

    resolveReq({ items: [{ id: 'v2', name: 'leaked.txt', is_folder: false, size_bytes: 5 }], total_count: 1 });
    await p;
    expect(useDriveStore.getState().items).toEqual([]);
  });

  it('M-L39: openFolder does not push duplicate consecutive breadcrumbs', () => {
    useDriveStore.getState().openFolder('f1', 'Photos');
    useDriveStore.getState().openFolder('f1', 'Photos');
    expect(useDriveStore.getState().breadcrumbs).toEqual([
      { id: 'root', name: 'Normal Drive' },
      { id: 'f1', name: 'Photos' },
    ]);
  });

  it('M-H41: declares cancelNativeUpload and wires it in TransferDrawer for saf- uploads', async () => {
    const drawerSrc = src('features/transfers/TransferDrawer.tsx');
    expect(drawerSrc).toContain('cancelNativeUpload');
    expect(drawerSrc).toContain("id.startsWith('saf-')");

    const downloadSrc = src('lib/download.ts');
    expect(downloadSrc).toContain('cancelUpload(opts: { jobId: string }): Promise<{ cancelled: boolean }>;');
    expect(typeof cancelNativeUpload).toBe('function');
    expect(typeof SafTransfer.cancelUpload).toBe('function');
  });

  it('M-H49 & M3-M37: TransferRow exposes progressbar ARIA, filename button labels, and preserves PAUSED offline', () => {
    const rowSrc = src('features/transfers/TransferRow.tsx');
    expect(rowSrc).toContain('role="progressbar"');
    expect(rowSrc).toContain('aria-valuenow={pct}');
    expect(rowSrc).toContain('aria-valuemin={0}');
    expect(rowSrc).toContain('aria-valuemax={100}');
    expect(rowSrc).toContain('aria-label={`Pause ${job.name}`}');
    expect(rowSrc).toContain('aria-label={`Resume ${job.name}`}');
    expect(rowSrc).toContain('aria-label={`Cancel ${job.name}`}');
    expect(rowSrc).toContain("const isActive = job.status === 'running' || job.status === 'queued';");
  });

  it('M-M39, M-M76 & M2-M44: TransferDrawer guards stale rollbacks, adds live region, Clear Done, and skips minimized sort', () => {
    const drawerSrc = src('features/transfers/TransferDrawer.tsx');
    expect(drawerSrc).toContain('actionSeqRef.current.get(id) === seq');
    expect(drawerSrc).toContain('role="status" aria-live="polite"');
    expect(drawerSrc).toContain('Clear Done');
    expect(drawerSrc).toContain('disabled={!hasClearable}');
    expect(drawerSrc).toContain('const listExpanded = isFullHeight || !transferWidgetMinimized;');
    expect(drawerSrc).toContain('{listExpanded && (');
  });

  it('M3-H22: batch-inserts 120 new jobs in order without O(N^2) unshift/rebuild', () => {
    const store = useTransferStore.getState();
    for (let i = 0; i < 120; i++) {
      store.upsertProgress({
        job_id: `bulk-${i}`,
        name: `file-${i}.bin`,
        direction: i % 2 === 0 ? 'upload' : 'download',
        drive: 'normal',
        bytes_done: 100,
        bytes_total: 1000,
        speed_bps: 50,
        status: 'running',
        ram_used_bytes: 100 * 1024, // < 512 KB -> should floor to 1 MB (M3-M65)
      });
    }
    vi.advanceTimersByTime(150);
    const next = useTransferStore.getState();
    expect(next.jobs).toHaveLength(120);
    expect(next.activeDlCount).toBe(60);
    expect(next.activeUpCount).toBe(60);
    expect(next.ramUsedMB).toBe(1);
    expect(next.jobs[0]?.id).toBe('bulk-119');
    expect(next.jobs[119]?.id).toBe('bulk-0');
  });

  it('M2-M58: updateJobStatus(paused) clears buffered running progress frame', () => {
    const store = useTransferStore.getState();
    store.addJob({
      id: 'job-p',
      name: 'a.bin',
      drive: 'normal',
      direction: 'upload',
      bytes_done: 100,
      bytes_total: 1000,
      speed_bps: 50,
      parts_done: 0,
      parts_total: 1,
      status: 'running',
    });
    store.upsertProgress({ job_id: 'job-p', status: 'running', bytes_done: 250, speed_bps: 100 });
    store.updateJobStatus('job-p', 'paused');
    vi.advanceTimersByTime(150);
    expect(useTransferStore.getState().jobs.find((j) => j.id === 'job-p')?.status).toBe('paused');
  });

  it('M3-M64: clearAll resets queuePaused/floodWaitSec/ramUsedMB and tombstones active jobs', () => {
    const store = useTransferStore.getState();
    store.addJob({
      id: 'ghost-1',
      name: 'ghost.bin',
      drive: 'normal',
      direction: 'upload',
      bytes_done: 50,
      bytes_total: 500,
      speed_bps: 10,
      parts_done: 0,
      parts_total: 1,
      status: 'running',
    });
    store.setQueuePaused(true);
    store.setFloodWaitSec(15);
    store.setRamUsedMB(64);
    store.clearAll();

    const cleared = useTransferStore.getState();
    expect(cleared.queuePaused).toBe(false);
    expect(cleared.floodWaitSec).toBe(0);
    expect(cleared.ramUsedMB).toBe(0);

    // Late running frame must be ignored by tombstone
    cleared.upsertProgress({ job_id: 'ghost-1', name: 'ghost.bin', direction: 'upload', status: 'running', bytes_done: 100, bytes_total: 500 });
    vi.advanceTimersByTime(150);
    expect(useTransferStore.getState().jobs).toHaveLength(0);
  });

  it('M3-M65: shallow-merges queued progress payloads so slim status frames keep bytes_done/speed_bps', () => {
    const store = useTransferStore.getState();
    store.addJob({
      id: 'merge-1',
      name: 'merge.bin',
      drive: 'normal',
      direction: 'upload',
      bytes_done: 0,
      bytes_total: 1000,
      speed_bps: 0,
      parts_done: 0,
      parts_total: 1,
      status: 'paused',
    });
    store.upsertProgress({ job_id: 'merge-1', bytes_done: 400, speed_bps: 200, node_id: 'n-9', status: 'running' });
    store.upsertProgress({ job_id: 'merge-1', status: 'running' });
    vi.advanceTimersByTime(150);
    const job = useTransferStore.getState().jobs.find((j) => j.id === 'merge-1');
    expect(job?.status).toBe('running');
    expect(job?.bytes_done).toBe(400);
    expect(job?.speed_bps).toBe(200);
    expect(job?.node_id).toBe('n-9');
  });

  it('M-M31: lockNow(true) chains behind an in-flight non-force lockNow(false)', async () => {
    const calls: boolean[] = [];
    let resolveFirst!: () => void;
    let rejectFirst!: (err: unknown) => void;
    vi.spyOn(api, 'apiRequest').mockImplementation((_url: string, init?: RequestInit) => {
      const body = JSON.parse(String(init?.body ?? '{}')) as { force_cancel?: boolean };
      calls.push(Boolean(body.force_cancel));
      if (calls.length === 1) {
        return new Promise<never>((res, rej) => {
          resolveFirst = () => res(undefined as never);
          rejectFirst = rej;
        });
      }
      return Promise.resolve({ locked: true });
    });

    useVaultStore.setState({ unlocked: true, pendingLockAfterTransfers: false });
    const p1 = useVaultStore.getState().lockNow(false);
    const p2 = useVaultStore.getState().lockNow(true);
    rejectFirst(new ApiError(409, 'VAULT_TRANSFER_ACTIVE', 'Transfer active'));
    void resolveFirst;
    await Promise.all([p1, p2]);

    expect(calls).toEqual([false, true]);
    expect(useVaultStore.getState().unlocked).toBe(false);
  });

  it('M2-L21: useUiStore deduplicates alternating error toasts via recent map and deterministic network id', () => {
    const uiSrc = src('stores/useUiStore.ts');
    expect(uiSrc).toContain('recentToasts = new Map<string, number>()');
    expect(uiSrc).toContain('aerodrive-network-error');
    useUiStore.getState().showToast('Failed to load files', { type: 'error' });
    useUiStore.getState().showToast('Cannot reach AeroDrive engine', { type: 'error' });
    useUiStore.getState().showToast('Failed to load files', { type: 'error' });
    expect(useUiStore.getState().toast).toBe('Cannot reach AeroDrive engine');
  });
});
