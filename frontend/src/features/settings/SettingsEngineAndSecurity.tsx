import { useState } from 'react';
import { KeyRound, LogOut } from 'lucide-react';
import { AeroSlider } from '../../components/ui/AeroSlider';
import { AeroToggle } from '../../components/ui/AeroToggle';
import { apiRequest } from '../../lib/api';
import { isAndroidNative } from '../../lib/platform';
import type { AppConfigDTO } from '../../lib/types';
import { ChangeVaultPasswordModal } from '../vault/ChangeVaultPasswordModal';

interface SettingsEngineAndSecurityProps {
  cfg: AppConfigDTO;
  update: <K extends keyof AppConfigDTO>(key: K, value: AppConfigDTO[K]) => void;
}

export function SettingsEngineAndSecurity({ cfg, update }: SettingsEngineAndSecurityProps) {
  const [confirmLogout, setConfirmLogout] = useState(false);
  const [pwModalOpen, setPwModalOpen] = useState(false);

  const handleLogout = async () => {
    await apiRequest('/api/v1/auth/logout', { method: 'POST' }).catch(() => undefined);
    window.location.reload();
  };

  return (
    <div className="space-y-4">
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
        <AeroSlider
          label="Repack Dead-Space Threshold"
          value={cfg.repack_dead_threshold_pct}
          min={10}
          max={70}
          step={5}
          unit="%"
          onChange={(v) => update('repack_dead_threshold_pct', v)}
        />
        <AeroToggle
          label="Offline Read-Only Mode"
          description="Pause remote Telegram writes and browse local VFS index safely."
          checked={cfg.offline_mode}
          onChange={(v) => update('offline_mode', v)}
        />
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
          description="Zeroize the in-RAM vault key whenever the app moves to background."
          checked={cfg.vault_lock_on_blur}
          onChange={(v) => update('vault_lock_on_blur', v)}
        />
        <div className="pt-2 border-t border-[var(--border-subtle)] flex flex-wrap items-center justify-between gap-2">
          <span className="text-xs text-ink-2">Change your Vault password without re-uploading encrypted files.</span>
          <button
            type="button"
            onClick={() => setPwModalOpen(true)}
            className="min-h-[36px] px-3 rounded-xl bg-[var(--accent-vault-soft)] border border-[var(--accent-vault-border)] text-vault text-xs font-medium inline-flex items-center gap-1.5 aero-press"
          >
            <KeyRound className="w-3.5 h-3.5" /> Change Vault Password
          </button>
        </div>
        <div className="pt-2 border-t border-[var(--border-subtle)] flex flex-wrap items-center justify-between gap-2">
          <span className="text-xs text-ink-2">Sign out and wipe the encrypted local Telegram session.</span>
          {!confirmLogout ? (
            <button
              type="button"
              onClick={() => setConfirmLogout(true)}
              className="min-h-[36px] px-3 rounded-xl bg-[var(--status-danger-soft)] text-[var(--status-danger)] text-xs font-medium inline-flex items-center gap-1.5 aero-press"
            >
              <LogOut className="w-3.5 h-3.5" /> Log Out
            </button>
          ) : (
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => setConfirmLogout(false)}
                className="min-h-[34px] px-2.5 rounded-lg bg-elevated text-xs text-ink-2"
              >
                Cancel
              </button>
              <button
                type="button"
                onClick={() => void handleLogout()}
                className="min-h-[34px] px-3 rounded-lg bg-[var(--status-danger)] text-white text-xs font-semibold aero-press"
              >
                Confirm Logout
              </button>
            </div>
          )}
        </div>
      </div>
      <ChangeVaultPasswordModal open={pwModalOpen} onClose={() => setPwModalOpen(false)} />
    </div>
  );
}
