import { ApiError } from './api';
import { formatNativeTransferError } from './nativeErrorMap';

const API_CODE_MESSAGES: Record<string, string> = {
  ERR_OFFLINE_READ_ONLY: 'You are offline (read-only mode). Reconnect to make changes.',
  OFFLINE_READ_ONLY: 'You are offline (read-only mode). Reconnect to make changes.',
  VAULT_LOCKED: 'Encrypted Vault is locked. Unlock it to continue.',
  ERR_VAULT_LOCKED: 'Encrypted Vault is locked. Unlock it to continue.',
  VAULT_NOT_INITIALIZED: 'Encrypted Vault has not been set up yet.',
  VAULT_ALREADY_INITIALIZED: 'An Encrypted Vault already exists on this account.',
  VAULT_PASSWORD_SYNC_CONFLICT: 'Vault password changed on another device. Sync and try again.',
  ERR_VAULT_INVALID_PASSWORD: 'Incorrect Vault password or recovery phrase.',
  INVALID_CREDENTIALS: 'Invalid Telegram API credentials. Please check your API ID and Hash.',
  ERR_FLOOD_WAIT: 'Telegram asked us to slow down. Please wait a moment and try again.',
  FLOOD_WAIT: 'Telegram asked us to slow down. Please wait a moment and try again.',
  ERR_ZIP_VOLUME_TOO_LARGE: 'This folder bundle exceeds the 1.9 GB Telegram volume limit.',
  ERR_FILE_EXCEEDS_PART_LIMIT: 'This file exceeds the single-part Telegram upload limit.',
  REPACK_HAS_TRASHED: 'This folder still contains trashed files. Remove them to optimize.',
  SYNC_FLUSH_FAILED: 'Could not finish syncing changes to Telegram. Check your connection.',
};

const GO_PREFIX_RE = /^(?:[a-z][a-z0-9_]*\.){1,4}[a-z0-9_]+:\s*/i;
const HTTP_STATUS_PREFIX_RE = /^(?:HTTP\s+\d{3}|Error):\s*/i;

export function formatUserError(
  err: unknown,
  fallback = 'Something went wrong. Please try again.'
): string {
  if (err instanceof ApiError && err.code && API_CODE_MESSAGES[err.code]) {
    return API_CODE_MESSAGES[err.code];
  }

  const nativeMsg = formatNativeTransferError(err, '');
  if (
    nativeMsg &&
    nativeMsg !== (err instanceof Error ? err.message.trim() : typeof err === 'string' ? err.trim() : '')
  ) {
    return nativeMsg;
  }

  const raw = err instanceof Error ? err.message : typeof err === 'string' ? err : '';
  const firstLine = raw.split(/\r?\n/, 1)[0]?.trim() ?? '';
  if (!firstLine) return fallback;

  for (const [code, msg] of Object.entries(API_CODE_MESSAGES)) {
    if (firstLine.includes(code)) return msg;
  }

  const cleaned = firstLine
    .replace(HTTP_STATUS_PREFIX_RE, '')
    .replace(GO_PREFIX_RE, '')
    .replace(/\s+at\s+\S+:\d+.*$/i, '')
    .trim();

  if (!cleaned || /^internal server error$/i.test(cleaned)) {
    return fallback;
  }
  return cleaned;
}
