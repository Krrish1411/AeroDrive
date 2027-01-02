import { beforeEach, describe, expect, it, vi } from 'vitest';
import { useDriveStore } from '../../stores/useDriveStore';
import { useVaultStore } from '../../stores/useVaultStore';
import type { NodeDTO } from '../types';

const mockNode = (id: string, name: string): NodeDTO => ({
  id,
  parent_id: 'vault_root',
  name,
  node_type: 'file',
  size_bytes: 1024,
  mime_type: 'text/plain',
  category: 'doc',
  zip_offset: 0,
  zip_comp_size: 0,
  zip_comp_method: 0,
  part_index: 0,
  thumb_available: false,
  playback_pos_sec: 0,
  is_trashed: false,
  created_at: 1,
  updated_at: 1,
});

describe('Batch 17 vault UI and lock safety', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    useDriveStore.setState({
      drive: 'normal',
      items: [],
      totalCount: 0,
      hasMore: false,
      selectedIds: [],
      stats: null,
      clipboard: null,
    });
    useVaultStore.setState({
      initialized: true,
      unlocked: false,
      autoLockSec: 120,
      remainingSec: 120,
      pendingLockAfterTransfers: false,
    });
  });

  it('M-H25: clears decrypted Vault nodes, selection, stats, and clipboard when Vault locks', () => {
    useDriveStore.setState({
      drive: 'vault',
      items: [mockNode('v1', 'secret.txt')],
      totalCount: 1,
      hasMore: true,
      selectedIds: ['v1'],
      stats: {
        total_files: 1,
        total_folders: 0,
        total_bytes: 1024,
        trash_bytes: 0,
        dead_bytes: 0,
        dedup_saved_bytes: 0,
        by_category: {},
        counts_by_category: {},
      },
      clipboard: { mode: 'copy', drive: 'vault', ids: ['v1'] },
    });
    useVaultStore.getState().markUnlocked(60);

    useVaultStore.getState().markLocked();

    const st = useDriveStore.getState();
    expect(useVaultStore.getState().unlocked).toBe(false);
    expect(st.items).toEqual([]);
    expect(st.totalCount).toBe(0);
    expect(st.hasMore).toBe(false);
    expect(st.selectedIds).toEqual([]);
    expect(st.stats).toBeNull();
    expect(st.clipboard).toBeNull();
  });

  it('M-H25: preserves Normal Drive nodes when Vault locks in background', () => {
    const normalNode = { ...mockNode('n1', 'public.txt'), parent_id: 'root' };
    useDriveStore.setState({
      drive: 'normal',
      items: [normalNode],
      totalCount: 1,
      selectedIds: ['n1'],
      clipboard: { mode: 'copy', drive: 'vault', ids: ['v1'] },
    });

    useVaultStore.getState().markLocked();

    const st = useDriveStore.getState();
    expect(st.items).toHaveLength(1);
    expect(st.items[0]?.id).toBe('n1');
    expect(st.selectedIds).toEqual(['n1']);
    expect(st.clipboard).toBeNull();
  });

  it('M2-M66: deduplicates concurrent useVaultStore.lockNow calls with an in-flight guard', async () => {
    let resolveFetch!: () => void;
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation(
      () =>
        new Promise<Response>((resolve) => {
          resolveFetch = () =>
            resolve(new Response(JSON.stringify({ locked: true }), { status: 200 }));
        })
    );

    useVaultStore.getState().markUnlocked(60);
    const p1 = useVaultStore.getState().lockNow(false);
    const p2 = useVaultStore.getState().lockNow(false);
    expect(p1).toBe(p2);
    expect(fetchSpy).toHaveBeenCalledTimes(1);

    resolveFetch();
    await Promise.all([p1, p2]);
    expect(useVaultStore.getState().unlocked).toBe(false);
  });
});
