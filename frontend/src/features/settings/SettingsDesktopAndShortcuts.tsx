import { useEffect, useMemo, useState } from 'react';
import { RotateCcw } from 'lucide-react';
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

const DEFAULT_SHORTCUTS: { id: string; keys: string; label: string }[] = [
  { id: 'upload', keys: 'Ctrl+U', label: 'Upload file' },
  { id: 'new_folder', keys: 'Ctrl+Shift+N', label: 'New folder' },
  { id: 'normal_drive', keys: '1', label: 'Normal Drive' },
  { id: 'vault_drive', keys: '2', label: 'Encrypted Vault' },
  { id: 'grid_view', keys: 'G', label: 'Grid View' },
  { id: 'list_view', keys: 'L', label: 'List View' },
  { id: 'refresh', keys: 'R', label: 'Refresh / Sync' },
];

function formatCombo(e: KeyboardEvent): string | null {
  if (['Control', 'Shift', 'Alt', 'Meta'].includes(e.key)) return null;
  const parts: string[] = [];
  if (e.ctrlKey || e.metaKey) parts.push('Ctrl');
  if (e.shiftKey) parts.push('Shift');
  if (e.altKey) parts.push('Alt');
  const k = e.key.length === 1 ? e.key.toUpperCase() : e.key;
  parts.push(k);
  return parts.join('+');
}

export function SettingsDesktopAndShortcuts({ cfg, update }: SettingsDesktopAndShortcutsProps) {
  const [recordingId, setRecordingId] = useState<string | null>(null);
  const custom = useMemo(() => cfg.custom_shortcuts ?? {}, [cfg.custom_shortcuts]);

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
      update('custom_shortcuts', { ...custom, [recordingId]: combo });
      setRecordingId(null);
    };
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  }, [recordingId, custom, update]);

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
              className="min-h-[30px] px-2.5 rounded-lg bg-elevated border border-[var(--border-subtle)] text-[11px] text-ink-2 hover:text-ink inline-flex items-center gap-1"
            >
              <RotateCcw className="w-3 h-3" /> Reset Defaults
            </button>
          )}
        </div>
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 text-xs">
          {DEFAULT_SHORTCUTS.map((s) => {
            const active = recordingId === s.id;
            const binding = custom[s.id] ?? s.keys;
            return (
              <div key={s.id} className="flex items-center justify-between gap-2 rounded-lg bg-elevated border border-[var(--border-subtle)] px-2.5 py-2">
                <span className="text-ink-2">{s.label}</span>
                <button
                  type="button"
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
