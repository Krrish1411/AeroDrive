import { AeroSlider } from '../../components/ui/AeroSlider';
import { AeroToggle } from '../../components/ui/AeroToggle';
import { isDesktopPlatform, isLinuxDesktop } from '../../lib/platform';
import type { AppConfigDTO } from '../../lib/types';
import { MountStatusSection } from './MountStatusSection';
import { PcSyncSection } from './PcSyncSection';

interface SettingsDesktopAndShortcutsProps {
  cfg: AppConfigDTO;
  update: <K extends keyof AppConfigDTO>(key: K, value: AppConfigDTO[K]) => void;
}

const SHORTCUTS: { keys: string; label: string }[] = [
  { keys: 'Ctrl+K', label: 'Search files' },
  { keys: 'Ctrl+U', label: 'Upload file' },
  { keys: 'Ctrl+Shift+N', label: 'New folder' },
  { keys: '1', label: 'Normal Drive' },
  { keys: '2', label: 'Encrypted Vault' },
  { keys: 'G', label: 'Grid View' },
  { keys: 'L', label: 'List View' },
  { keys: 'R', label: 'Refresh / Sync' },
  { keys: 'Esc', label: 'Close modal' },
];

export function SettingsDesktopAndShortcuts({ cfg, update }: SettingsDesktopAndShortcutsProps) {
  if (!isDesktopPlatform()) return null;

  return (
    <div className="space-y-4">
      <div className="rounded-xl bg-surface border border-[var(--border-subtle)] p-4 space-y-4">
        <h2 className="text-xs font-semibold uppercase tracking-wider text-ink-muted">Desktop &amp; Drive Mount</h2>
        {isLinuxDesktop() && (
          <>
            <AeroSlider
              label="Mount In-Place Edit Cap"
              value={cfg.mount_in_place_cap_mb}
              min={10}
              max={50}
              step={5}
              unit="MB"
              onChange={(v) => update('mount_in_place_cap_mb', v)}
            />
            <AeroToggle
              label="Show Bandwidth Warning on Mount Edits"
              checked={cfg.show_mount_edit_warning}
              onChange={(v) => update('show_mount_edit_warning', v)}
            />
            <AeroToggle
              label="Linux Safe GPU Fallback"
              description="Disable hardware WebKitGTK compositing if rendering glitches occur."
              checked={cfg.safe_gpu_fallback}
              onChange={(v) => update('safe_gpu_fallback', v)}
            />
          </>
        )}
        <MountStatusSection />
      </div>

      <PcSyncSection />

      <div className="rounded-xl bg-surface border border-[var(--border-subtle)] p-4 space-y-3">
        <h2 className="text-xs font-semibold uppercase tracking-wider text-ink-muted">Keyboard Shortcuts</h2>
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 text-xs">
          {SHORTCUTS.map((s) => (
            <div key={s.keys} className="flex items-center justify-between gap-2 rounded-lg bg-elevated border border-[var(--border-subtle)] px-2.5 py-2">
              <span className="text-ink-2">{s.label}</span>
              <kbd className="px-1.5 py-0.5 rounded bg-surface border border-[var(--border-strong)] font-mono text-[10px] text-drive">
                {s.keys}
              </kbd>
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}
