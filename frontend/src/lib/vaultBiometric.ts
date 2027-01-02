import { registerPlugin } from '@capacitor/core';
import { isAndroidNative } from './platform';

interface VaultBiometricNative {
  isAvailable(): Promise<{ available: boolean; enrolled: boolean; status: number }>;
  enrollSecret(opts: { secret: string }): Promise<{ enrolled: boolean }>;
  unlockSecret(): Promise<{ secret: string }>;
  wipeBiometricSecret(): Promise<{ wiped: boolean }>;
}

const VaultBiometric = registerPlugin<VaultBiometricNative>('VaultBiometric');

function toBase64Utf8(text: string): string {
  const bytes = new TextEncoder().encode(text);
  let bin = '';
  for (let i = 0; i < bytes.length; i += 1) bin += String.fromCharCode(bytes[i]);
  return btoa(bin);
}

function fromBase64Utf8(b64: string): string {
  const bin = atob(b64);
  const bytes = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i += 1) bytes[i] = bin.charCodeAt(i);
  return new TextDecoder().decode(bytes);
}

export async function getVaultBiometricStatus(): Promise<{ available: boolean; enrolled: boolean }> {
  if (!isAndroidNative()) return { available: false, enrolled: false };
  try {
    const res = await VaultBiometric.isAvailable();
    return { available: Boolean(res.available), enrolled: Boolean(res.enrolled) };
  } catch {
    return { available: false, enrolled: false };
  }
}

export async function enrollVaultBiometric(password: string): Promise<boolean> {
  if (!isAndroidNative() || !password) return false;
  const res = await VaultBiometric.enrollSecret({ secret: toBase64Utf8(password) });
  return Boolean(res.enrolled);
}

export async function unlockVaultBiometric(): Promise<string> {
  if (!isAndroidNative()) throw new Error('Biometrics unavailable on this platform.');
  const res = await VaultBiometric.unlockSecret();
  if (!res.secret) throw new Error('Empty biometric secret.');
  return fromBase64Utf8(res.secret);
}

export async function wipeVaultBiometric(): Promise<boolean> {
  if (!isAndroidNative()) return true;
  const res = await VaultBiometric.wipeBiometricSecret();
  return Boolean(res?.wiped ?? true);
}
