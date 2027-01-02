import { useEffect, useState } from 'react';
import { Bot, CheckCircle2, Eye, EyeOff, Loader2, Plus, Trash2, AlertTriangle } from 'lucide-react';
import { apiRequest } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';
import { useTransferStore } from '../../stores/useTransferStore';
import { useUiStore } from '../../stores/useUiStore';
import type { BotInfoDTO } from '../../lib/types';

export function BotPoolSection() {
  const [bots, setBots] = useState<BotInfoDTO[]>([]);
  const [loading, setLoading] = useState(true);
  const [label, setLabel] = useState('');
  const [token, setToken] = useState('');
  const [showToken, setShowToken] = useState(false);
  const [testingId, setTestingId] = useState<string | null>(null);
  const [confirmRemoveId, setConfirmRemoveId] = useState<string | null>(null);
  const [removingId, setRemovingId] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const setActiveBotCount = useTransferStore((s) => s.setActiveBotCount);

  const loadBots = async () => {
    setLoading(true);
    try {
      const res = await apiRequest<{ bots: BotInfoDTO[] }>('/api/v1/bots');
      const list = res.bots ?? [];
      setBots(list);
      setActiveBotCount(list.filter((b) => b.enabled && !b.degraded).length);
    } catch (err) {
      setError(formatUserError(err, 'Failed to load worker bots.'));
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void loadBots();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const [adding, setAdding] = useState(false);

  const handleAdd = async (e: React.FormEvent) => {
    e.preventDefault();
    if (adding || !token.trim()) return;
    setAdding(true);
    setError(null);
    try {
      await apiRequest('/api/v1/bots', {
        method: 'POST',
        body: JSON.stringify({ label: label.trim() || 'Worker Bot', token: token.trim() }),
      });
      setLabel('');
      setToken('');
      await loadBots();
    } catch (err) {
      setError(formatUserError(err, 'Failed to add bot'));
    } finally {
      setAdding(false);
    }
  };

  const handleTest = async (id: string) => {
    if (testingId) return;
    setTestingId(id);
    setError(null);
    try {
      await apiRequest(`/api/v1/bots/${encodeURIComponent(id)}/test`, { method: 'POST' });
      useUiStore.getState().showToast('Worker bot connection verified.');
      await loadBots();
    } catch (err) {
      setError(formatUserError(err, 'Bot test failed'));
    } finally {
      setTestingId(null);
    }
  };

  const handleRemove = async (id: string) => {
    if (removingId) return;
    setRemovingId(id);
    setError(null);
    try {
      await apiRequest(`/api/v1/bots/${encodeURIComponent(id)}`, { method: 'DELETE' });
      setConfirmRemoveId(null);
      await loadBots();
    } catch (err) {
      setError(formatUserError(err, 'Failed to remove bot'));
    } finally {
      setRemovingId(null);
    }
  };

  return (
    <div className="rounded-xl bg-surface border border-[var(--border-subtle)] p-4 space-y-3">
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-2">
          <Bot className="w-4 h-4 text-drive" />
          <h3 className="text-sm font-semibold">Worker Bot Pool (Max 10)</h3>
        </div>
        <span className="text-[11px] font-mono text-ink-muted tabular-nums">{bots.length} / 10</span>
      </div>
      <p className="text-xs text-ink-2">
        Bot tokens stay encrypted locally on this device and never sync to Telegram.
      </p>

      <form onSubmit={handleAdd} className="grid grid-cols-1 sm:grid-cols-3 gap-2">
        <div className="space-y-1">
          <label htmlFor="bot-pool-label" className="sr-only">Bot label</label>
          <input
            id="bot-pool-label"
            type="text"
            aria-label="Bot label"
            value={label}
            onChange={(e) => setLabel(e.target.value)}
            placeholder="Label (e.g. Bot 1)"
            className="w-full min-h-[44px] md:min-h-[36px] px-3 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs focus:border-drive focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-drive/50"
          />
        </div>
        <div className="space-y-1">
          <label htmlFor="bot-pool-token" className="sr-only">BotFather token</label>
          <div className="relative">
            <input
              id="bot-pool-token"
              type={showToken ? 'text' : 'password'}
              aria-label="BotFather token"
              aria-invalid={Boolean(error)}
              aria-describedby={error ? 'bot-pool-error' : undefined}
              value={token}
              onChange={(e) => setToken(e.target.value)}
              placeholder="BotFather token"
              className="w-full min-h-[44px] md:min-h-[36px] pl-3 pr-10 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-mono focus:border-drive focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-drive/50"
            />
            <button
              type="button"
              onClick={() => setShowToken((v) => !v)}
              aria-label={showToken ? 'Hide bot token' : 'Show bot token'}
              className="absolute right-0.5 top-1/2 -translate-y-1/2 min-h-[44px] min-w-[44px] md:min-h-[32px] md:min-w-[32px] inline-flex items-center justify-center text-ink-2 hover:text-ink"
            >
              {showToken ? <EyeOff className="w-3.5 h-3.5" /> : <Eye className="w-3.5 h-3.5" />}
            </button>
          </div>
        </div>
        <button
          type="submit"
          disabled={adding || bots.length >= 10}
          className="min-h-[44px] md:min-h-[36px] px-3 rounded-xl bg-drive text-canvas text-xs font-semibold inline-flex items-center justify-center gap-1.5 disabled:opacity-40"
        >
          <Plus className="w-3.5 h-3.5" /> {adding ? 'Adding...' : 'Add Bot'}
        </button>
      </form>

      {error && <p id="bot-pool-error" role="alert" className="text-xs text-danger">{error}</p>}

      {loading ? (
        <div className="flex items-center gap-2 py-2 text-xs text-ink-muted">
          <Loader2 className="w-3.5 h-3.5 animate-spin" />
          <span>Loading worker bots...</span>
        </div>
      ) : bots.length === 0 ? (
        <p className="text-xs text-ink-muted py-1">
          No worker bots added yet. Add a BotFather token to speed up parallel uploads.
        </p>
      ) : (
        <div className="space-y-1.5">
          {bots.map((b) => (
            <div
              key={b.id}
              className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 rounded-lg bg-elevated text-xs"
            >
              <div className="flex flex-wrap items-center gap-x-2 gap-y-1 min-w-0">
                {b.degraded ? (
                  <AlertTriangle className="w-3.5 h-3.5 text-warn shrink-0" />
                ) : (
                  <CheckCircle2 className="w-3.5 h-3.5 text-vault shrink-0" />
                )}
                <span className="font-medium truncate max-w-full">{b.label}</span>
                <span className="text-ink-muted font-mono truncate max-w-full">@{b.username}</span>
                {b.degraded && (
                  <span className="inline-flex items-center gap-1 rounded-full bg-warn/15 px-2 py-0.5 text-[11px] font-medium text-warn shrink-0">
                    <AlertTriangle className="w-3 h-3" /> Degraded
                  </span>
                )}
              </div>
              {confirmRemoveId === b.id ? (
                <div className="flex flex-wrap items-center gap-1.5 shrink-0">
                  <span className="text-[11px] text-danger">Remove {b.label}?</span>
                  <button
                    type="button"
                    disabled={removingId === b.id}
                    onClick={() => void handleRemove(b.id)}
                    aria-label={`Confirm remove ${b.label}`}
                    className="min-h-[44px] md:min-h-[36px] px-2.5 rounded-lg bg-danger-bg text-white text-xs font-semibold hover:opacity-90 disabled:opacity-50"
                  >
                    {removingId === b.id ? 'Removing...' : 'Confirm'}
                  </button>
                  <button
                    type="button"
                    disabled={removingId === b.id}
                    onClick={() => setConfirmRemoveId(null)}
                    className="min-h-[44px] md:min-h-[36px] px-2.5 rounded-lg bg-surface border border-[var(--border-subtle)] text-xs text-ink-2 hover:bg-hover disabled:opacity-50"
                  >
                    Cancel
                  </button>
                </div>
              ) : (
                <div className="flex items-center gap-1.5 shrink-0">
                  <button
                    type="button"
                    disabled={testingId === b.id}
                    aria-label={`Test worker bot ${b.label}`}
                    onClick={() => void handleTest(b.id)}
                    className="min-h-[44px] md:min-h-[36px] px-2.5 rounded-lg bg-elevated hover:bg-hover text-xs text-drive active:scale-[0.97] disabled:opacity-50"
                  >
                    {testingId === b.id ? 'Testing...' : 'Test'}
                  </button>
                  <button
                    type="button"
                    onClick={() => setConfirmRemoveId(b.id)}
                    aria-label={`Remove ${b.label}`}
                    className="min-h-[44px] min-w-[44px] md:min-h-[36px] md:min-w-[36px] rounded-lg hover:bg-hover text-danger inline-flex items-center justify-center active:scale-[0.97]"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>
              )}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
