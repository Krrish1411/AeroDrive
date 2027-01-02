import { useEffect, useState } from 'react';
import { formatUserError } from '../../lib/formatUserError';
import { ChevronDown, Fingerprint, ImageOff, KeyRound, LogOut } from 'lucide-react';
import { Badge } from '../../components/ui/badge';
import { AeroSlider } from '../../components/ui/AeroSlider';
import { AeroToggle } from '../../components/ui/AeroToggle';
import { ApiError, apiRequest, formatBytes } from '../../lib/api';
import { clearStreamTicketCache } from '../../lib/streamTickets';
import { isAndroidNative } from '../../lib/platform';
import { getVaultBiometricStatus, wipeVaultBiometric } from '../../lib/vaultBiometric';
import { useUiStore } from '../../stores/useUiStore';
import type { AppConfigDTO } from '../../lib/types';
import { ChangeVaultPasswordModal } from '../vault/ChangeVaultPasswordModal';
import { BotPoolSection } from './BotPoolSection';

interface SettingsEngineAndSecurityProps {
  cfg: AppConfigDTO;
  update: <K extends keyof AppConfigDTO>(key: K, value: AppConfigDTO[K]) => void;
}

export function SettingsEngineAndSecurity({ cfg, update }: SettingsEngineAndSecurityProps) {
  const [confirmLogout, setConfirmLogout] = useState(false);
  const [syncFlushBlocked, setSyncFlushBlocked] = useState(false);
  const [pwModalOpen, setPwModalOpen] = useState(false);
  const [showBots, setShowBots] = useState(false);
  const [bioEnrolled, setBioEnrolled] = useState(false);
  const [cacheUsedBytes, setCacheUsedBytes] = useState(0);
  const [clearingThumbs, setClearingThumbs] = useState(false);

  const refreshCacheStats = () => {
    void apiRequest<{ local_cache_used_bytes?: number }>('/api/v1/health')
      .then((res) => setCacheUsedBytes(Number(res.local_cache_used_bytes ?? 0)))
      .catch(() => undefined);
  };

  useEffect(() => {
    refreshCacheStats();
  }, [cfg.local_cache_cap_mb]);

  const handleClearThumbs = async () => {
    setClearingThumbs(true);
    try {
      await apiRequest('/api/v1/thumbs/clear-cache', { method: 'POST' });
      useUiStore.getState().bumpThumbCacheVersion();
      refreshCacheStats();
      useUiStore.getState().showToast('Thumbnail cache cleared — thumbnails will regenerate as you browse.');
    } catch (err) {
      useUiStore.getState().showToast(formatUserError(err, 'Failed to clear thumbnail cache.'));
    } finally {
      setClearingThumbs(false);
    }
  };

  useEffect(() => {
    if (!isAndroidNative()) return;
    void getVaultBiometricStatus().then((st) => setBioEnrolled(st.enrolled));
  }, []);

  const handleLogout = async (forceDiscard = false) => {
    try {
      await apiRequest('/api/v1/auth/logout', {
        method: 'POST',
        body: forceDiscard ? JSON.stringify({ force_discard: true }) : undefined,
      });
      setSyncFlushBlocked(false);
      clearStreamTicketCache();
      await wipeVaultBiometric();
      window.location.reload();
    } catch (err) {
      if (err instanceof ApiError && err.status === 409 && err.code === 'SYNC_FLUSH_FAILED') {
        setSyncFlushBlocked(true);
        useUiStore.getState().showToast('Pending cloud sync could not finish. Retry online, or force logout to discard unsynced changes.');
        return;
      }
      useUiStore.getState().showToast(formatUserError(err, 'Logout failed.'));
    }
  };

  const handleDisableBiometric = async () => {
    await wipeVaultBiometric();
    setBioEnrolled(false);
    useUiStore.getState().showToast('Fingerprint unlock disabled.');
  };

  return (
    <div className="space-y-4 w-full min-w-0 overflow-x-hidden">
      <div className="rounded-xl bg-surface border border-[var(--border-subtle)] p-4 space-y-4">
        <h2 className="text-xs font-semibold uppercase tracking-wider text-ink-muted">Transfers &amp; RAM Engine</h2>
        <AeroSlider
          label="RAM Budget Cap"
          value={cfg.ram_cap_mb}
          min={64}
          max={1024}
          step={32}
          unit="MB"
          hint={isAndroidNative() ? 'Recommended: 64 MB' : 'Recommended: 256 MB'}
          onChange={(v) => update('ram_cap_mb', v)}
        />
        <div className="space-y-2">
          <AeroSlider
            label="Local Thumbnail Cache Cap"
            value={cfg.local_cache_cap_mb ?? 64}
            min={32}
            max={256}
            step={16}
            unit="MB"
            hint={`Hash-matched Normal Drive thumbnails (Vault stays RAM-only). Used: ${(cacheUsedBytes / (1024 * 1024)).toFixed(1)} MB / ${cfg.local_cache_cap_mb ?? 64} MB`}
            onChange={(v) => update('local_cache_cap_mb', v)}
          />
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap gap-1.5">
              {[32, 64, 128, 256].map((mb) => {
                const active = (cfg.local_cache_cap_mb ?? 64) === mb;
                return (
                  <button
                    key={mb}
                    type="button"
                    aria-pressed={active}
                    onClick={() => update('local_cache_cap_mb', mb)}
                    className={`min-h-[44px] md:min-h-[28px] px-2.5 rounded-lg text-[11px] font-mono border transition-colors ${
                      active
                        ? 'bg-[var(--accent-drive-soft)] border-[var(--accent-drive-border)] text-drive font-semibold'
                        : 'bg-elevated border-[var(--border-subtle)] text-ink-2 hover:bg-hover'
                    }`}
                  >
                    {mb} MB
                  </button>
                );
              })}
            </div>
            <button
              type="button"
              disabled={clearingThumbs}
              onClick={() => void handleClearThumbs()}
              className="min-h-[44px] md:min-h-[30px] px-2.5 rounded-lg bg-elevated border border-[var(--border-subtle)] hover:bg-hover text-[11px] font-medium text-drive inline-flex items-center gap-1.5 disabled:opacity-50"
            >
              <ImageOff className="w-3.5 h-3.5" />
              {clearingThumbs ? 'Clearing...' : `Clear Thumbnail Cache (${formatBytes(cacheUsedBytes)})`}
            </button>
          </div>
        </div>
        <AeroSlider
          label="Auto-Clean Wasted Space Threshold"
          value={cfg.repack_dead_threshold_pct}
          min={10}
          max={70}
          step={5}
          unit="%"
          onChange={(v) => update('repack_dead_threshold_pct', v)}
        />
        <AeroToggle
          label="Offline Read-Only Mode"
          description="Pause uploads and browse your saved file list offline."
          checked={cfg.offline_mode}
          onChange={(v) => update('offline_mode', v)}
        />
      </div>

      <div className="rounded-xl bg-surface border border-[var(--border-subtle)] overflow-hidden">
        <button
          type="button"
          onClick={() => setShowBots((v) => !v)}
          aria-expanded={showBots}
          aria-controls="bot-pool-panel"
          className="w-full min-h-[48px] px-4 py-3 flex items-center justify-between text-left hover:bg-hover/50 transition-colors duration-150"
        >
          <div>
            <div className="text-xs font-semibold uppercase tracking-wider text-ink-muted">
              Advanced: Multi-Bot Speed Pool
              <Badge variant="outline" className="ml-2 bg-[var(--accent-drive-soft)] border-[var(--accent-drive-border)] text-drive text-[10px] font-semibold uppercase align-middle">
                Beta
              </Badge>
            </div>
            <div className="text-[11px] text-ink-2 mt-0.5">
              Optional extra Telegram bots for faster parallel uploads (kept local only).
            </div>
          </div>
          <ChevronDown
            className={`w-4 h-4 text-ink-2 shrink-0 transition-transform duration-200 ease-[cubic-bezier(0.23,1,0.32,1)] ${
              showBots ? 'rotate-180' : ''
            }`}
          />
        </button>
        <div
          id="bot-pool-panel"
          inert={!showBots || undefined}
          aria-hidden={!showBots}
          className={`grid transition-[grid-template-rows] duration-200 ease-[cubic-bezier(0.23,1,0.32,1)] ${
            showBots ? 'grid-rows-[1fr]' : 'grid-rows-[0fr]'
          }`}
        >
          <div className="overflow-hidden">
            <div className="px-4 pb-4 pt-1 border-t border-[var(--border-subtle)]">
              <BotPoolSection />
            </div>
          </div>
        </div>
      </div>

      <div className="rounded-xl bg-surface border border-[var(--border-subtle)] p-4 space-y-4">
        <h2 className="text-xs font-semibold uppercase tracking-wider text-ink-muted">Security &amp; Vault</h2>
        <AeroSlider
          label="Vault Auto-Lock Timeout"
          value={cfg.vault_auto_lock_minutes}
          min={0}
          max={60}
          step={1}
          unit="min"
          formatValue={(v) => (v === 0 ? 'Never' : `${v} min`)}
          onChange={(v) => update('vault_auto_lock_minutes', v)}
        />
        <AeroToggle
          variant="vault"
          label="Lock Vault on App Switch / Blur"
          description="Automatically lock Vault whenever you switch apps or minimize."
          checked={cfg.vault_lock_on_blur}
          onChange={(v) => update('vault_lock_on_blur', v)}
        />
        <div className="pt-2 border-t border-[var(--border-subtle)] flex flex-wrap items-center justify-between gap-2">
          <span className="text-xs text-ink-2">Change your Vault password without re-uploading encrypted files.</span>
          <button
            type="button"
            onClick={() => setPwModalOpen(true)}
            className="min-h-[44px] md:min-h-[36px] px-3 rounded-xl bg-[var(--accent-vault-soft)] border border-[var(--accent-vault-border)] text-vault text-xs font-medium inline-flex items-center gap-1.5 aero-press"
          >
            <KeyRound className="w-3.5 h-3.5" /> Change Vault Password
          </button>
        </div>
        {isAndroidNative() && bioEnrolled && (
          <div className="pt-2 border-t border-[var(--border-subtle)] flex flex-wrap items-center justify-between gap-2">
            <span className="text-xs text-ink-2">Remove saved fingerprint unlock key from Android KeyStore.</span>
            <button
              type="button"
              onClick={() => void handleDisableBiometric()}
              className="min-h-[44px] md:min-h-[36px] px-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-medium text-ink inline-flex items-center gap-1.5 hover:bg-hover active:scale-[0.97]"
            >
              <Fingerprint className="w-3.5 h-3.5 text-vault" /> Disable Fingerprint Unlock
            </button>
          </div>
        )}
        <div className="pt-2 border-t border-[var(--border-subtle)] flex flex-wrap items-center justify-between gap-2">
          <span className="text-xs text-ink-2">Sign out and wipe the encrypted local Telegram session.</span>
          {!confirmLogout ? (
            <button
              type="button"
              onClick={() => setConfirmLogout(true)}
              className="min-h-[44px] md:min-h-[36px] px-3 rounded-xl bg-[var(--status-danger-soft)] text-[var(--status-danger)] text-xs font-medium inline-flex items-center gap-1.5 aero-press"
            >
              <LogOut className="w-3.5 h-3.5" /> Log Out
            </button>
          ) : (
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => { setConfirmLogout(false); setSyncFlushBlocked(false); }}
                className="min-h-[44px] md:min-h-[34px] px-2.5 rounded-lg bg-elevated text-xs text-ink-2"
              >
                Cancel
              </button>
              <button
                type="button"
                onClick={() => void handleLogout(false)}
                className="min-h-[44px] md:min-h-[34px] px-3 rounded-lg bg-[var(--status-danger-bg)] text-white hover:opacity-95 text-xs font-semibold aero-press"
              >
                Confirm Logout
              </button>
              {syncFlushBlocked && (
                <button
                  type="button"
                  onClick={() => void handleLogout(true)}
                  className="min-h-[44px] md:min-h-[34px] px-3 rounded-lg border border-[var(--status-danger)] text-[var(--status-danger)] bg-[var(--status-danger-soft)] hover:opacity-95 text-xs font-semibold aero-press"
                >
                  Force Logout (Discard Unsynced)
                </button>
              )}
            </div>
          )}
        </div>
      </div>
      <ChangeVaultPasswordModal open={pwModalOpen} onClose={() => setPwModalOpen(false)} />
    </div>
  );
}
