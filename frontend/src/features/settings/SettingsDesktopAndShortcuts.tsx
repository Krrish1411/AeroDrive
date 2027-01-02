import { useEffect, useMemo, useState } from 'react';
import { Power, RotateCcw } from 'lucide-react';
import { AeroSlider } from '../../components/ui/AeroSlider';
import { AeroToggle } from '../../components/ui/AeroToggle';
import { isDesktopPlatform, isLinuxDesktop } from '../../lib/platform';
import { useUiStore } from '../../stores/useUiStore';
import type { AppConfigDTO } from '../../lib/types';
import { MountStatusSection } from './MountStatusSection';
import { PcSyncSection } from './PcSyncSection';

type DesktopBridgeLifecycle = {
  SetAutostart?: (enabled: boolean) => Promise<void>;
  GetAutostart?: () => Promise<boolean>;
  QuitApp?: () => Promise<void>;
};

function getDesktopBridge(): DesktopBridgeLifecycle | undefined {
  return (window as unknown as { go?: { main?: { DesktopBridge?: DesktopBridgeLifecycle } } }).go?.main?.DesktopBridge;
}

interface SettingsDesktopAndShortcutsProps {
  cfg: AppConfigDTO;
  update: <K extends keyof AppConfigDTO>(key: K, value: AppConfigDTO[K]) => void;
}

const DEFAULT_SHORTCUTS: { id: string; keys: string; label: string }[] = [
  { id: 'upload', keys: 'Ctrl+U', label: 'Upload file' },
  { id: 'new_folder', keys: 'Ctrl+Shift+N', label: 'New folder' },
  { id: 'normal_drive', keys: '1', label: 'Normal Drive' },
  { id: 'vault_drive', keys: '2', label: 'Encrypted Vault' },
  { id: 'grid_view', keys: 'G', label: 'Grid View' },
  { id: 'list_view', keys: 'L', label: 'List View' },
  { id: 'refresh', keys: 'R', label: 'Refresh / Sync' },
];

const RESERVED_COMBOS = new Set([
  'escape', 'tab', 'enter', 'backspace', 'delete', 'space', 'f2',
  'arrowup', 'arrowdown', 'arrowleft', 'arrowright', 'home', 'end',
  'shift+delete', 'ctrl+shift+c', 'ctrl+shift+v',
  'ctrl+c', 'ctrl+x', 'ctrl+v', 'ctrl+a', 'ctrl+k',
]);

function formatCombo(e: KeyboardEvent): string | null {
  if (['Control', 'Shift', 'Alt', 'Meta'].includes(e.key)) return null;
  const parts: string[] = [];
  if (e.ctrlKey || e.metaKey) parts.push('Ctrl');
  if (e.shiftKey) parts.push('Shift');
  if (e.altKey) parts.push('Alt');
  const k = e.key === ' ' ? 'Space' : e.key.length === 1 ? e.key.toUpperCase() : e.key;
  parts.push(k);
  return parts.join('+');
}

export function SettingsDesktopAndShortcuts({ cfg, update }: SettingsDesktopAndShortcutsProps) {
  const [recordingId, setRecordingId] = useState<string | null>(null);
  const [confirmQuit, setConfirmQuit] = useState(false);
  const showToast = useUiStore((s) => s.showToast);
  const custom = useMemo(() => cfg.custom_shortcuts ?? {}, [cfg.custom_shortcuts]);

  useEffect(() => {
    const getAutostart = getDesktopBridge()?.GetAutostart;
    if (!getAutostart) return;
    let active = true;
    void getAutostart()
      .then((enabled) => {
        if (active && Boolean(cfg.launch_on_system_startup) !== Boolean(enabled)) {
          update('launch_on_system_startup', Boolean(enabled));
        }
      })
      .catch(() => undefined);
    return () => {
      active = false;
    };
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    if (!recordingId) return;
    const onKey = (e: KeyboardEvent) => {
      e.preventDefault();
      e.stopPropagation();
      if (e.key === 'Escape') {
        setRecordingId(null);
        return;
      }
      const combo = formatCombo(e);
      if (!combo) return;
      const norm = combo.toLowerCase();
      if (RESERVED_COMBOS.has(norm)) {
        showToast(`"${combo}" is reserved by AeroDrive and cannot be reassigned.`);
        return;
      }
      const conflict = DEFAULT_SHORTCUTS.find(
        (s) => s.id !== recordingId && (custom[s.id] ?? s.keys).toLowerCase() === norm
      );
      if (conflict) {
        showToast(`"${combo}" is already assigned to "${conflict.label}".`);
        return;
      }
      update('custom_shortcuts', { ...custom, [recordingId]: combo });
      setRecordingId(null);
    };
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  }, [recordingId, custom, update, showToast]);

  if (!isDesktopPlatform()) return null;

  return (
    <div className="space-y-4">
      <div className="rounded-xl bg-surface border border-[var(--border-subtle)] p-4 space-y-4">
        <h2 className="text-xs font-semibold uppercase tracking-wider text-ink-muted">Desktop &amp; Drive Mount</h2>
        {isLinuxDesktop() && (
          <>
            <AeroSlider label="Mount In-Place Edit Cap" value={cfg.mount_in_place_cap_mb} min={10} max={50} step={5} unit="MB" onChange={(v) => update('mount_in_place_cap_mb', v)} />
            <AeroToggle label="Show Bandwidth Warning on Mount Edits" checked={cfg.show_mount_edit_warning} onChange={(v) => update('show_mount_edit_warning', v)} />
            <AeroToggle label="Linux Safe GPU Fallback" description="Disable hardware WebKitGTK compositing if rendering glitches occur." checked={cfg.safe_gpu_fallback} onChange={(v) => update('safe_gpu_fallback', v)} />
          </>
        )}
        <MountStatusSection />
      </div>

      <div className="rounded-xl bg-surface border border-[var(--border-subtle)] p-4 space-y-4">
        <h2 className="text-xs font-semibold uppercase tracking-wider text-ink-muted">Desktop Background &amp; Startup</h2>
        <AeroToggle
          label="Keep running in System Tray on close"
          description="Closing the window hides it to the system tray so Mounted FUSE Drive & PC Auto-Sync stay active."
          checked={cfg.minimize_to_tray_on_close ?? true}
          onChange={(v) => update('minimize_to_tray_on_close', v)}
        />
        <AeroToggle
          label="Launch minimized on system startup"
          description="Starts AeroDrive silently in the background when you log in to your desktop."
          checked={Boolean(cfg.launch_on_system_startup)}
          onChange={(v) => update('launch_on_system_startup', v)}
        />
        <div className="pt-1 border-t border-[var(--border-subtle)]">
          {!confirmQuit ? (
            <button
              type="button"
              onClick={() => setConfirmQuit(true)}
              className="min-h-[44px] sm:min-h-[36px] inline-flex items-center gap-2 rounded-lg border border-[var(--status-danger)]/40 bg-[var(--status-danger)]/10 px-3 text-xs font-medium text-[var(--status-danger)] hover:bg-[var(--status-danger)]/20 transition-colors"
            >
              <Power className="w-3.5 h-3.5" />
              Quit AeroDrive Completely
            </button>
          ) : (
            <div className="flex flex-wrap items-center gap-2">
              <button
                type="button"
                onClick={() => void getDesktopBridge()?.QuitApp?.()}
                className="min-h-[44px] sm:min-h-[36px] inline-flex items-center gap-2 rounded-lg bg-[var(--status-danger-bg)] px-3 text-xs font-semibold text-white hover:opacity-95 transition-opacity"
              >
                <Power className="w-3.5 h-3.5" />
                Confirm Quit
              </button>
              <button
                type="button"
                onClick={() => setConfirmQuit(false)}
                className="min-h-[44px] sm:min-h-[36px] rounded-lg bg-elevated border border-[var(--border-subtle)] px-3 text-xs font-medium text-ink-2 hover:text-ink"
              >
                Cancel
              </button>
            </div>
          )}
        </div>
      </div>

      <PcSyncSection />

      <div className="rounded-xl bg-surface border border-[var(--border-subtle)] p-4 space-y-3">
        <div className="flex items-center justify-between gap-2">
          <div>
            <h2 className="text-xs font-semibold uppercase tracking-wider text-ink-muted">Keyboard Shortcuts</h2>
            <p className="text-[11px] text-ink-muted">Click any key badge to rebind. Press Esc to cancel.</p>
          </div>
          {Object.keys(custom).length > 0 && (
            <button
              type="button"
              onClick={() => update('custom_shortcuts', {})}
              className="min-h-[44px] sm:min-h-[30px] px-2.5 rounded-lg bg-elevated border border-[var(--border-subtle)] text-[11px] text-ink-2 hover:text-ink inline-flex items-center gap-1"
            >
              <RotateCcw className="w-3 h-3" /> Reset Defaults
            </button>
          )}
        </div>
        <p role="status" aria-live="polite" className="sr-only">
          {recordingId
            ? `Recording shortcut for ${DEFAULT_SHORTCUTS.find((s) => s.id === recordingId)?.label ?? recordingId}. Press desired key or Escape to cancel.`
            : ''}
        </p>
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 text-xs">
          {DEFAULT_SHORTCUTS.map((s) => {
            const active = recordingId === s.id;
            const binding = custom[s.id] ?? s.keys;
            return (
              <div key={s.id} className="flex items-center justify-between gap-2 rounded-lg bg-elevated border border-[var(--border-subtle)] px-2.5 py-2">
                <span className="text-ink-2">{s.label}</span>
                <button
                  type="button"
                  aria-label={`Rebind ${s.label} shortcut (currently ${binding})`}
                  onClick={() => setRecordingId(active ? null : s.id)}
                  className={`px-2 py-0.5 rounded font-mono text-[10px] border transition-colors ${
                    active
                      ? 'bg-drive text-canvas border-drive'
                      : 'bg-surface border-[var(--border-strong)] text-drive hover:border-drive'
                  }`}
                >
                  {active ? 'Press key...' : binding}
                </button>
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
}
