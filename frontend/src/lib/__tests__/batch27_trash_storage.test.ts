import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { afterEach, describe, expect, it, vi } from 'vitest';
import * as api from '../../lib/api';
import { emptyAllTrashedNodes, fetchAllNodesPaginated } from '../../features/trash/trashHelpers';
import type { NodeDTO } from '../../lib/types';

const src = (rel: string) => readFileSync(resolve(process.cwd(), 'src', rel), 'utf8');
const mkNode = (id: string): NodeDTO => ({
  id,
  parent_id: null,
  name: `${id}.bin`,
  node_type: 'file',
  mime_type: 'application/octet-stream',
  category: 'other',
  size_bytes: 1,
  zip_offset: 0,
  zip_comp_size: 0,
  zip_comp_method: 0,
  part_index: 0,
  thumb_available: false,
  is_trashed: true,
  playback_pos_sec: 0,
  created_at: 1,
  updated_at: 1,
});

describe('Batch 27 frontend trash & storage channel management UI', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('M3-H36: StorageChannelModal and TwoFactorModal put dialog role on inner ref panel and reset 2FA state', () => {
    const sc = src('features/storage/StorageChannelModal.tsx');
    expect(sc).not.toMatch(/aero-modal-backdrop[^>]*role="dialog"/);
    expect(sc).toMatch(/ref=\{dialogRef\} role="dialog" aria-modal="true" aria-labelledby="storage-channel-title"/);

    const tfa = src('features/onboarding/TwoFactorModal.tsx');
    expect(tfa).toContain("setPassword('');\n    setError(null);");
    expect(tfa).toMatch(/ref=\{dialogRef\}\s+role="dialog"\s+aria-modal="true"\s+aria-labelledby="twofa-modal-title"/);
  });

  it('M-M04: Mobile buttons use min-h-[44px] across Storage, PDF, and Transfers views', () => {
    expect(src('features/storage/StorageChannelModal.tsx')).toContain('min-h-[44px] sm:min-h-[32px]');
    expect(src('features/storage/StorageChannelModal.tsx')).toContain('min-h-[44px] sm:min-h-[38px]');
    expect(src('features/storage/EmptyDbRebuildPrompt.tsx')).toContain('min-h-[44px] sm:min-h-[34px]');
    expect(src('features/player/PdfPageCanvas.tsx')).toContain('min-h-[44px] sm:min-h-[32px]');
    expect(src('features/player/PdfViewer.tsx')).toContain('min-h-[44px] sm:min-h-[36px]');
    expect(src('features/transfers/TransferDrawer.tsx')).toContain('min-h-[44px] md:min-h-[36px]');
    expect(src('features/transfers/TransferRow.tsx')).toContain('min-h-[44px] min-w-[44px] md:min-h-[30px] md:min-w-[30px]');
  });

  it('M-M40 & M2-L14 & M-M64 & M2-M24 & M3-M22 & M2-L25: Trash guards, memoization, Set repacking, labels & breadcrumbs', () => {
    const view = src('features/trash/TrashAndRepackView.tsx');
    expect(view).toContain('deletingLockRef');
    expect(view).toContain('emptyingRef');
    expect(view).toContain('repackingIds');
    expect(view).toContain('Normal Trash ({topLevelTrashed.length})');
    expect(view).toContain('Hold to Empty Normal Trash');
    expect(view).toContain('min-h-[44px] md:min-h-0 inline-flex items-center');
    expect(view).toContain('handleOpenFolder');
    expect(view).toContain('handlePreviewFile');

    const card = src('features/trash/TrashItemCard.tsx');
    expect(card).toContain('export const TrashItemCard = memo(function TrashItemCard');
    expect(card).toContain('aria-label={`Preview ${node.name}`}');

    const vault = src('features/trash/VaultTrashSection.tsx');
    expect(vault).toContain('deletingLockRef');
    expect(vault).toContain('emptyingRef');
  });

  it('M3-M20: fetchAllNodesPaginated restarts once when total_count shifts mid-scan', async () => {
    const spy = vi.spyOn(api, 'apiRequest')
      .mockResolvedValueOnce({ items: [mkNode('a'), mkNode('b')], total_count: 3 })
      .mockResolvedValueOnce({ items: [mkNode('c')], total_count: 2 }) // drift detected -> restart
      .mockResolvedValueOnce({ items: [mkNode('a'), mkNode('c')], total_count: 2 });

    const out = await fetchAllNodesPaginated('/api/v1/nodes?drive=normal&trashed=true', 2);
    expect(spy).toHaveBeenCalledTimes(3);
    expect(out.map((n) => n.id)).toEqual(['a', 'c']);
  });

  it('M3-M21: emptyAllTrashedNodes reports exact partial deletion counts on batch failure', async () => {
    const nodes = Array.from({ length: 250 }, (_, i) => mkNode(`n${i}`));
    vi.spyOn(api, 'apiRequest')
      .mockResolvedValueOnce({ ok: true })
      .mockRejectedValueOnce(new Error('network drop'));

    const res = await emptyAllTrashedNodes('normal', nodes);
    expect(res.deletedCount).toBe(200);
    expect(res.failedCount).toBe(50);
    expect(res.error).toBeInstanceOf(Error);
  });

  it('M-L12 & M3-L30: EmptyDbRebuildPrompt guards double clicks and clarifies Vault-only backups', () => {
    const code = src('features/storage/EmptyDbRebuildPrompt.tsx');
    expect(code).toContain('rebuildingRef');
    expect(code).toContain('Only Encrypted Vault backups were detected');
  });
});
