export type DriveType = 'normal' | 'vault';
export type ThemeMode = 'dark' | 'light' | 'high-contrast';
export type AccentPreset = 'cyan' | 'indigo' | 'emerald' | 'violet' | 'rose' | 'amber';
export type AccentColor = AccentPreset | (string & {});
export type TransferMode = 'single_user' | 'hybrid_bot';
export type FileCategory = 'all' | 'photo' | 'video' | 'doc' | 'archive' | 'audio' | 'other';

export interface NodeDTO {
  id: string;
  parent_id: string | null;
  name: string;
  node_type: 'folder' | 'file' | 'zip_folder' | 'zip_entry';
  mime_type: string;
  category: Exclude<FileCategory, 'all'>;
  size_bytes: number;
  blob_id?: string | null;
  zip_offset: number;
  zip_comp_size: number;
  zip_comp_method: number;
  part_index: number;
  part_group_id?: string | null;
  thumb_available: boolean;
  color?: string;
  playback_pos_sec: number;
  is_trashed: boolean;
  trashed_at?: number | null;
  created_at: number;
  updated_at: number;
}

export interface AppConfigDTO {
  data_dir: string;
  ram_cap_mb: number;
  transfer_mode: TransferMode;
  max_workers: number;
  split_size_bytes: number;
  repack_dead_threshold_pct: number;
  vault_auto_lock_minutes: number;
  vault_lock_on_blur: boolean;
  mount_in_place_cap_mb: number;
  show_mount_edit_warning: boolean;
  mount_lru_cache_mb: number;
  local_cache_cap_mb?: number;
  safe_gpu_fallback: boolean;
  theme: ThemeMode;
  accent_color?: AccentColor;
  default_view?: 'grid' | 'list';
  offline_mode: boolean;
  minimize_to_tray_on_close?: boolean;
  auto_mount_on_startup?: boolean;
  launch_on_system_startup?: boolean;
  custom_shortcuts?: Record<string, string>;
}

export interface StorageStatsDTO {
  total_bytes: number;
  actual_bytes?: number;
  total_files: number;
  total_folders: number;
  trash_bytes: number;
  dead_bytes: number;
  dedup_saved_bytes: number;
  by_category: Record<string, number>;
  counts_by_category: Record<string, number>;
}

export interface TransferJobDTO {
  id: string;
  node_id?: string;
  name: string;
  drive: DriveType;
  direction: 'upload' | 'download' | 'repack';
  bytes_done: number;
  bytes_total: number;
  speed_bps: number;
  parts_done: number;
  parts_total: number;
  status: 'queued' | 'running' | 'paused' | 'completed' | 'deduped' | 'failed' | 'cancelled';
  phase?: string;
  error_msg?: string;
  updated_at?: number;
}

export interface BotInfoDTO {
  id: string;
  label: string;
  username: string;
  enabled: boolean;
  degraded: boolean;
}

export interface RepackCandidateDTO {
  blob_id: string;
  folder_name?: string;
  active_files?: number;
  size_bytes: number;
  dead_bytes: number;
  dead_pct: number;
}

export interface ConflictDTO {
  id: string;
  drive: DriveType;
  row_id: string;
  local: { op: string; payload_json: string; created_at: number };
  remote: { op: string; payload_json: string; created_at: number };
}

export interface AuthStatusDTO {
  status: 'idle' | 'awaiting_otp' | 'awaiting_2fa' | 'qr_pending' | 'authenticated';
  has_credentials: boolean;
  api_id?: number;
  api_hash_hint?: string;
  logged_in: boolean;
  hint?: string;
  user?: { id: number; username?: string; phone_masked?: string };
}

export interface UpdateCheckDTO {
  current_version: string;
  latest_version: string;
  update_available: boolean;
  is_prerelease: boolean;
  platform: string;
  package_format: string;
  package_label: string;
  asset_name?: string;
  download_url?: string;
  release_url?: string;
  update_command?: string;
  release_notes?: string;
  offline?: boolean;
}
