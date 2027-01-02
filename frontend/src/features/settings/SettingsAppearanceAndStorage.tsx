import { useEffect, useState } from 'react';
import { formatUserError } from '../../lib/formatUserError';
import { Check, Database, ShieldCheck, Trash2 } from 'lucide-react';
import { ACCENT_PALETTES } from '../../lib/accentPalettes';
import { apiRequest, formatBytes } from '../../lib/api';
import type { AccentColor, AppConfigDTO, ThemeMode } from '../../lib/types';
import { useDriveStore } from '../../stores/useDriveStore';
import { useUiStore } from '../../stores/useUiStore';

interface SettingsAppearanceAndStorageProps {
  cfg: AppConfigDTO;
  update: <K extends keyof AppConfigDTO>(key: K, value: AppConfigDTO[K]) => void;
}

const THEME_CARDS: { value: ThemeMode; label: string; themeAttr: ThemeMode }[] = [
  { value: 'light', label: 'Light', themeAttr: 'light' },
  { value: 'dark', label: 'Dark Obsidian', themeAttr: 'dark' },
  { value: 'high-contrast', label: 'High Contrast', themeAttr: 'high-contrast' },
];

export function SettingsAppearanceAndStorage({ cfg, update }: SettingsAppearanceAndStorageProps) {
  const [channelTitle, setChannelTitle] = useState<string>('Checking...');
  const [verifying, setVerifying] = useState(false);
  const stats = useDriveStore((s) => s.stats);
  const viewMode = useDriveStore((s) => s.viewMode);
  const setViewMode = useDriveStore((s) => s.setViewMode);
  const setActiveView = useUiStore((s) => s.setActiveView);
  const activeAccent: AccentColor = cfg.accent_color ?? 'cyan';
  const [hexDraft, setHexDraft] = useState(
    /^#[0-9a-fA-F]{6}$/.test(activeAccent) ? activeAccent : '#38bdf8'
  );
  useEffect(() => {
    if (/^#[0-9a-fA-F]{6}$/.test(activeAccent)) setHexDraft(activeAccent);
  }, [activeAccent]);
  const validHexDraft = /^#[0-9a-fA-F]{6}$/.test(hexDraft.trim());

  const handleVerifyChannel = async () => {
    setVerifying(true);
    try {
      const res = await apiRequest<{ exists: boolean; offline?: boolean; reason?: string; active_channel_title?: string }>(
        '/api/v1/storage/verify'
      );
      if (res.offline) {
        useUiStore.getState().showToast('Offline mode is active — disable offline mode to verify Telegram.');
      } else if (res.reason === 'session_expired') {
        useUiStore.getState().showToast('Telegram session expired or duplicated (406) — please sign out and sign in again.', { type: 'error' });
      } else if (res.reason === 'network_error') {
        useUiStore.getState().showToast('Could not reach Telegram right now — check your connection and try again.', { type: 'error' });
      } else if (res.exists) {
        if (res.active_channel_title) setChannelTitle(res.active_channel_title);
        useUiStore.getState().showToast('Telegram storage channel verified.');
      } else {
        useUiStore.getState().showToast('Storage channel not found — please relink or create a channel.');
        useUiStore.getState().setChannelModalOpen(true);
      }
    } catch (err) {
      useUiStore.getState().showToast(formatUserError(err, 'Channel verification failed'));
    } finally {
      setVerifying(false);
    }
  };

  useEffect(() => {
    const fetchActive = () => {
      apiRequest<{ active_channel_title?: string }>('/api/v1/storage/channels?local=true')
        .then((res) => setChannelTitle(res.active_channel_title || 'Not linked'))
        .catch(() => setChannelTitle('Unavailable'));
    };
    fetchActive();
    window.addEventListener('online', fetchActive);
    window.addEventListener('aerodrive:drive-refresh', fetchActive);
    return () => {
      window.removeEventListener('online', fetchActive);
      window.removeEventListener('aerodrive:drive-refresh', fetchActive);
    };
  }, []);

  return (
    <div className="grid grid-cols-1 lg:grid-cols-2 gap-4 w-full min-w-0">
      <div className="rounded-xl bg-surface border border-[var(--border-subtle)] p-4 space-y-4">
        <h2 className="text-xs font-semibold uppercase tracking-wider text-ink-muted">Appearance &amp; Theme</h2>
        <div className="grid grid-cols-3 gap-2">
          {THEME_CARDS.map((t) => {
            const active = cfg.theme === t.value;
            return (
              <button
                key={t.value}
                type="button"
                aria-pressed={active}
                onClick={() => update('theme', t.value)}
                className={`rounded-xl p-2 border text-left space-y-2 transition-colors aero-press ${
                  active ? 'border-drive ring-2 ring-drive/40 bg-[var(--accent-drive-soft)]' : 'border-[var(--border-subtle)] bg-elevated hover:border-[var(--border-strong)]'
                }`}
              >
                <div data-theme={t.themeAttr} className="h-12 rounded-lg p-1.5 flex flex-col gap-1 border border-[var(--border-subtle)] bg-[var(--bg-canvas)]">
                  <div className="h-2.5 w-full rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)]" />
                  <div className="h-1.5 w-3/4 rounded bg-[var(--text-muted)]/40" />
                  <div className="h-1.5 w-1/2 rounded bg-drive/80" />
                </div>
                <span className="block text-[11px] font-medium text-ink truncate">{t.label}</span>
              </button>
            );
          })}
        </div>

        <div className="space-y-1.5">
          <span className="block text-xs text-ink font-medium">Accent Color</span>
          <div className="flex items-center gap-2.5 flex-wrap">
            {ACCENT_PALETTES.map((p) => {
              const active = activeAccent === p.id;
              return (
                <button
                  key={p.id}
                  type="button"
                  aria-label={p.label}
                  aria-pressed={active}
                  title={p.label}
                  onClick={() => update('accent_color', p.id)}
                  style={{ backgroundColor: p.swatch }}
                  className={`min-h-[44px] min-w-[44px] md:min-h-0 md:min-w-0 md:w-7 md:h-7 rounded-full inline-flex items-center justify-center transition-transform hover:scale-110 ${
                    active ? 'ring-2 ring-ink ring-offset-2 ring-offset-surface' : ''
                  }`}
                >
                  {active && <Check className="w-3.5 h-3.5 text-black/80 stroke-[3]" />}
                </button>
              );
            })}
          </div>
          <div className="flex items-center gap-2 pt-1">
            <input
              type="color"
              aria-label="Custom accent color"
              value={validHexDraft ? hexDraft.trim() : '#38bdf8'}
              onChange={(e) => setHexDraft(e.target.value)}
              className="min-h-[44px] min-w-[44px] md:min-h-0 md:min-w-0 md:w-7 md:h-7 rounded-lg cursor-pointer border border-[var(--border-subtle)] bg-transparent p-0 shrink-0"
            />
            <input
              type="text"
              aria-label="Custom accent hex color"
              value={hexDraft}
              maxLength={7}
              onChange={(e) => setHexDraft(e.target.value)}
              onKeyDown={(e) => {
                if (e.nativeEvent.isComposing || e.keyCode === 229) return;
                if (e.key === 'Enter' && validHexDraft) {
                  e.preventDefault();
                  update('accent_color', hexDraft.trim().toLowerCase());
                }
              }}
              placeholder="#38bdf8"
              className="w-28 min-h-[44px] md:min-h-[32px] px-2.5 rounded-lg bg-elevated border border-[var(--border-subtle)] text-xs font-mono text-ink focus:border-drive focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-drive/50"
            />
            <button
              type="button"
              disabled={!validHexDraft}
              onClick={() => update('accent_color', hexDraft.trim().toLowerCase())}
              className="min-h-[44px] md:min-h-[32px] px-3 rounded-lg bg-elevated border border-[var(--border-subtle)] hover:bg-hover text-xs font-medium text-ink disabled:opacity-40"
            >
              Apply
            </button>
          </div>
        </div>

        <div className="space-y-1">
          <span className="block text-xs text-ink font-medium">Default View</span>
          <div className="grid grid-cols-2 gap-1 p-1 rounded-xl bg-elevated border border-[var(--border-subtle)]">
            <button
              type="button"
              aria-pressed={(cfg.default_view ?? viewMode) === 'grid'}
              onClick={() => { update('default_view', 'grid'); setViewMode('grid'); }}
              className={`min-h-[44px] md:min-h-[32px] rounded-lg text-xs font-medium aero-press ${
                (cfg.default_view ?? viewMode) === 'grid' ? 'bg-[var(--accent-drive-soft)] text-drive' : 'text-ink-2'
              }`}
            >
              Grid
            </button>
            <button
              type="button"
              aria-pressed={(cfg.default_view ?? viewMode) === 'list'}
              onClick={() => { update('default_view', 'list'); setViewMode('list'); }}
              className={`min-h-[44px] md:min-h-[32px] rounded-lg text-xs font-medium aero-press ${
                (cfg.default_view ?? viewMode) === 'list' ? 'bg-[var(--accent-drive-soft)] text-drive' : 'text-ink-2'
              }`}
            >
              List
            </button>
          </div>
        </div>
      </div>

      <div className="rounded-xl bg-surface border border-[var(--border-subtle)] p-4 space-y-3 flex flex-col justify-between">
        <div className="space-y-3">
          <h2 className="text-xs font-semibold uppercase tracking-wider text-ink-muted">Storage &amp; Telegram Channel</h2>
          <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
            <div className="min-w-0 flex-1">
              <span className="text-ink-muted block">Active Storage Channel</span>
              <span className="font-medium text-ink block truncate" title={channelTitle}>{channelTitle}</span>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <button
                type="button"
                disabled={verifying}
                onClick={() => void handleVerifyChannel()}
                className="min-h-[44px] md:min-h-[36px] px-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-medium inline-flex items-center gap-1.5 aero-press disabled:opacity-50"
              >
                <ShieldCheck className="w-3.5 h-3.5 text-vault" /> {verifying ? 'Checking...' : 'Verify Channel'}
              </button>
              <button
                type="button"
                onClick={() => useUiStore.getState().setChannelModalOpen(true)}
                className="min-h-[44px] md:min-h-[36px] px-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-medium inline-flex items-center gap-1.5 aero-press"
              >
                <Database className="w-3.5 h-3.5 text-drive" /> Switch / Manage Channel
              </button>
            </div>
          </div>

          <div className="grid grid-cols-2 sm:grid-cols-3 gap-2 text-xs">
            <div className="rounded-lg bg-elevated border border-[var(--border-subtle)] p-2.5">
              <span className="text-ink-muted block">Cloud Used</span>
              <span className="font-mono tabular-nums font-semibold text-ink">{formatBytes(stats?.total_bytes ?? 0)}</span>
            </div>
            <div className="rounded-lg bg-elevated border border-[var(--border-subtle)] p-2.5">
              <span className="text-ink-muted block">Files</span>
              <span className="font-mono tabular-nums font-semibold text-ink">{stats?.total_files ?? 0}</span>
            </div>
            <div className="rounded-lg bg-elevated border border-[var(--border-subtle)] p-2.5 col-span-2 sm:col-span-1">
              <span className="text-ink-muted block">Dedup Saved</span>
              <span className="font-mono tabular-nums font-semibold text-vault">{formatBytes(stats?.dedup_saved_bytes ?? 0)}</span>
            </div>
          </div>
        </div>

        <button
          type="button"
          onClick={() => setActiveView('trash')}
          className="self-start min-h-[44px] md:min-h-[36px] px-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-medium inline-flex items-center gap-1.5 aero-press"
        >
          <Trash2 className="w-3.5 h-3.5 text-warn" /> Open Trash &amp; Cleanup
        </button>
      </div>
    </div>
  );
}
