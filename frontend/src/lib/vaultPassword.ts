/**
 * Mirrors backend/internal/crypto/password.go complexity rules for Vault master passwords.
 */
export const VAULT_MIN_PASSWORD_LENGTH = 10;

export function isStrongVaultPassword(pw: string): boolean {
  return (
    pw.length >= VAULT_MIN_PASSWORD_LENGTH &&
    /[A-Z]/.test(pw) &&
    /[a-z]/.test(pw) &&
    /\d/.test(pw) &&
    /[^A-Za-z0-9\s]/.test(pw)
  );
}
