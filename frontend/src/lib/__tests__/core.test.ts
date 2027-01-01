import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { useDriveStore } from '../../stores/useDriveStore';
import { clearStreamTicketCache, fetchStreamTicket } from '../streamTickets';

const apiRequestMock = vi.fn();
vi.mock('../api', () => ({
  apiRequest: (...args: unknown[]) => apiRequestMock(...args),
  getApiBaseUrl: () => 'http://127.0.0.1:4444',
}));

function relLuminance(hex: string): number {
  const clean = hex.replace('#', '');
  const nums = [0, 2, 4].map((i) => parseInt(clean.slice(i, i + 2), 16) / 255);
  const lin = nums.map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * lin[0] + 0.7152 * lin[1] + 0.0722 * lin[2];
}

function contrastRatio(fg: string, bg: string): number {
  const l1 = relLuminance(fg);
  const l2 = relLuminance(bg);
  return (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
}

describe('useDriveStore navigation, race guard & pagination', () => {
  beforeEach(() => {
    apiRequestMock.mockReset();
    useDriveStore.setState({
      drive: 'normal',
      parentId: 'root',
      breadcrumbs: [{ id: 'root', name: 'Normal Drive' }],
      category: 'all',
      searchQuery: '',
      items: [],
      totalCount: 0,
      hasMore: false,
      loading: false,
      loadingMore: false,
      error: null,
    });
  });

  it('clears searchQuery on openFolder and resets parentId on setDrive', () => {
    useDriveStore.getState().setSearchQuery('invoice');
    useDriveStore.getState().openFolder('fld-1', 'Docs');
    expect(useDriveStore.getState().searchQuery).toBe('');
    expect(useDriveStore.getState().parentId).toBe('fld-1');

    useDriveStore.getState().setDrive('vault');
    expect(useDriveStore.getState().parentId).toBe('vault_root');
  });

  it('drops stale fetchNodes responses and supports deduplicated loadMore', async () => {
    let resolveFirst!: (val: unknown) => void;
    const firstPromise = new Promise((r) => { resolveFirst = r; });
    apiRequestMock
      .mockImplementationOnce(() => firstPromise)
      .mockResolvedValueOnce({ items: [{ id: 'n1', name: 'a.txt' }], total_count: 2 })
      .mockResolvedValueOnce({ items: [{ id: 'n1', name: 'a.txt' }, { id: 'n2', name: 'b.txt' }], total_count: 2 });

    const p1 = useDriveStore.getState().fetchNodes();
    const p2 = useDriveStore.getState().fetchNodes();
    await p2;
    resolveFirst({ items: [{ id: 'stale', name: 'stale.txt' }], total_count: 1 });
    await p1;

    expect(useDriveStore.getState().items.map((i) => i.id)).toEqual(['n1']);
    expect(useDriveStore.getState().hasMore).toBe(true);

    await useDriveStore.getState().loadMore();
    expect(useDriveStore.getState().items.map((i) => i.id)).toEqual(['n1', 'n2']);
    expect(useDriveStore.getState().hasMore).toBe(false);
  });
});

describe('tokens.css WCAG AA contrast', () => {
  it('maintains >= 4.5:1 contrast for key dark and light theme tokens', () => {
    const css = readFileSync(resolve(__dirname, '../../styles/tokens-themes.css'), 'utf8');
    const blocks = css.split('[data-theme="light"]');
    const parseVars = (block: string) => {
      const out: Record<string, string> = {};
      for (const m of block.matchAll(/(--[a-z0-9-]+)\s*:\s*(#[0-9a-fA-F]{6})/g)) {
        out[m[1]] = m[2];
      }
      return out;
    };
    const dark = parseVars(blocks[0] ?? '');
    const light = parseVars(blocks[1] ?? '');
    for (const token of ['--text-muted', '--accent-drive', '--accent-vault', '--status-warn']) {
      expect(contrastRatio(dark[token], dark['--bg-canvas'])).toBeGreaterThanOrEqual(4.5);
      expect(contrastRatio(light[token], light['--bg-canvas'])).toBeGreaterThanOrEqual(4.5);
    }
  });
});

describe('streamTickets cache', () => {
  it('reuses cached ticket within TTL without duplicate API calls', async () => {
    clearStreamTicketCache();
    apiRequestMock.mockReset();
    apiRequestMock.mockResolvedValue({
      ticket: 'abc.123',
      expires_at: Math.floor(Date.now() / 1000) + 300,
    });
    const t1 = await fetchStreamTicket('normal', 'node-1');
    const t2 = await fetchStreamTicket('normal', 'node-1');
    expect(t1).toBe('abc.123');
    expect(t2).toBe('abc.123');
    expect(apiRequestMock).toHaveBeenCalledTimes(1);
  });
});
