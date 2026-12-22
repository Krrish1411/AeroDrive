import { useEffect, useState } from 'react';
import { QrCode, Save } from 'lucide-react';
import { apiRequest } from '../../lib/api';
import { useUiStore } from '../../stores/useUiStore';
import { useTransferStore } from '../../stores/useTransferStore';
import { useVaultStore } from '../../stores/useVaultStore';
import type { AppConfigDTO, ThemeMode } from '../../lib/types';
import { BotPoolSection } from './BotPoolSection';
import { SettingsAppearanceAndStorage } from './SettingsAppearanceAndStorage';
import { SettingsDesktopAndShortcuts } from './SettingsDesktopAndShortcuts';
import { SettingsEngineAndSecurity } from './SettingsEngineAndSecurity';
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
  const setAutoLockSec = useVaultStore((s) => s.setAutoLockSec);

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
    if (key === 'vault_auto_lock_minutes') setAutoLockSec(Math.max(0, Number(value) * 60));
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
            className="min-h-[38px] px-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-medium inline-flex items-center gap-1.5 aero-press"
          >
            <QrCode className="w-3.5 h-3.5 text-drive" /> Transfer QR
          </button>
          <button
            type="button"
            disabled={!cfg || saving}
            onClick={() => void handleSave()}
            className="min-h-[38px] px-3.5 rounded-xl bg-drive text-canvas text-xs font-semibold inline-flex items-center gap-1.5 disabled:opacity-40 aero-press"
          >
            <Save className="w-3.5 h-3.5" /> {saving ? 'Saving...' : 'Save'}
          </button>
        </div>
      </div>

      {cfg && (
        <div className="space-y-4">
          <SettingsAppearanceAndStorage cfg={cfg} update={update} />
          <SettingsEngineAndSecurity cfg={cfg} update={update} />
          <SettingsDesktopAndShortcuts cfg={cfg} update={update} />
        </div>
      )}

      <UpdateAndNoticeSection />
      <BotPoolSection />
    </div>
  );
}
