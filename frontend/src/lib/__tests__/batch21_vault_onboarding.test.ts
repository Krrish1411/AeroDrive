import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';
import { isStrongVaultPassword } from '../vaultPassword';

const src = (rel: string) => readFileSync(resolve(process.cwd(), 'src', rel), 'utf8');

describe('Batch 21 frontend vault unlock, onboarding & auth flows', () => {
  it('M-H04: VaultUnlockGate guards handleBiometricUnlock with submittingRef and narrows cancel regex', () => {
    const code = src('features/vault/VaultUnlockGate.tsx');
    expect(code).toMatch(/handleBiometricUnlock\s*=\s*useCallback\(async \(\) => \{\s*if \(submittingRef\.current \|\| busy\) return;\s*submittingRef\.current = true;/);
    expect(code).not.toContain('/cancel|password|dismiss|paused/i');
    expect(code).toContain('/user_cancel|negative_button|biometric_dismissed|biometric_paused|ERR_CANCELLED|cancelled|canceled/i');
  });

  it('M2-H37: PasswordRuleList uses progressbar ARIA, distinct Check/Circle icons, and sr-only status', () => {
    const list = src('features/vault/PasswordRuleList.tsx');
    const setup = src('features/vault/VaultSetupWizard.tsx');
    const change = src('features/vault/ChangeVaultPasswordModal.tsx');
    expect(list).toContain('role="progressbar"');
    expect(list).toContain('aria-valuenow={pct}');
    expect(list).toContain("r.ok ? 'Met: ' : 'Not met: '");
    expect(list).toContain('<Circle aria-hidden="true"');
    expect(setup).toContain('<PasswordRuleList rules={rules} />');
    expect(change).toContain('<PasswordRuleList rules={rules} compact />');
  });

  it('M3-H24: onboarding, storage, and settings inputs preserve focus-visible rings', () => {
    const files = [
      'features/onboarding/ApiGuideModal.tsx',
      'features/onboarding/PhoneOtpForm.tsx',
      'features/onboarding/StepOneApiSetup.tsx',
      'features/onboarding/TwoFactorModal.tsx',
      'features/storage/StorageChannelModal.tsx',
      'features/settings/BotPoolSection.tsx',
      'features/settings/SettingsAppearanceAndStorage.tsx',
    ];
    for (const f of files) {
      const code = src(f);
      expect(code, f).not.toContain('focus:outline-none focus:border-drive');
    }
  });

  it('M-M16 & M3-M73: PhoneOtpForm uses resendCooldown timeout and waits for resend promise', () => {
    const form = src('features/onboarding/PhoneOtpForm.tsx');
    const login = src('features/onboarding/LoginScreen.tsx');
    expect(form).toContain('onResendCode: () => Promise<boolean>;');
    expect(form).toContain('if (ok) setResendCooldown(30);');
    expect(form).toContain('window.setTimeout(() => setResendCooldown');
    expect(login).toContain('onResendCode={async () => {');
  });

  it('M2-M66: credential and password inputs expose visibility toggles and aria-invalid/aria-describedby', () => {
    for (const f of [
      'features/vault/VaultUnlockGate.tsx',
      'features/vault/VaultSetupWizard.tsx',
      'features/vault/ChangeVaultPasswordModal.tsx',
      'features/onboarding/ApiGuideModal.tsx',
      'features/onboarding/StepOneApiSetup.tsx',
      'features/settings/BotPoolSection.tsx',
    ]) {
      const code = src(f);
      expect(code, f).toContain('aria-invalid=');
      expect(code, f).toContain('aria-describedby=');
      expect(code, f).toContain('<EyeOff');
    }
  });

  it('M2-M67: tab switchers expose tablist/tab/aria-selected and Arrow-key handlers', () => {
    for (const f of [
      'features/vault/VaultUnlockGate.tsx',
      'features/onboarding/LoginScreen.tsx',
      'features/settings/VfsSnapshotPicker.tsx',
      'features/settings/QrConfigTransferModal.tsx',
    ]) {
      const code = src(f);
      expect(code, f).toContain('role="tablist"');
      expect(code, f).toContain('role="tab"');
      expect(code, f).toContain("e.key === 'ArrowLeft'");
      expect(code, f).toContain('role="tabpanel"');
    }
  });

  it('M3-M07, M-L06, M2-L41 & M3-L18: ChangeVaultPasswordModal isolates biometric wipe, rejects whitespace symbols, uses h2, and 44px toggle', () => {
    const code = src('features/vault/ChangeVaultPasswordModal.tsx');
    expect(code).toContain('Could not clear old biometrics');
    expect(code).toContain('/[^A-Za-z0-9\\s]/');
    expect(code).toContain('<h2 className="text-sm font-semibold text-ink">Change Vault Password</h2>');
    expect(code).toContain('min-h-[44px] sm:min-h-0 px-1 inline-flex items-center shrink-0');
    expect(isStrongVaultPassword('Abcdefg12 ')).toBe(false);
    expect(isStrongVaultPassword('Abcdefg12!')).toBe(true);
  });

  it('M3-M43, M3-M45, M3-M75, M2-L12, M3-L31 & M-L20: LoginScreen/QrConfig/VaultSetupWizard guards and dynamic qrcode', () => {
    const login = src('features/onboarding/LoginScreen.tsx');
    const qr = src('features/settings/QrConfigTransferModal.tsx');
    const setup = src('features/vault/VaultSetupWizard.tsx');
    expect(login).not.toMatch(/^import QRCode from 'qrcode'/m);
    expect(qr).not.toMatch(/^import QRCode from 'qrcode'/m);
    expect(login).toContain("await import('qrcode')".replace('await ', ''));
    expect(qr).toContain("await import('qrcode')");
    expect(login).toContain('qrStartingRef.current');
    expect(login).toContain('aria-label="Edit Telegram API credentials"');
    expect(login).toContain('min-h-[44px] sm:min-h-[40px]');
    expect(login).toMatch(/if \(twoFactorOpen\) \{[^}]*return; \}/);
    expect(setup).toContain('onClick={discardAndClose}');
  });
});
