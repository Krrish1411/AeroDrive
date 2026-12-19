import { apiRequest } from './api';
import { APP_VERSION } from './version';
import type { UpdateCheckDTO } from './types';
import { useUiStore } from '../stores/useUiStore';

const SEEN_NOTICE_KEY = 'aerodrive_seen_notice_version';
const SKIPPED_UPDATE_KEY = 'aerodrive_skipped_update_version';

export function skipUpdateVersion(version: string): void {
  try {
    localStorage.setItem(SKIPPED_UPDATE_KEY, version);
  } catch {
    // localStorage unavailable.
  }
}

/** Shows the version notice once per release and silently checks GitHub for updates. */
export function runBootNoticeAndUpdateCheck(): void {
  try {
    if (localStorage.getItem(SEEN_NOTICE_KEY) !== APP_VERSION) {
      useUiStore.getState().setNoticeOpen(true);
    }
  } catch {
    // localStorage unavailable.
  }
  void apiRequest<UpdateCheckDTO>('/api/v1/system/update-check')
    .then((res) => {
      if (!res.update_available) return;
      let skipped: string | null = null;
      try {
        skipped = localStorage.getItem(SKIPPED_UPDATE_KEY);
      } catch {
        // localStorage unavailable.
      }
      if (skipped !== res.latest_version) {
        useUiStore.getState().setUpdateModalInfo(res);
      }
    })
    .catch(() => {
      // Silent background check: never show error toasts when offline.
    });
}
