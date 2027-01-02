import { create } from 'zustand';
import { apiRequest } from '../lib/api';
import { formatUserError } from '../lib/formatUserError';
import type { DriveClipboard } from '../features/drive/drivePaste';
import { useUiStore } from './useUiStore';
import type { DriveType, FileCategory, NodeDTO, StorageStatsDTO } from '../lib/types';

export interface BreadcrumbItem {
  id: string;
  name: string;
}

const PAGE_SIZE = 500;
const driveScrollOffsets = new Map<string, number>();

export function getDriveScrollOffset(key: string): number {
  return driveScrollOffsets.get(key) ?? 0;
}

export function setDriveScrollOffset(key: string, top: number): void {
  driveScrollOffsets.set(key, top);
  if (driveScrollOffsets.size > 50) {
    const oldest = driveScrollOffsets.keys().next().value;
    if (oldest !== undefined) driveScrollOffsets.delete(oldest);
  }
}

interface DriveState {
  drive: DriveType;
  parentId: string;
  breadcrumbs: BreadcrumbItem[];
  category: FileCategory;
  searchQuery: string;
  viewMode: 'grid' | 'list';
  items: NodeDTO[];
  totalCount: number;
  hasMore: boolean;
  stats: StorageStatsDTO | null;
  loading: boolean;
  loadingMore: boolean;
  error: string | null;
  selectedIds: string[];
  clipboard: DriveClipboard | null;
  setSelectedIds: (next: string[] | ((prev: string[]) => string[])) => void;
  selectAllLoaded: () => void;
  clearSelection: () => void;
  clearVaultNodes: () => void;
  setClipboard: (next: DriveClipboard | null) => void;
  setDrive: (drive: DriveType) => void;
  setCategory: (category: FileCategory) => void;
  setSearchQuery: (q: string) => void;
  setViewMode: (mode: 'grid' | 'list') => void;
  openFolder: (id: string, name: string) => void;
  navigateBreadcrumb: (index: number) => void;
  fetchNodes: (opts?: { silent?: boolean }) => Promise<void>;
  loadMore: () => Promise<void>;
  fetchStats: () => Promise<void>;
}

let latestFetchSeq = 0;
let latestStatsSeq = 0;

const rootFor = (drive: DriveType): BreadcrumbItem =>
  drive === 'vault'
    ? { id: 'vault_root', name: 'Encrypted Vault' }
    : { id: 'root', name: 'Normal Drive' };

export const useDriveStore = create<DriveState>((set, get) => ({
  drive: 'normal',
  parentId: 'root',
  breadcrumbs: [rootFor('normal')],
  category: 'all',
  searchQuery: '',
  viewMode: 'grid',
  items: [],
  totalCount: 0,
  hasMore: false,
  stats: null,
  loading: false,
  loadingMore: false,
  error: null,
  selectedIds: [],
  clipboard: null,

  setSelectedIds: (next) =>
    set((s) => ({ selectedIds: typeof next === 'function' ? next(s.selectedIds) : next })),
  selectAllLoaded: () => {
    const { items, totalCount, hasMore } = get();
    set({ selectedIds: items.map((n) => n.id) });
    if (hasMore && totalCount > items.length) {
      useUiStore.getState().showToast(
        `Selected ${items.length.toLocaleString()} loaded items of ${totalCount.toLocaleString()} — scroll down to load more before bulk actions.`
      );
    }
  },
  clearSelection: () => set({ selectedIds: [] }),
  clearVaultNodes: () => {
    latestFetchSeq++;
    latestStatsSeq++;
    set((s) => (s.drive === 'vault' ? {
      parentId: 'vault_root',
      breadcrumbs: [rootFor('vault')],
      searchQuery: '',
      category: 'all',
      items: [],
      totalCount: 0,
      hasMore: false,
      selectedIds: [],
      stats: null,
      loading: false,
      loadingMore: false,
      clipboard: s.clipboard?.drive === 'vault' ? null : s.clipboard,
    } : {
      loading: false,
      loadingMore: false,
      clipboard: s.clipboard?.drive === 'vault' ? null : s.clipboard,
    }));
  },
  setClipboard: (clipboard) => set({ clipboard }),

  setDrive: (drive) => {
    latestFetchSeq++;
    latestStatsSeq++;
    const prevDrive = get().drive;
    const root = rootFor(drive);
    set((s) => ({
      drive,
      parentId: root.id,
      breadcrumbs: [root],
      category: 'all',
      searchQuery: '',
      hasMore: false,
      loading: false,
      loadingMore: false,
      error: null,
      selectedIds: [],
      ...(prevDrive !== drive ? { items: [], totalCount: 0, stats: null } : {}),
      clipboard: prevDrive === 'vault' && drive !== 'vault' && s.clipboard?.drive === 'vault' ? null : s.clipboard,
    }));
  },

  setCategory: (category) => {
    latestFetchSeq++;
    set({ category, selectedIds: [], loading: false, loadingMore: false });
  },
  setSearchQuery: (searchQuery) => {
    latestFetchSeq++;
    set({ searchQuery, selectedIds: [], loading: false, loadingMore: false });
  },
  setViewMode: (viewMode) => set({ viewMode }),

  openFolder: (id, name) => {
    const { breadcrumbs } = get();
    if (breadcrumbs[breadcrumbs.length - 1]?.id === id) return;
    latestFetchSeq++;
    set({
      parentId: id,
      breadcrumbs: [...breadcrumbs, { id, name }],
      category: 'all',
      searchQuery: '',
      hasMore: false,
      loading: false,
      loadingMore: false,
      selectedIds: [],
    });
  },

  navigateBreadcrumb: (index) => {
    const { breadcrumbs } = get();
    const next = breadcrumbs.slice(0, index + 1);
    const tail = next[next.length - 1];
    if (!tail) return;
    latestFetchSeq++;
    set({
      parentId: tail.id,
      breadcrumbs: next,
      category: 'all',
      hasMore: false,
      loading: false,
      loadingMore: false,
      selectedIds: [],
    });
  },

  fetchNodes: async (opts) => {
    const seq = ++latestFetchSeq;
    const { drive, parentId, category, searchQuery, items: prevItems } = get();
    if (!opts?.silent) {
      set({ loading: true, loadingMore: false, error: null });
    }
    const keepLimit = opts?.silent ? Math.min(Math.max(PAGE_SIZE, prevItems.length), PAGE_SIZE * 4) : PAGE_SIZE;
    try {
      const items: NodeDTO[] = [];
      let totalCount = 0;
      const seen = new Set<string>();
      for (let offset = 0; offset < keepLimit; offset += PAGE_SIZE) {
        const chunkLimit = Math.min(PAGE_SIZE, keepLimit - offset);
        const trimmedQuery = searchQuery.trim().slice(0, 256);
        const qs = new URLSearchParams({
          drive,
          parent_id: trimmedQuery || category !== 'all' ? '' : parentId,
          category,
          q: trimmedQuery,
          limit: String(chunkLimit),
          offset: String(offset),
        });
        const res = await apiRequest<{ items: NodeDTO[]; total_count: number }>(
          `/api/v1/nodes?${qs.toString()}`
        );
        if (seq !== latestFetchSeq) return;
        const batch = res.items ?? [];
        for (const n of batch) {
          if (!seen.has(n.id)) {
            seen.add(n.id);
            items.push(n);
          }
        }
        totalCount = res.total_count ?? items.length;
        if (batch.length < chunkLimit || items.length >= totalCount) break;
      }
      const idSet = new Set(items.map((n) => n.id));
      set((s) => ({
        items,
        totalCount,
        hasMore: items.length < totalCount,
        loading: false,
        selectedIds: s.selectedIds.filter((id) => idSet.has(id)),
      }));
    } catch (err) {
      if (seq !== latestFetchSeq) return;
      set({
        loading: false,
        error: formatUserError(err, 'Failed to load files'),
      });
    }
  },

  loadMore: async () => {
    const { loading, loadingMore, hasMore, items, drive, parentId, category, searchQuery } = get();
    if (loading || loadingMore || !hasMore) return;
    const seq = latestFetchSeq;
    set({ loadingMore: true });
    try {
      const trimmedQuery = searchQuery.trim().slice(0, 256);
      const qs = new URLSearchParams({
        drive,
        parent_id: trimmedQuery || category !== 'all' ? '' : parentId,
        category,
        q: trimmedQuery,
        limit: String(PAGE_SIZE),
        offset: String(items.length),
      });
      const res = await apiRequest<{ items: NodeDTO[]; total_count: number }>(
        `/api/v1/nodes?${qs.toString()}`
      );
      if (seq !== latestFetchSeq) return;
      const existing = new Set(items.map((n) => n.id));
      const appended = (res.items ?? []).filter((n) => !existing.has(n.id));
      const merged = [...items, ...appended];
      const totalCount = res.total_count ?? merged.length;
      set({
        items: merged,
        totalCount,
        hasMore: appended.length > 0 && merged.length < totalCount,
        loadingMore: false,
      });
    } catch {
      if (seq !== latestFetchSeq) return;
      set({ loadingMore: false });
    }
  },

  fetchStats: async () => {
    const seq = ++latestStatsSeq;
    const { drive } = get();
    try {
      const stats = await apiRequest<StorageStatsDTO>(`/api/v1/stats?drive=${drive}`);
      if (seq !== latestStatsSeq) return;
      set({ stats });
    } catch {
      // Non-fatal while vault is locked or offline.
    }
  },
}));
