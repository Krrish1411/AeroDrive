import { useEffect, useState } from 'react';
import { QrCode, Save } from 'lucide-react';
import { apiRequest } from '../../lib/api';
import { useUiStore } from '../../stores/useUiStore';
import { useTransferStore } from '../../stores/useTransferStore';
import { useVaultStore } from '../../stores/useVaultStore';
import type { AppConfigDTO, ThemeMode } from '../../lib/types';
import { BotPoolSection } from './BotPoolSection';
import { MountStatusSection } from './MountStatusSection';
import { UpdateAndNoticeSection } from './UpdateAndNoticeSection';

export default function SettingsView() {
  const [cfg, setCfg] = useState<AppConfigDTO | null>(null);
  const [saving, setSaving] = useState(false);
  const setTheme = useUiStore((s) => s.setTheme);
  const setOffline = useUiStore((s) => s.setOffline);
  const setQrConfigOpen = useUiStore((s) => s.setQrConfigOpen);
  const showToast = useUiStore((s) => s.showToast);
  const setRamCapMB = useTransferStore((s) => s.setRamCapMB);
  const setLockOnBlur = useVaultStore((s) => s.setLockOnBlur);

  useEffect(() => {
    apiRequest<AppConfigDTO>('/api/v1/config')
      .then((c) => setCfg(c))
      .catch(() => undefined);
  }, []);

  const update = <K extends keyof AppConfigDTO>(key: K, value: AppConfigDTO[K]) => {
    setCfg((prev) => (prev ? { ...prev, [key]: value } : prev));
    if (key === 'theme') setTheme(value as ThemeMode);
    if (key === 'offline_mode') setOffline(Boolean(value));
    if (key === 'ram_cap_mb') setRamCapMB(Number(value));
    if (key === 'vault_lock_on_blur') setLockOnBlur(Boolean(value));
  };

  const handleSave = async () => {
    if (!cfg) return;
    setSaving(true);
    try {
      const saved = await apiRequest<AppConfigDTO>('/api/v1/config', {
        method: 'PATCH',
        body: JSON.stringify(cfg),
      });
      setCfg(saved);
      showToast('Settings saved.');
    } catch (err) {
      showToast(err instanceof Error ? err.message : 'Failed to save settings');
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="flex-1 overflow-y-auto p-4 md:p-6 pb-24 md:pb-8 space-y-5 max-w-3xl">
      <div className="flex items-center justify-between gap-2">
        <h1 className="text-lg font-semibold">Settings &amp; Safety Controls</h1>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => setQrConfigOpen(true)}
            className="min-h-[38px] px-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-medium inline-flex items-center gap-1.5"
          >
            <QrCode className="w-3.5 h-3.5 text-drive" /> Transfer QR
          </button>
          <button
            type="button"
            disabled={!cfg || saving}
            onClick={() => void handleSave()}
            className="min-h-[38px] px-3.5 rounded-xl bg-drive text-canvas text-xs font-semibold inline-flex items-center gap-1.5 disabled:opacity-40"
          >
            <Save className="w-3.5 h-3.5" /> {saving ? 'Saving...' : 'Save'}
          </button>
        </div>
      </div>

      {cfg && (
        <div className="space-y-4">
          <div className="rounded-xl bg-surface border border-[var(--border-subtle)] p-4 space-y-3">
            <div className="flex justify-between text-xs">
              <span>RAM Budget Cap</span>
              <span className="font-mono text-drive tabular-nums">{cfg.ram_cap_mb} MB</span>
            </div>
            <input
              type="range"
              min={64}
              max={1024}
              step={32}
              value={cfg.ram_cap_mb}
              onChange={(e) => update('ram_cap_mb', Number(e.target.value))}
              className="w-full accent-[var(--accent-drive)]"
            />

            <div className="flex justify-between text-xs pt-2">
              <span>Repack Dead-Space Threshold</span>
              <span className="font-mono text-drive tabular-nums">{cfg.repack_dead_threshold_pct}%</span>
            </div>
            <input
              type="range"
              min={10}
              max={70}
              step={5}
              value={cfg.repack_dead_threshold_pct}
              onChange={(e) => update('repack_dead_threshold_pct', Number(e.target.value))}
              className="w-full accent-[var(--accent-drive)]"
            />

            <div className="flex justify-between text-xs pt-2">
              <span>Mount In-Place Edit Cap (Desktop)</span>
              <span className="font-mono text-drive tabular-nums">{cfg.mount_in_place_cap_mb} MB</span>
            </div>
            <input
              type="range"
              min={10}
              max={50}
              step={5}
              value={cfg.mount_in_place_cap_mb}
              onChange={(e) => update('mount_in_place_cap_mb', Number(e.target.value))}
              className="w-full accent-[var(--accent-drive)]"
            />
          </div>

          <div className="rounded-xl bg-surface border border-[var(--border-subtle)] p-4 grid grid-cols-1 sm:grid-cols-2 gap-3 text-xs">
            <label className="flex items-center justify-between gap-2">
              <span>Theme</span>
              <select
                value={cfg.theme}
                onChange={(e) => update('theme', e.target.value as ThemeMode)}
                className="min-h-[36px] px-2.5 rounded-lg bg-elevated border border-[var(--border-subtle)]"
              >
                <option value="dark">Dark (Obsidian)</option>
                <option value="light">Light</option>
                <option value="high-contrast">High Contrast</option>
              </select>
            </label>

            <label className="flex items-center justify-between gap-2">
              <span>Vault Auto-Lock (min)</span>
              <input
                type="number"
                min={0}
                max={60}
                value={cfg.vault_auto_lock_minutes}
                onChange={(e) => update('vault_auto_lock_minutes', Number(e.target.value))}
                className="w-20 min-h-[36px] px-2 rounded-lg bg-elevated border border-[var(--border-subtle)] font-mono tabular-nums"
              />
            </label>

            <label className="flex items-center gap-2 cursor-pointer">
              <input
                type="checkbox"
                checked={cfg.vault_lock_on_blur}
                onChange={(e) => update('vault_lock_on_blur', e.target.checked)}
              />
              Lock Vault on tab switch / blur
            </label>

            <label className="flex items-center gap-2 cursor-pointer">
              <input
                type="checkbox"
                checked={cfg.show_mount_edit_warning}
                onChange={(e) => update('show_mount_edit_warning', e.target.checked)}
              />
              Show bandwidth warning on mount edits
            </label>

            <label className="flex items-center gap-2 cursor-pointer">
              <input
                type="checkbox"
                checked={cfg.offline_mode}
                onChange={(e) => update('offline_mode', e.target.checked)}
              />
              Offline Read-Only Mode
            </label>

            <label className="flex items-center gap-2 cursor-pointer">
              <input
                type="checkbox"
                checked={cfg.safe_gpu_fallback}
                onChange={(e) => update('safe_gpu_fallback', e.target.checked)}
              />
              Linux Safe GPU Fallback
            </label>
          </div>
        </div>
      )}

      <MountStatusSection />
      <UpdateAndNoticeSection />
      <BotPoolSection />
    </div>
  );
}
