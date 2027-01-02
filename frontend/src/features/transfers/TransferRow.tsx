import { memo } from 'react';
import { CheckCircle2, Pause, Play, RotateCcw, X } from 'lucide-react';
import { formatBytes } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';
import { useUiStore } from '../../stores/useUiStore';
import type { TransferJobDTO } from '../../lib/types';

export type TransferRowAction = 'pause' | 'resume' | 'cancel' | 'retry';

interface TransferRowProps {
  job: TransferJobDTO;
  onAction: (id: string, action: TransferRowAction) => void;
}

function formatEta(remainingBytes: number, speedBps: number): string {
  if (remainingBytes <= 0 || speedBps <= 0) return '';
  const sec = Math.ceil(remainingBytes / speedBps);
  if (sec < 60) return `~${sec}s`;
  if (sec < 3600) return `~${Math.floor(sec / 60)}m ${sec % 60}s`;
  return `~${Math.floor(sec / 3600)}h ${Math.floor((sec % 3600) / 60)}m`;
}

export const TransferRow = memo(function TransferRow({ job, onAction }: TransferRowProps) {
  const offline = useUiStore((s) => s.offline);
  const isActive = job.status === 'running' || job.status === 'queued';
  const waitingNetwork = isActive && (job.phase === 'waiting_network' || offline);
  const eta = job.status === 'running' && !waitingNetwork ? formatEta(job.bytes_total - job.bytes_done, job.speed_bps) : '';
  const pct =
    job.bytes_total > 0
      ? Math.min(100, Math.round((job.bytes_done / job.bytes_total) * 100))
      : job.status === 'completed' || job.status === 'deduped'
        ? 100
        : 0;
  const isVault = job.drive === 'vault';
  const barColor = isVault ? 'bg-vault' : 'bg-drive';

  return (
    <div className="rounded-xl bg-elevated border border-[var(--border-subtle)] p-3 space-y-2">
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0 flex-1">
          <p className="text-xs font-medium text-ink truncate">{job.name}</p>
          <p className="text-[11px] font-mono tabular-nums text-ink-2">
            {formatBytes(job.bytes_done)} / {formatBytes(job.bytes_total)}
            {job.parts_total > 0 && ` • Part ${job.parts_done}/${job.parts_total}`}
          </p>
        </div>

        <div className="flex items-center gap-1 shrink-0">
          {(job.status === 'running' || job.status === 'queued') && (
            <button
              type="button"
              onClick={() => onAction(job.id, 'pause')}
              aria-label={`Pause ${job.name}`}
              className="min-h-[44px] min-w-[44px] md:min-h-[30px] md:min-w-[30px] rounded-lg bg-surface hover:bg-hover inline-flex items-center justify-center text-ink-2 active:scale-[0.97]"
            >
              <Pause className="w-3.5 h-3.5" />
            </button>
          )}
          {job.status === 'paused' && (
            <button
              type="button"
              onClick={() => onAction(job.id, 'resume')}
              aria-label={`Resume ${job.name}`}
              className="min-h-[44px] min-w-[44px] md:min-h-[30px] md:min-w-[30px] rounded-lg bg-surface hover:bg-hover inline-flex items-center justify-center text-drive active:scale-[0.97]"
            >
              <Play className="w-3.5 h-3.5" />
            </button>
          )}
          {job.status === 'failed' && (
            <button
              type="button"
              onClick={() => onAction(job.id, 'retry')}
              aria-label={`Retry ${job.name}`}
              className="min-h-[44px] min-w-[44px] md:min-h-[30px] md:min-w-[30px] rounded-lg bg-surface hover:bg-hover inline-flex items-center justify-center text-drive active:scale-[0.97]"
            >
              <RotateCcw className="w-3.5 h-3.5" />
            </button>
          )}
          {(job.status === 'running' || job.status === 'paused' || job.status === 'queued') && (
            <button
              type="button"
              onClick={() => onAction(job.id, 'cancel')}
              aria-label={`Cancel ${job.name}`}
              className="min-h-[44px] min-w-[44px] md:min-h-[30px] md:min-w-[30px] rounded-lg bg-surface hover:bg-hover inline-flex items-center justify-center text-danger active:scale-[0.97]"
            >
              <X className="w-3.5 h-3.5" />
            </button>
          )}
        </div>
      </div>

      <div
        role="progressbar"
        aria-valuenow={pct}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-label={`${job.name} transfer progress`}
        className="h-1.5 w-full rounded-full bg-surface overflow-hidden"
      >
        <div
          style={{ transform: `scaleX(${Math.max(0, Math.min(1, pct / 100))})` }}
          className={`h-full w-full origin-left rounded-full transition-transform duration-200 will-change-transform ${barColor}`}
        />
      </div>

      <div className="flex items-center justify-between text-[11px] font-mono tabular-nums">
        {job.status === 'deduped' ? (
          <span className="inline-flex items-center gap-1 text-vault">
            <CheckCircle2 className="w-3 h-3" /> Completed • Deduped (0s)
          </span>
        ) : waitingNetwork ? (
          <span className="text-warn">Waiting for network...</span>
        ) : (
          <span className={job.status === 'failed' ? 'text-danger' : 'text-ink-muted'}>
            {job.status.toUpperCase()} • {pct}%
          </span>
        )}
        {job.status === 'running' && !waitingNetwork && (
          <span className={isVault ? 'text-vault' : 'text-drive'}>
            {job.speed_bps > 0
              ? `${formatBytes(job.speed_bps)}/s${eta ? ` • ${eta} left` : ''}`
              : 'Starting...'}
          </span>
        )}
      </div>
      {job.status === 'failed' && job.error_msg && (
        <p className="text-[11px] font-mono text-danger break-words">
          {formatUserError(job.error_msg, 'Transfer failed')}
        </p>
      )}
    </div>
  );
});
