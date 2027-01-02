import { useRef, useState } from 'react';
import { formatUserError } from '../../lib/formatUserError';
import { AlertTriangle, RefreshCw } from 'lucide-react';
import { apiRequest } from '../../lib/api';
import { useDriveStore } from '../../stores/useDriveStore';

interface EmptyDbRebuildPromptProps {
  title: string;
  hasNormal: boolean;
  hasVault: boolean;
  onDone: (label: string) => void;
  onError: (msg: string) => void;
}

export function EmptyDbRebuildPrompt({ title, hasNormal, hasVault, onDone, onError }: EmptyDbRebuildPromptProps) {
  const [rebuilding, setRebuilding] = useState(false);
  const rebuildingRef = useRef(false);

  const runRebuild = async () => {
    if (rebuildingRef.current || rebuilding) return;
    rebuildingRef.current = true;
    setRebuilding(true);
    try {
      await apiRequest('/api/v1/storage/rebuild', {
        method: 'POST',
        body: JSON.stringify({ drive: 'normal' }),
      });
      await Promise.all([useDriveStore.getState().fetchNodes(), useDriveStore.getState().fetchStats()]);
      onDone(`${title} (rebuilt from Telegram)`);
    } catch (err) {
      onError(formatUserError(err, 'Unable to rebuild Normal Drive.'));
    } finally {
      rebuildingRef.current = false;
      setRebuilding(false);
    }
  };

  return (
    <div className="rounded-xl border border-warn/35 bg-warn/15 p-3.5 space-y-2.5 text-xs">
      <div className="flex items-start gap-2 text-warn">
        <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5" />
        <div className="space-y-1">
          <p className="font-semibold text-ink">Existing Files Found in Telegram</p>
          <p className="text-[11px] leading-relaxed text-ink-2">
            {hasVault && !hasNormal
              ? 'Only Encrypted Vault backups were detected in this channel. Unlock and rebuild your Vault from the Vault tab after closing this prompt.'
              : 'No cloud index snapshot was found, but this channel already contains AeroDrive files. Rebuild your index now to restore your folders and files.'}
          </p>
        </div>
      </div>
      <div className="flex flex-wrap justify-end gap-2">
        {hasNormal && (
          <button
            type="button"
            disabled={rebuilding}
            onClick={() => void runRebuild()}
            className="min-h-[44px] sm:min-h-[34px] px-3 rounded-lg bg-drive text-canvas font-semibold inline-flex items-center gap-1.5 disabled:opacity-50"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${rebuilding ? 'animate-spin' : ''}`} />
            {rebuilding ? 'Rebuilding...' : 'Rebuild Normal Drive Now'}
          </button>
        )}
        <button
          type="button"
          disabled={rebuilding}
          onClick={() => onDone(title)}
          className="min-h-[44px] sm:min-h-[34px] px-3 rounded-lg bg-surface border border-[var(--border-subtle)] text-ink-2 hover:text-ink font-medium disabled:opacity-50"
        >
          Skip for Now
        </button>
      </div>
    </div>
  );
}
