import { useFocusTrap } from '../../hooks/useFocusTrap';
import { useAnimatedPresence } from '../../hooks/useAnimatedPresence';
import { useRef, useEffect, useState, type FormEvent } from 'react';
import { CheckCircle2, Database, Plus, Radio, RefreshCw, X } from 'lucide-react';
import { apiRequest } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';
import { scrollIntoViewRespectingMotion } from '../../lib/scrollIntoViewRespectingMotion';
import { useDriveStore } from '../../stores/useDriveStore';
import { useTransferStore } from '../../stores/useTransferStore';
import { useUiStore } from '../../stores/useUiStore';
import { EmptyDbRebuildPrompt } from './EmptyDbRebuildPrompt';

interface StorageChannelSummary {
  id: number;
  title: string;
  is_forum: boolean;
  is_aerodrive: boolean;
  is_active: boolean;
}

interface StorageChannelsResponse {
  active_channel_id: number;
  active_channel_title: string;
  suggested_title: string;
  channels: StorageChannelSummary[];
}

interface StorageChannelModalProps {
  open: boolean;
  onClose: () => void;
  onConnected: (title: string) => void;
}

export function StorageChannelModal({ open, onClose, onConnected }: StorageChannelModalProps) {
  const dialogRef = useRef<HTMLDivElement | null>(null); useFocusTrap(dialogRef, open);
  const [loading, setLoading] = useState(false);
  const [busyId, setBusyId] = useState<number | 'create' | null>(null);
  const [confirmChannel, setConfirmChannel] = useState<StorageChannelSummary | null>(null);
  const [channels, setChannels] = useState<StorageChannelSummary[]>([]);
  const [newTitle, setNewTitle] = useState('AeroDrive Storage');
  const [showCreateForm, setShowCreateForm] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [rebuildPrompt, setRebuildPrompt] = useState<{ title: string; hasNormal: boolean; hasVault: boolean } | null>(null);
  const load = async () => {
    setLoading(true);
    setError(null);
    try {
      const res = await apiRequest<StorageChannelsResponse>('/api/v1/storage/channels');
      const sorted = [...(res.channels ?? [])].sort((a, b) => {
        if (a.is_aerodrive !== b.is_aerodrive) return a.is_aerodrive ? -1 : 1;
        if (a.is_active !== b.is_active) return a.is_active ? -1 : 1;
        return 0;
      });
      setChannels(sorted);
      setShowCreateForm(!sorted.some((c) => c.is_aerodrive));
      if (res.suggested_title) setNewTitle(res.suggested_title);
    } catch (err) {
      setError(formatUserError(err, 'Unable to fetch Telegram channels.'));
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    setConfirmChannel(null);
    setRebuildPrompt(null);
    setError(null);
    if (open) void load();
  }, [open]);
  const { rendered, exiting } = useAnimatedPresence(open);
  useEffect(() => {
    if (!open) return;
    const handleDismiss = () => {
      if (busyId !== null) return;
      if (confirmChannel) { setConfirmChannel(null); return; }
      onClose();
    };
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') handleDismiss(); };
    const onBack = (e: Event) => { e.preventDefault(); handleDismiss(); };
    window.addEventListener('keydown', onKey);
    window.addEventListener('aerodrive:close-local-overlays', onBack);
    return () => { window.removeEventListener('keydown', onKey); window.removeEventListener('aerodrive:close-local-overlays', onBack); };
  }, [open, onClose, busyId, confirmChannel]);

  if (!rendered) return null;
  const selectChannel = async (ch: StorageChannelSummary) => {
    setBusyId(ch.id);
    setError(null);
    try {
      const res = await apiRequest<{ title: string; restored_nodes?: number; has_normal_files?: boolean; has_vault_files?: boolean }>('/api/v1/storage/select', {
        method: 'POST',
        body: JSON.stringify({ channel_id: ch.id }),
      });
      const label = res.title || ch.title;
      if ((res.restored_nodes ?? 0) === 0 && (res.has_normal_files || res.has_vault_files)) {
        setRebuildPrompt({ title: label, hasNormal: Boolean(res.has_normal_files), hasVault: Boolean(res.has_vault_files) });
        return;
      }
      onConnected(res.restored_nodes && res.restored_nodes > 0 ? `${label} (${res.restored_nodes} items restored)` : label);
    } catch (err) {
      setError(formatUserError(err, 'Unable to link channel.'));
    } finally {
      setBusyId(null);
    }
  };
  const createChannel = async (e: FormEvent) => {
    e.preventDefault();
    const title = newTitle.trim();
    if (!title) {
      setError('Enter a name for your new Telegram Drive channel.');
      return;
    }
    setBusyId('create');
    setError(null);
    try {
      const res = await apiRequest<{ title: string; cache_reset?: boolean }>('/api/v1/storage/create', { method: 'POST', body: JSON.stringify({ title }) });
      if (res.cache_reset) {
        useDriveStore.getState().clearSelection(); useTransferStore.getState().clearAll();
        useUiStore.getState().setTransferWidgetOpen(false); useUiStore.getState().bumpThumbCacheVersion();
      }
      onConnected(res.title || title);
    } catch (err) {
      setError(formatUserError(err, 'Unable to create channel.'));
    } finally {
      setBusyId(null);
    }
  };
  return (
    <div className={`aero-modal-backdrop ${exiting ? 'aero-backdrop-exit pointer-events-none' : ''}`} onClick={() => { if (busyId === null) onClose(); }}>
      <div onClick={(e) => e.stopPropagation()} ref={dialogRef} role="dialog" aria-modal="true" aria-labelledby="storage-channel-title" className={`aero-modal w-full max-w-lg max-h-[96%] overflow-y-auto rounded-2xl p-5 space-y-5 ${exiting ? 'aero-exit pointer-events-none' : 'aero-modal-pop'}`}>
        <div className="flex items-start justify-between gap-3">
          <div className="flex items-center gap-2.5">
            <div className="rounded-lg bg-[var(--accent-drive-soft)] p-2 text-drive"><Database className="w-4 h-4" /></div>
            <div>
              <h2 id="storage-channel-title" className="text-sm font-semibold text-ink">Telegram Storage Channel</h2>
              <p className="text-xs text-ink-2">Link an existing channel or create a private 6-topic forum drive.</p>
            </div>
          </div>
          <button type="button" disabled={busyId !== null} onClick={onClose} className="min-h-[44px] min-w-[44px] sm:min-h-0 sm:min-w-0 inline-flex items-center justify-center p-1.5 rounded-lg text-ink-2 hover:text-ink hover:bg-elevated" aria-label="Close"><X className="w-4 h-4" /></button>
        </div>

        {!loading && channels.some((c) => c.is_aerodrive) && (
          <div className="rounded-xl border border-[var(--accent-drive-border)] bg-[var(--accent-drive-soft)] p-3.5 space-y-2.5">
            <div>
              <p className="text-xs font-semibold text-drive">Existing AeroDrive Found</p>
              <p className="text-[11px] text-ink-2">
                Link your existing Telegram Drive to restore your files &amp; folders automatically.
              </p>
            </div>
            <button
              type="button"
              disabled={busyId !== null}
              onClick={() => {
                const top = channels.find((c) => c.is_aerodrive);
                if (top) void selectChannel(top);
              }}
              className="w-full min-h-[42px] rounded-xl bg-drive text-canvas text-xs font-semibold disabled:opacity-50"
            >
              {busyId === channels.find((c) => c.is_aerodrive)?.id ? 'Linking & Restoring Drive...' : 'Link & Restore Drive'}
            </button>
          </div>
        )}

        <div className="space-y-2">
          <div className="flex items-center justify-between">
            <span className="text-[11px] font-semibold uppercase tracking-wide text-ink-muted">Your Telegram Channels</span>
            <button type="button" disabled={loading || busyId !== null} onClick={() => void load()}
              className="min-h-[44px] min-w-[44px] sm:min-h-0 sm:min-w-0 px-2 sm:px-0 inline-flex items-center justify-center gap-1 text-[11px] text-drive hover:underline disabled:opacity-50">
              <RefreshCw className={`w-3 h-3 ${loading ? 'animate-spin' : ''}`} />
              Refresh
            </button>
          </div>

          {loading ? (
            <p className="py-4 text-center text-xs text-ink-2">Scanning Telegram dialogs...</p>
          ) : channels.length === 0 ? (
            <p className="py-3 text-center text-xs text-ink-muted rounded-xl bg-elevated border border-[var(--border-subtle)]">
              No owned or admin channels found. Create a new one below.
            </p>
          ) : (
            <div className="space-y-2 max-h-52 overflow-y-auto">
              {channels.map((ch) => (
                <div
                  key={ch.id}
                  className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--border-subtle)] bg-elevated px-3 py-2.5"
                >
                  <div className="min-w-0">
                    <div className="flex items-center gap-1.5 flex-wrap">
                      <Radio className="w-3.5 h-3.5 text-drive shrink-0" />
                      <span className="text-xs font-medium text-ink truncate">{ch.title}</span>
                      {ch.is_aerodrive && (
                        <span className="px-1.5 py-0.5 rounded-full bg-[var(--accent-drive-soft)] text-[10px] font-semibold text-drive">
                          AeroDrive
                        </span>
                      )}
                      {ch.is_active && (
                        <span className="inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded-full bg-[var(--accent-vault-soft)] text-[10px] font-semibold text-vault">
                          <CheckCircle2 className="w-2.5 h-2.5" /> Active
                        </span>
                      )}
                    </div>
                  </div>
                  <button
                    type="button"
                    disabled={busyId !== null}
                    onClick={() => {
                      if (!ch.is_aerodrive && !ch.is_active) {
                        setConfirmChannel(ch);
                      } else {
                        void selectChannel(ch);
                      }
                    }}
                    className="min-h-[44px] sm:min-h-[32px] px-3 rounded-lg border border-[var(--border-subtle)] bg-surface text-xs font-medium text-ink hover:bg-hover disabled:opacity-50"
                  >
                    {busyId === ch.id ? 'Linking...' : ch.is_active ? 'Re-Sync' : 'Link & Provision'}
                  </button>
                </div>
              ))}
            </div>
          )}
          {confirmChannel && (
            <div className="rounded-xl border border-warn/40 bg-elevated p-3 space-y-2 text-xs">
              <p className="text-ink leading-relaxed">
                Linking <span className="font-semibold">{confirmChannel.title}</span> will enable Telegram Forum Topics on it. Any other members in this group will be able to see files stored in Normal Drive.
              </p>
              <div className="flex justify-end gap-2">
                <button
                  type="button"
                  onClick={() => setConfirmChannel(null)}
                  className="min-h-[44px] sm:min-h-[32px] px-3 rounded-lg bg-surface text-ink-2"
                >
                  Cancel
                </button>
                <button
                  type="button"
                  onClick={() => {
                    const target = confirmChannel;
                    setConfirmChannel(null);
                    void selectChannel(target);
                  }}
                  className="min-h-[44px] sm:min-h-[32px] px-3 rounded-lg bg-drive text-canvas font-semibold"
                >
                  Confirm &amp; Link
                </button>
              </div>
            </div>
          )}
        </div>

        {showCreateForm ? (
          <form onSubmit={(e) => void createChannel(e)} className="space-y-2.5 border-t border-[var(--border-subtle)] pt-4">
            <label htmlFor="storage-channel-new-title" className="block text-[11px] font-semibold uppercase tracking-wide text-ink-muted">
              Create New Drive Channel
            </label>
            <input
              id="storage-channel-new-title"
              type="text"
              enterKeyHint="done"
              value={newTitle}
              onChange={(e) => setNewTitle(e.target.value)}
              onFocus={(e) => scrollIntoViewRespectingMotion(e.currentTarget, { block: 'center', behavior: 'smooth' })}
              disabled={busyId !== null}
              placeholder="AeroDrive — @username"
              className="w-full min-h-[42px] px-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm text-ink focus:border-drive focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-drive/50"
            />
            <button
              type="submit"
              disabled={busyId !== null}
              className="w-full min-h-[44px] rounded-xl bg-drive text-canvas font-semibold text-xs flex items-center justify-center gap-2 disabled:opacity-50"
            >
              <Plus className="w-4 h-4" />
              {busyId === 'create' ? 'Creating & Provisioning Topics...' : 'Create Private Forum Drive'}
            </button>
          </form>
        ) : (
          <button
            type="button"
            onClick={() => setShowCreateForm(true)}
            className="w-full min-h-[44px] sm:min-h-[38px] rounded-xl border border-[var(--border-subtle)] bg-elevated text-xs font-medium text-ink-2 hover:text-ink"
          >
            + Or create a brand new channel
          </button>
        )}

        {rebuildPrompt && (
          <EmptyDbRebuildPrompt
            title={rebuildPrompt.title}
            hasNormal={rebuildPrompt.hasNormal}
            hasVault={rebuildPrompt.hasVault}
            onDone={(label) => { setRebuildPrompt(null); onConnected(label); }}
            onError={setError}
          />
        )}
        {error && <p role="alert" className="text-xs text-[var(--status-danger)] text-center">{error}</p>}
      </div>
    </div>
  );
}
