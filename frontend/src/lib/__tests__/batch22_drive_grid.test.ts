import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '../api';
import { moveDroppedNodes, pasteClipboardNodes } from '../../features/drive/drivePaste';
import { useDriveStore } from '../../stores/useDriveStore';

const src = (rel: string) => readFileSync(resolve(process.cwd(), 'src', rel), 'utf8');

describe('Batch 22 frontend drive explorer — core grid, cards & navigation', () => {
  beforeEach(() => {
    useDriveStore.setState({
      drive: 'normal',
      parentId: 'target-folder',
      items: [],
      selectedIds: ['n1', 'n2'],
      clipboard: { mode: 'cut', ids: ['n1', 'n2'], drive: 'normal', sourceParentId: 'src-folder' },
    });
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('M-H36: pasteClipboardNodes blocks concurrent re-entrant paste calls', async () => {
    let resolveCopy!: () => void;
    const apiSpy = vi.spyOn(api, 'apiRequest').mockImplementation(
      () => new Promise((res) => { resolveCopy = () => res({ copied: 1 }); })
    );
    const baseOpts = {
      clipboard: { mode: 'copy' as const, ids: ['n1'], drive: 'normal' as const },
      clearClipboard: vi.fn(),
      clearSelection: vi.fn(),
      showToast: vi.fn(),
      refresh: vi.fn().mockResolvedValue(undefined),
    };
    const p1 = pasteClipboardNodes(baseOpts);
    const p2 = pasteClipboardNodes(baseOpts);
    expect(apiSpy).toHaveBeenCalledTimes(1);
    resolveCopy();
    await Promise.all([p1, p2]);
    expect(apiSpy).toHaveBeenCalledTimes(1);
  });

  it('M3-H20: moveDroppedNodes runs sequentially and removes moved IDs from cut clipboard', async () => {
    const order: string[] = [];
    vi.spyOn(api, 'apiRequest').mockImplementation(async (url: string) => {
      order.push(`start:${url}`);
      await Promise.resolve();
      order.push(`end:${url}`);
      if (url.endsWith('/n2')) throw new Error('move_failed');
      return { ok: true };
    });

    const clearSelection = vi.fn();
    const refresh = vi.fn().mockResolvedValue(undefined);
    const showToast = vi.fn();

    await moveDroppedNodes('normal', { id: 'dest', name: 'Dest' }, ['n1', 'n2', 'dest'], clearSelection, refresh, showToast);

    // Sequential: n1 finishes before n2 starts
    expect(order).toEqual([
      'start:/api/v1/nodes/n1',
      'end:/api/v1/nodes/n1',
      'start:/api/v1/nodes/n2',
      'end:/api/v1/nodes/n2',
    ]);
    // Only n2 remains in cut clipboard
    expect(useDriveStore.getState().clipboard?.ids).toEqual(['n2']);
    expect(clearSelection).toHaveBeenCalledTimes(1);
    expect(refresh).toHaveBeenCalledTimes(1);
  });

  it('M-H42: VirtualFileGrid shares rangeAnchorIdxRef with useDriveKeyboardNav', () => {
    const grid = src('features/drive/VirtualFileGrid.tsx');
    const nav = src('hooks/useDriveKeyboardNav.ts');
    expect(grid).toContain('rangeAnchorIdxRef: lastClickedIdxRef');
    expect(nav).toContain('rangeAnchorIdxRef?: MutableRefObject<number | null>;');
    expect(nav).toContain('const anchorIdxRef = rangeAnchorIdxRef ?? internalAnchorRef;');
  });

  it('M-M21 & M2-L20: CommandPalette surfaces partial search failure and stops ancestor loop on navigation change', () => {
    const code = src('features/drive/CommandPalette.tsx');
    expect(code).toContain('Showing partial results');
    expect(code).toContain('if (ctrl.signal.aborted || useDriveStore.getState().parentId !== entry.node.id) return;');
  });

  it('M-M59, M-M63, M2-L19, M2-L23 & M2-L27: VirtualFileGrid safe-area padding, memos, drive-aware Undo, online retry, single pass', () => {
    const code = src('features/drive/VirtualFileGrid.tsx');
    expect(code).toContain('pb-[calc(9.5rem+env(safe-area-inset-bottom,0px))]');
    expect(code).toContain('const cutIdSet = useMemo');
    expect(code).toContain('const dragIdSet = useMemo');
    expect(code).toContain('const folderGridStyle = useMemo');
    expect(code).toContain('if (useDriveStore.getState().drive === drive)');
    expect(code).toContain("window.addEventListener('online', onOnline)");
    expect(code).toContain('const { folders, files, orderedNodes } = useMemo');
  });

  it('M2-M33, M2-M34, M2-M36, M2-M50, M2-M52, M3-M01, M3-M34, M-L18 & M2-L28: card, menu, header & HMR guards', () => {
    const menu = src('features/drive/FileActionMenu.tsx');
    const card = src('features/drive/FileCard.tsx');
    const cardHelpers = src('features/drive/fileCardHelpers.ts');
    const row = src('features/drive/FileCardListRow.tsx');
    const shortcuts = src('features/drive/useDriveGridShortcuts.ts');
    const header = src('features/drive/DriveGridHeader.tsx');
    const pdf = src('hooks/usePdfThumbFallback.ts');

    expect(menu).toContain('const isBulk = Boolean(selectedIds && selectedIds.length > 1 && selectedIds.includes(node.id));');
    expect(cardHelpers).toContain("window.addEventListener('dragend', clearDrag)");
    expect(card).toContain('activeDraggedIds.delete(node.id)');
    expect(card).toContain('bg-elevated border-2 border-[var(--border-strong)]');
    expect(cardHelpers).toContain('import.meta.hot?.dispose');
    expect(row).toContain('aria-label={selected ? `${node.name}, selected` : node.name}');
    expect(row).toContain('bg-elevated border-2 border-[var(--border-strong)]');
    expect(row).toContain("} else if (e.key === ' ') {");
    expect(shortcuts).toContain('menuState || renameTarget || moveTargets) return;');
    expect(header).toContain('<nav aria-label="Folder path"');
    expect(header).toContain("aria-current={isLast ? 'page' : undefined}");
    expect(header).toContain('role="status" aria-live="polite"');
    expect(header).toContain('dragOverCrumbId');
    expect(pdf).toContain('import.meta.hot?.dispose');
  });
});
