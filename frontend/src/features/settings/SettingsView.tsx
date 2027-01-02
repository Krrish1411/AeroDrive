import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { QrCode, RotateCcw, Save } from 'lucide-react';
import { useSlidingPill } from '../../hooks/useSlidingPill';
import { apiRequest } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';
import { isDesktopPlatform } from '../../lib/platform';
import { useUiStore } from '../../stores/useUiStore';
import { useDriveStore } from '../../stores/useDriveStore';
import { useTransferStore } from '../../stores/useTransferStore';
import { useVaultStore } from '../../stores/useVaultStore';
import type { AccentColor, AppConfigDTO, ThemeMode } from '../../lib/types';
import { LocalCacheResetSection } from './LocalCacheResetSection';
import { VfsRecoverySection } from './VfsRecoverySection';
import { SettingsAppearanceAndStorage } from './SettingsAppearanceAndStorage';
import { SettingsDesktopAndShortcuts } from './SettingsDesktopAndShortcuts';
import { SettingsEngineAndSecurity } from './SettingsEngineAndSecurity';
import { UpdateAndNoticeSection } from './UpdateAndNoticeSection';

type SettingsTab = 'general' | 'engine' | 'desktop' | 'system';

const BASE_TABS: { id: SettingsTab; label: string }[] = [
  { id: 'general', label: 'Appearance & Storage' },
  { id: 'engine', label: 'Engine & Security' },
  ...(isDesktopPlatform() ? [{ id: 'desktop' as const, label: 'Desktop' }] : []),
  { id: 'system', label: 'System & Updates' },
];

export default function SettingsView() {
  const [tab, setTab] = useState<SettingsTab>('general');
  const [cfg, setCfg] = useState<AppConfigDTO | null>(null);
  const [configError, setConfigError] = useState<string | null>(null);
  const [savedSnapshot, setSavedSnapshot] = useState<string>('');
  const [saving, setSaving] = useState(false);
  const { containerRef, registerItem, indicatorStyle } = useSlidingPill(tab);

  const setTheme = useUiStore((s) => s.setTheme);
  const setAccentColor = useUiStore((s) => s.setAccentColor);
  const setCustomShortcuts = useUiStore((s) => s.setCustomShortcuts);
  const setOffline = useUiStore((s) => s.setOffline);
  const setQrConfigOpen = useUiStore((s) => s.setQrConfigOpen);
  const showToast = useUiStore((s) => s.showToast);
  const setRamCapMB = useTransferStore((s) => s.setRamCapMB);
  const setLockOnBlur = useVaultStore((s) => s.setLockOnBlur);
  const setAutoLockSec = useVaultStore((s) => s.setAutoLockSec);
  const setViewMode = useDriveStore((s) => s.setViewMode);

  const loadConfig = useCallback(() => {
    setConfigError(null);
    apiRequest<AppConfigDTO>('/api/v1/config')
      .then((c) => {
        setCfg(c);
        setSavedSnapshot(JSON.stringify(c));
        if (c.default_view === 'grid' || c.default_view === 'list') {
          setViewMode(c.default_view);
        }
        if (c.accent_color) setAccentColor(c.accent_color);
        if (c.custom_shortcuts) setCustomShortcuts(c.custom_shortcuts);
      })
      .catch((err) => {
        setConfigError(formatUserError(err, 'Failed to load settings'));
      });
  }, [setAccentColor, setCustomShortcuts, setViewMode]);

  useEffect(() => {
    loadConfig();
  }, [loadConfig]);

  const isDirty = useMemo(
    () => Boolean(cfg && savedSnapshot && JSON.stringify(cfg) !== savedSnapshot),
    [cfg, savedSnapshot]
  );

  const revertToSaved = useCallback(() => {
    if (!savedSnapshot) return;
    try {
      const prev = JSON.parse(savedSnapshot) as AppConfigDTO;
      setCfg(prev);
      setTheme(prev.theme);
      if (prev.accent_color) setAccentColor(prev.accent_color);
      if (prev.custom_shortcuts) setCustomShortcuts(prev.custom_shortcuts);
      setOffline(prev.offline_mode);
      if (prev.default_view === 'grid' || prev.default_view === 'list') setViewMode(prev.default_view);
      setRamCapMB(prev.ram_cap_mb);
      setLockOnBlur(prev.vault_lock_on_blur);
      setAutoLockSec(Math.max(0, prev.vault_auto_lock_minutes * 60));
    } catch {
      // Ignore invalid snapshot JSON.
    }
  }, [savedSnapshot, setAccentColor, setAutoLockSec, setCustomShortcuts, setLockOnBlur, setOffline, setRamCapMB, setTheme, setViewMode]);

  const dirtyRef = useRef(false);
  const revertRef = useRef(revertToSaved);
  dirtyRef.current = isDirty;
  revertRef.current = revertToSaved;

  useEffect(() => () => {
    if (dirtyRef.current) revertRef.current();
  }, []);

  const update = <K extends keyof AppConfigDTO>(key: K, value: AppConfigDTO[K]) => {
    setCfg((prev) => (prev ? { ...prev, [key]: value } : prev));
    if (key === 'theme') setTheme(value as ThemeMode);
    if (key === 'accent_color' && value) setAccentColor(value as AccentColor);
    if (key === 'custom_shortcuts') setCustomShortcuts((value as Record<string, string>) ?? {});
    if (key === 'default_view' && (value === 'grid' || value === 'list')) setViewMode(value as 'grid' | 'list');
    if (key === 'offline_mode') setOffline(Boolean(value));
    if (key === 'ram_cap_mb') setRamCapMB(Number(value));
    if (key === 'vault_lock_on_blur') setLockOnBlur(Boolean(value));
    if (key === 'vault_auto_lock_minutes') setAutoLockSec(Math.max(0, Number(value) * 60));
  };

  const handleSave = async () => {
    if (!cfg) return;
    const patch: Partial<AppConfigDTO> = {};
    try {
      const prev = savedSnapshot ? (JSON.parse(savedSnapshot) as AppConfigDTO) : null;
      if (!prev) {
        Object.assign(patch, cfg);
      } else {
        for (const k of Object.keys(cfg) as (keyof AppConfigDTO)[]) {
          if (JSON.stringify(cfg[k]) !== JSON.stringify(prev[k])) {
            (patch as Record<string, unknown>)[k] = cfg[k];
          }
        }
      }
    } catch {
      Object.assign(patch, cfg);
    }
    if (Object.keys(patch).length === 0) return;
    setSaving(true);
    try {
      const saved = await apiRequest<AppConfigDTO>('/api/v1/config', {
        method: 'PATCH',
        body: JSON.stringify(patch),
      });
      if ('launch_on_system_startup' in patch) {
        const setAutostart = (window as unknown as { go?: { main?: { DesktopBridge?: { SetAutostart?: (enabled: boolean) => Promise<void> } } } }).go?.main?.DesktopBridge?.SetAutostart;
        if (setAutostart) {
          try {
            await setAutostart(Boolean(saved.launch_on_system_startup));
          } catch (autoErr) {
            const prevAuto = !saved.launch_on_system_startup;
            const rolledBack = await apiRequest<AppConfigDTO>('/api/v1/config', {
              method: 'PATCH',
              body: JSON.stringify({ launch_on_system_startup: prevAuto }),
            }).catch(() => ({ ...saved, launch_on_system_startup: prevAuto }));
            setCfg(rolledBack);
            setSavedSnapshot(JSON.stringify(rolledBack));
            showToast(formatUserError(autoErr, 'Failed to update system startup setting'));
            return;
          }
        }
      }
      setCfg(saved);
      setSavedSnapshot(JSON.stringify(saved));
      showToast('Settings saved.');
    } catch (err) {
      showToast(formatUserError(err, 'Failed to save settings'));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="flex-1 overflow-y-auto overflow-x-hidden w-full p-4 md:p-6 pb-[calc(5.5rem+env(safe-area-inset-bottom,0px))] md:pb-8 space-y-5 max-w-5xl mx-auto">
      <div className="flex flex-wrap items-center justify-between gap-2 min-w-0">
        <h1 className="text-lg font-semibold min-w-0">Settings &amp; Safety Controls</h1>
        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={() => setQrConfigOpen(true)}
            className="min-h-[44px] sm:min-h-[36px] px-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-medium inline-flex items-center gap-1.5 aero-press"
          >
            <QrCode className="w-3.5 h-3.5 text-drive" /> Transfer QR
          </button>
          {isDirty && (
            <>
              <span className="px-2 py-1 rounded-lg bg-[var(--status-warn)]/15 text-warn text-[11px] font-medium">
                Unsaved
              </span>
              <button
                type="button"
                onClick={revertToSaved}
                className="min-h-[44px] sm:min-h-[36px] px-2.5 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs text-ink-2 hover:text-ink inline-flex items-center gap-1 active:scale-[0.97]"
              >
                <RotateCcw className="w-3 h-3" /> Reset
              </button>
            </>
          )}
          <button
            type="button"
            disabled={!cfg || saving || !isDirty}
            onClick={() => void handleSave()}
            className="min-h-[44px] sm:min-h-[36px] px-3.5 rounded-xl bg-drive text-canvas text-xs font-semibold inline-flex items-center gap-1.5 disabled:opacity-40 aero-press"
          >
            <Save className="w-3.5 h-3.5" /> {saving ? 'Saving...' : isDirty ? 'Save Changes' : 'Saved'}
          </button>
        </div>
      </div>

      <div>
        <div
          ref={containerRef}
          className="relative flex overflow-x-auto no-scrollbar sm:inline-flex items-center p-1 rounded-xl bg-elevated border border-[var(--border-subtle)] gap-1 max-w-full sm:w-auto"
        >
          <div
            style={indicatorStyle}
            className="hidden sm:block aero-pill-indicator absolute top-0 left-0 rounded-lg bg-[var(--accent-drive-soft)] border border-[var(--accent-drive-border)] pointer-events-none"
          />
          {BASE_TABS.map((t) => (
            <button
              key={t.id}
              ref={registerItem(t.id)}
              type="button"
              onClick={() => setTab(t.id)}
              className={`relative z-10 shrink-0 min-h-[44px] sm:min-h-[34px] px-3 rounded-lg text-xs font-medium whitespace-nowrap text-center ${
                tab === t.id ? 'text-drive bg-[var(--accent-drive-soft)] sm:bg-transparent' : 'text-ink-2 hover:text-ink'
              }`}
            >
              {t.label}
            </button>
          ))}
        </div>
      </div>

      {!cfg && !configError && (
        <div aria-busy="true" className="space-y-4">
          <span className="sr-only">Loading settings...</span>
          <div className="h-32 rounded-xl aero-skeleton" />
          <div className="h-44 rounded-xl aero-skeleton" />
        </div>
      )}
      {configError && !cfg && (
        <div className="rounded-2xl border border-danger/30 bg-[var(--status-danger-soft)] p-5 flex flex-wrap items-center justify-between gap-3 text-xs text-danger">
          <span>Unable to load settings: {configError}</span>
          <button
            type="button"
            onClick={loadConfig}
            className="min-h-[44px] sm:min-h-[36px] px-3.5 rounded-xl bg-surface border border-danger/30 text-ink font-semibold hover:bg-hover"
          >
            Retry
          </button>
        </div>
      )}
      {cfg && tab === 'general' && (
        <>
          <SettingsAppearanceAndStorage cfg={cfg} update={update} />
          <LocalCacheResetSection />
        </>
      )}
      {cfg && tab === 'engine' && <SettingsEngineAndSecurity cfg={cfg} update={update} />}
      {cfg && tab === 'desktop' && <SettingsDesktopAndShortcuts cfg={cfg} update={update} />}
      {tab === 'system' && (
        <div className="space-y-4">
          <UpdateAndNoticeSection />
          <VfsRecoverySection />
        </div>
      )}
    </div>
  );
}
