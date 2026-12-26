import { beforeEach, describe, expect, it } from 'vitest';
import {
  enrollVaultBiometric,
  getVaultBiometricStatus,
  wipeVaultBiometric,
} from '../vaultBiometric';
import { useVaultStore } from '../../stores/useVaultStore';

function isStrongVaultPassword(pw: string): boolean {
  return (
    pw.length >= 10 &&
    /[A-Z]/.test(pw) &&
    /[a-z]/.test(pw) &&
    /\d/.test(pw) &&
    /[^A-Za-z0-9]/.test(pw)
  );
}

describe('vaultBiometric non-Android fallback', () => {
  it('returns unavailable status and skips enrollment safely', async () => {
    await expect(getVaultBiometricStatus()).resolves.toEqual({
      available: false,
      enrolled: false,
    });
    await expect(enrollVaultBiometric('TestPass123!')).resolves.toBe(false);
    await expect(wipeVaultBiometric()).resolves.toBeUndefined();
  });
});

describe('useVaultStore lock/unlock transitions', () => {
  beforeEach(() => {
    useVaultStore.setState({
      initialized: false,
      unlocked: false,
      autoLockSec: 120,
      remainingSec: 120,
      lockOnBlur: true,
      isFilePickerOpen: false,
    });
  });

  it('tracks initialized, unlocked countdown, and locked reset', () => {
    useVaultStore.getState().markInitialized(true);
    expect(useVaultStore.getState().initialized).toBe(true);
    expect(useVaultStore.getState().unlocked).toBe(false);

    useVaultStore.getState().markUnlocked(120);
    expect(useVaultStore.getState().unlocked).toBe(true);
    expect(useVaultStore.getState().remainingSec).toBe(120);

    useVaultStore.getState().markLocked();
    expect(useVaultStore.getState().unlocked).toBe(false);
    expect(useVaultStore.getState().remainingSec).toBe(0);
  });
});

describe('Vault password complexity rules', () => {
  it('rejects 8-char weak passwords and accepts 10+ char mixed passwords', () => {
    expect(isStrongVaultPassword('Pass12!a')).toBe(false);
    expect(isStrongVaultPassword('alllowercase1!')).toBe(false);
    expect(isStrongVaultPassword('NoSymbols1234')).toBe(false);
    expect(isStrongVaultPassword('AeroDrive!2026')).toBe(true);
  });
});
