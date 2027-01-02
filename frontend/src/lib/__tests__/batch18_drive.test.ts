import { beforeEach, describe, expect, it, vi } from 'vitest';
import { computeKeyboardNavNextIndex } from '../../hooks/useDriveKeyboardNav';
import { pasteClipboardNodes, type DriveClipboard } from '../../features/drive/drivePaste';
import { useDriveStore } from '../../stores/useDriveStore';

describe('Batch 18 drive grid, keyboard nav, and clipboard', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    useDriveStore.setState({ drive: 'normal', parentId: 'target_dir', items: [] });
  });

  it('M-H27: ArrowDown/ArrowUp steps by folderCols in the folders section and fileCols in files', () => {
    // 6 folders at 3 cols/row, then 10 files at 5 cols/row (total 16)
    expect(computeKeyboardNavNextIndex('ArrowDown', 1, 16, 5, 6, 3)).toBe(4);
    expect(computeKeyboardNavNextIndex('ArrowUp', 4, 16, 5, 6, 3)).toBe(1);
    expect(computeKeyboardNavNextIndex('ArrowDown', 6, 16, 5, 6, 3)).toBe(11);
    expect(computeKeyboardNavNextIndex('ArrowUp', 11, 16, 5, 6, 3)).toBe(6);
  });

  it('M-M55: copy-paste keeps clipboard intact for repeated pastes', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(JSON.stringify({ ok: true }), { status: 200 }));
    const clearClipboard = vi.fn();
    const clearSelection = vi.fn();
    const showToast = vi.fn();
    const refresh = vi.fn().mockResolvedValue(undefined);
    const clipboard: DriveClipboard = { mode: 'copy', ids: ['a', 'b'], drive: 'normal', sourceParentId: 'src' };

    await pasteClipboardNodes({ clipboard, clearClipboard, clearSelection, showToast, refresh });

    expect(clearClipboard).not.toHaveBeenCalled();
    expect(clearSelection).toHaveBeenCalledTimes(1);
    expect(refresh).toHaveBeenCalledTimes(1);
  });

  it('M-M59: partial cut failure retains only failedIds in clipboard', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
      const url = String(input);
      if (url.endsWith('/ok_id')) return Promise.resolve(new Response(JSON.stringify({ ok: true }), { status: 200 }));
      return Promise.resolve(new Response(JSON.stringify({ error: 'Network error' }), { status: 500 }));
    });
    const clearClipboard = vi.fn();
    const updateClipboard = vi.fn();
    const clearSelection = vi.fn();
    const showToast = vi.fn();
    const refresh = vi.fn().mockResolvedValue(undefined);
    const clipboard: DriveClipboard = { mode: 'cut', ids: ['ok_id', 'bad_id'], drive: 'normal', sourceParentId: 'src' };

    await pasteClipboardNodes({ clipboard, clearClipboard, updateClipboard, clearSelection, showToast, refresh });

    expect(clearClipboard).not.toHaveBeenCalled();
    expect(updateClipboard).toHaveBeenCalledWith({ ...clipboard, ids: ['bad_id'] });
    expect(clearSelection).toHaveBeenCalledTimes(1);
  });
});
