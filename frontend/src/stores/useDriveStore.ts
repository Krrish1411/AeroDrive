import { create } from 'zustand';
import { apiRequest } from '../lib/api';
import type { DriveType, FileCategory, NodeDTO, StorageStatsDTO } from '../lib/types';

export interface BreadcrumbItem {
  id: string;
  name: string;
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
  stats: StorageStatsDTO | null;
  loading: boolean;
  error: string | null;
  setDrive: (drive: DriveType) => void;
  setCategory: (category: FileCategory) => void;
  setSearchQuery: (q: string) => void;
  setViewMode: (mode: 'grid' | 'list') => void;
  openFolder: (id: string, name: string) => void;
  navigateBreadcrumb: (index: number) => void;
  fetchNodes: () => Promise<void>;
  fetchStats: () => Promise<void>;
}

let latestFetchSeq = 0;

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
  stats: null,
  loading: false,
  error: null,

  setDrive: (drive) => {
    const root = rootFor(drive);
    set({
      drive,
      parentId: root.id,
      breadcrumbs: [root],
      category: 'all',
      searchQuery: '',
      error: null,
    });
  },

  setCategory: (category) => set({ category }),
  setSearchQuery: (searchQuery) => set({ searchQuery }),
  setViewMode: (viewMode) => set({ viewMode }),

  openFolder: (id, name) => {
    const { breadcrumbs } = get();
    set({
      parentId: id,
      breadcrumbs: [...breadcrumbs, { id, name }],
      category: 'all',
      searchQuery: '',
    });
  },

  navigateBreadcrumb: (index) => {
    const { breadcrumbs } = get();
    const next = breadcrumbs.slice(0, index + 1);
    const tail = next[next.length - 1];
    if (!tail) return;
    set({ parentId: tail.id, breadcrumbs: next, category: 'all' });
  },

  fetchNodes: async () => {
    const seq = ++latestFetchSeq;
    const { drive, parentId, category, searchQuery } = get();
    set({ loading: true, error: null });
    try {
      const qs = new URLSearchParams({
        drive,
        parent_id: searchQuery.trim() || category !== 'all' ? '' : parentId,
        category,
        q: searchQuery.trim(),
        limit: '2000',
      });
      const res = await apiRequest<{ items: NodeDTO[]; total_count: number }>(
        `/api/v1/nodes?${qs.toString()}`
      );
      if (seq !== latestFetchSeq) return;
      set({ items: res.items ?? [], totalCount: res.total_count ?? 0, loading: false });
    } catch (err) {
      if (seq !== latestFetchSeq) return;
      set({
        loading: false,
        error: err instanceof Error ? err.message : 'Failed to load files',
      });
    }
  },

  fetchStats: async () => {
    const { drive } = get();
    try {
      const stats = await apiRequest<StorageStatsDTO>(`/api/v1/stats?drive=${drive}`);
      set({ stats });
    } catch {
      // Non-fatal while vault is locked or offline.
    }
  },
}));
