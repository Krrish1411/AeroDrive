import { describe, expect, it } from 'vitest';
import { ACCENT_PALETTES, resolveAccentPalette } from '../accentPalettes';
import { markUploadJobCancelled } from '../uploadRunner';
import { useTransferStore } from '../../stores/useTransferStore';

function relativeLuminance(hex: string): number {
  const n = parseInt(hex.slice(1), 16);
  const chan = [(n >> 16) & 255, (n >> 8) & 255, n & 255].map((v) => {
    const s = v / 255;
    return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4);
  });
  return 0.2126 * chan[0] + 0.7152 * chan[1] + 0.0722 * chan[2];
}

function contrastRatio(hexA: string, hexB: string): number {
  const l1 = relativeLuminance(hexA);
  const l2 = relativeLuminance(hexB);
  const [hi, lo] = l1 > l2 ? [l1, l2] : [l2, l1];
  return (hi + 0.05) / (lo + 0.05);
}

describe('rc40 regressions', () => {
  it('enforces WCAG AA (>= 4.5:1) contrast on all light-mode accent presets against white', () => {
    for (const preset of ACCENT_PALETTES) {
      const tokens = resolveAccentPalette(preset.id, 'light');
      const ratio = contrastRatio(tokens.drive, '#ffffff');
      expect(ratio, `${preset.id} light (${tokens.drive})`).toBeGreaterThanOrEqual(4.5);
    }
  });

  it('marks cancelled upload jobs and removes them cleanly on clearCompleted', () => {
    const store = useTransferStore.getState();
    store.clearAll();
    store.addJob({
      id: 'cancel-test-1',
      name: 'big.zip',
      drive: 'normal',
      direction: 'upload',
      bytes_done: 0,
      bytes_total: 1024,
      speed_bps: 0,
      parts_done: 0,
      parts_total: 1,
      status: 'queued',
    });
    store.updateJobStatus('cancel-test-1', 'cancelled');
    expect(useTransferStore.getState().jobs.find((j) => j.id === 'cancel-test-1')?.status).toBe('cancelled');
    store.clearCompleted();
    expect(useTransferStore.getState().jobs.find((j) => j.id === 'cancel-test-1')).toBeUndefined();
    // Explicit helper call must be idempotent and safe.
    expect(() => markUploadJobCancelled('cancel-test-1')).not.toThrow();
  });
});
