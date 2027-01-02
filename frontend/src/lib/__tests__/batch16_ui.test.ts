import { describe, expect, it } from 'vitest';
import { ErrorBoundary } from '../../components/ui/ErrorBoundary';
import { resolveAccentPalette } from '../accentPalettes';
import { useVaultStore } from '../../stores/useVaultStore';
import { useTransferStore } from '../../stores/useTransferStore';

function relLuminance(hex: string): number {
  const clean = hex.replace('#', '');
  const rgb = [0, 2, 4].map((i) => parseInt(clean.slice(i, i + 2), 16) / 255);
  const lin = rgb.map((c) => (c <= 0.03928 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4)));
  return 0.2126 * lin[0] + 0.7152 * lin[1] + 0.0722 * lin[2];
}

function contrast(a: string, b: string): number {
  const hi = Math.max(relLuminance(a), relLuminance(b));
  const lo = Math.min(relLuminance(a), relLuminance(b));
  return (hi + 0.05) / (lo + 0.05);
}

describe('Batch 16 frontend hardening', () => {
  it('ErrorBoundary derives fallback state from render errors', () => {
    const next = ErrorBoundary.getDerivedStateFromError(new Error('Chunk failed'));
    expect(next.hasError).toBe(true);
    expect(next.message).toBe('Chunk failed');
  });

  it('clamps custom hex accents to WCAG >= 4.5:1 across dark and light themes', () => {
    const lightYellow = resolveAccentPalette('#ffff00', 'light');
    expect(contrast(lightYellow.drive, '#f8fafc')).toBeGreaterThanOrEqual(4.5);
    const darkNavy = resolveAccentPalette('#0b1220', 'dark');
    expect(contrast(darkNavy.drive, '#0b1220')).toBeGreaterThanOrEqual(4.5);
  });

  it('supports vault lock/unlock and transfer store lifecycle smoke checks', () => {
    useVaultStore.getState().markUnlocked(60);
    expect(useVaultStore.getState().unlocked).toBe(true);
    useVaultStore.getState().markLocked();
    expect(useVaultStore.getState().unlocked).toBe(false);

    useTransferStore.getState().clearAll();
    useTransferStore.getState().setQueuePaused(true);
    expect(useTransferStore.getState().queuePaused).toBe(true);
    useTransferStore.getState().setQueuePaused(false);
  });
});
