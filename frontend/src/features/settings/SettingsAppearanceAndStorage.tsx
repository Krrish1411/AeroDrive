import { useEffect, useState } from 'react';
import { Database, ShieldCheck, Trash2 } from 'lucide-react';
import { AeroSelect } from '../../components/ui/AeroSelect';
import { apiRequest, formatBytes } from '../../lib/api';
import type { AppConfigDTO, ThemeMode } from '../../lib/types';
import { useDriveStore } from '../../stores/useDriveStore';
import { useUiStore } from '../../stores/useUiStore';

interface SettingsAppearanceAndStorageProps {
  cfg: AppConfigDTO;
  update: <K extends keyof AppConfigDTO>(key: K, value: AppConfigDTO[K]) => void;
}

const THEME_OPTIONS: { value: ThemeMode; label: string; description: string }[] = [
  { value: 'dark', label: 'Dark (Obsidian)', description: 'Low-glare default dark theme' },
  { value: 'light', label: 'Light', description: 'Crisp daylight surface' },
  { value: 'high-contrast', label: 'High Contrast', description: 'Maximum legibility borders' },
];

export function SettingsAppearanceAndStorage({ cfg, update }: SettingsAppearanceAndStorageProps) {
  const [channelTitle, setChannelTitle] = useState<string>('Checking...');
  const [verifying, setVerifying] = useState(false);
  const stats = useDriveStore((s) => s.stats);
  const viewMode = useDriveStore((s) => s.viewMode);
  const setViewMode = useDriveStore((s) => s.setViewMode);
  const setActiveView = useUiStore((s) => s.setActiveView);

  const handleVerifyChannel = async () => {
    setVerifying(true);
    try {
      const res = await apiRequest<{ exists: boolean; offline?: boolean; active_channel_title?: string }>(
        '/api/v1/storage/verify'
      );
      if (res.offline) {
        useUiStore.getState().showToast('Offline mode is active — disable offline mode to verify Telegram.');
      } else if (res.exists) {
        if (res.active_channel_title) setChannelTitle(res.active_channel_title);
        useUiStore.getState().showToast('Telegram storage channel verified.');
      } else {
        useUiStore.getState().showToast('Storage channel not found — please relink or create a channel.');
        useUiStore.getState().setChannelModalOpen(true);
      }
    } catch (err) {
      useUiStore.getState().showToast(err instanceof Error ? err.message : 'Channel verification failed');
    } finally {
      setVerifying(false);
    }
  };

  useEffect(() => {
    apiRequest<{ active_channel_title?: string }>('/api/v1/storage/channels?local=true')
      .then((res) => setChannelTitle(res.active_channel_title || 'Not linked'))
      .catch(() => setChannelTitle('Unavailable'));
  }, []);

  return (
    <div className="space-y-4 w-full min-w-0 overflow-x-hidden">
      <div className="rounded-xl bg-surface border border-[var(--border-subtle)] p-4 space-y-3">
        <h2 className="text-xs font-semibold uppercase tracking-wider text-ink-muted">Appearance &amp; Layout</h2>
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 items-center">
          <div className="space-y-1">
            <span className="block text-xs text-ink font-medium">Theme</span>
            <AeroSelect
              ariaLabel="Theme"
              value={cfg.theme}
              options={THEME_OPTIONS}
              onChange={(v) => update('theme', v)}
            />
          </div>
          <div className="space-y-1">
            <span className="block text-xs text-ink font-medium">Default View</span>
            <div className="grid grid-cols-2 gap-1 p-1 rounded-xl bg-elevated border border-[var(--border-subtle)]">
              <button
                type="button"
                onClick={() => {
                  update('default_view', 'grid');
                  setViewMode('grid');
                }}
                className={`min-h-[32px] rounded-lg text-xs font-medium aero-press ${
                  (cfg.default_view ?? viewMode) === 'grid' ? 'bg-[var(--accent-drive-soft)] text-drive' : 'text-ink-2'
                }`}
              >
                Grid
              </button>
              <button
                type="button"
                onClick={() => {
                  update('default_view', 'list');
                  setViewMode('list');
                }}
                className={`min-h-[32px] rounded-lg text-xs font-medium aero-press ${
                  (cfg.default_view ?? viewMode) === 'list' ? 'bg-[var(--accent-drive-soft)] text-drive' : 'text-ink-2'
                }`}
              >
                List
              </button>
            </div>
          </div>
        </div>
      </div>

      <div className="rounded-xl bg-surface border border-[var(--border-subtle)] p-4 space-y-3">
        <h2 className="text-xs font-semibold uppercase tracking-wider text-ink-muted">Storage &amp; Telegram Channel</h2>
        <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
          <div>
            <span className="text-ink-muted block">Active Storage Channel</span>
            <span className="font-medium text-ink">{channelTitle}</span>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              disabled={verifying}
              onClick={() => void handleVerifyChannel()}
              className="min-h-[36px] px-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-medium inline-flex items-center gap-1.5 aero-press disabled:opacity-50"
            >
              <ShieldCheck className="w-3.5 h-3.5 text-vault" /> {verifying ? 'Checking...' : 'Verify Channel'}
            </button>
            <button
              type="button"
              onClick={() => useUiStore.getState().setChannelModalOpen(true)}
              className="min-h-[36px] px-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-medium inline-flex items-center gap-1.5 aero-press"
            >
              <Database className="w-3.5 h-3.5 text-drive" /> Switch / Manage Channel
            </button>
          </div>
        </div>

        <div className="grid grid-cols-2 sm:grid-cols-3 gap-2 text-xs">
          <div className="rounded-lg bg-elevated border border-[var(--border-subtle)] p-2.5">
            <span className="text-ink-muted block">Cloud Used</span>
            <span className="font-mono font-semibold text-ink">{formatBytes(stats?.total_bytes ?? 0)}</span>
          </div>
          <div className="rounded-lg bg-elevated border border-[var(--border-subtle)] p-2.5">
            <span className="text-ink-muted block">Files</span>
            <span className="font-mono font-semibold text-ink">{stats?.total_files ?? 0}</span>
          </div>
          <div className="rounded-lg bg-elevated border border-[var(--border-subtle)] p-2.5 col-span-2 sm:col-span-1">
            <span className="text-ink-muted block">Dedup Saved</span>
            <span className="font-mono font-semibold text-vault">{formatBytes(stats?.dedup_saved_bytes ?? 0)}</span>
          </div>
        </div>

        <button
          type="button"
          onClick={() => setActiveView('trash')}
          className="min-h-[36px] px-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-medium inline-flex items-center gap-1.5 aero-press"
        >
          <Trash2 className="w-3.5 h-3.5 text-warn" /> Open Trash &amp; Cleanup
        </button>
      </div>
    </div>
  );
}
