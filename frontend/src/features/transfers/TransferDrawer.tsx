import { Pause, Play, Trash2 } from 'lucide-react';
import { formatBytes } from '../../lib/api';
import { useTransferStore } from '../../stores/useTransferStore';
import { TransferRow } from './TransferRow';

interface TransferDrawerProps {
  compact?: boolean;
}

export function TransferDrawer({ compact }: TransferDrawerProps) {
  const jobs = useTransferStore((s) => s.jobs);
  const totalSpeedBps = useTransferStore((s) => s.totalSpeedBps);
  const activeBotCount = useTransferStore((s) => s.activeBotCount);
  const floodWaitSec = useTransferStore((s) => s.floodWaitSec);
  const updateJobStatus = useTransferStore((s) => s.updateJobStatus);
  const clearCompleted = useTransferStore((s) => s.clearCompleted);

  const handleAction = (id: string, action: 'pause' | 'resume' | 'cancel') => {
    if (action === 'pause') updateJobStatus(id, 'paused');
    if (action === 'resume') updateJobStatus(id, 'running');
    if (action === 'cancel') updateJobStatus(id, 'cancelled');
  };

  const pauseAll = () => {
    for (const j of jobs) {
      if (j.status === 'running' || j.status === 'queued') updateJobStatus(j.id, 'paused');
    }
  };

  const resumeAll = () => {
    for (const j of jobs) {
      if (j.status === 'paused') updateJobStatus(j.id, 'running');
    }
  };

  return (
    <section
      className={`flex flex-col bg-surface ${
        compact ? 'w-full h-full' : 'hidden xl:flex w-[320px] shrink-0 border-l border-[var(--border-subtle)]'
      }`}
    >
      <div className="p-4 border-b border-[var(--border-subtle)] space-y-2.5">
        <div className="flex items-center justify-between gap-2">
          <h2 className="text-sm font-semibold text-ink">Live Transfers</h2>
          {floodWaitSec > 0 ? (
            <span className="text-[10px] font-mono px-2 py-0.5 rounded-full bg-warn/15 text-warn tabular-nums">
              FLOOD_WAIT {floodWaitSec}s
            </span>
          ) : activeBotCount > 0 ? (
            <span className="text-[10px] font-mono px-2 py-0.5 rounded-full bg-[var(--accent-vault-soft)] text-vault">
              Bot Pool: {activeBotCount} Active
            </span>
          ) : (
            <span className="text-[10px] font-mono px-2 py-0.5 rounded-full bg-elevated text-ink-2">
              Single User
            </span>
          )}
        </div>

        <div className="flex items-baseline justify-between">
          <p className="text-[clamp(1.5rem,4vw,2rem)] font-semibold leading-none text-drive tabular-nums font-mono">
            {formatBytes(totalSpeedBps)}/s
          </p>
          <span className="text-[11px] font-mono text-ink-muted tabular-nums">
            {jobs.length} jobs
          </span>
        </div>
      </div>

      <div className="flex-1 overflow-y-auto p-3 space-y-2.5 pb-20 md:pb-3">
        {jobs.length === 0 ? (
          <div className="py-12 text-center text-xs text-ink-muted">
            No active transfers — uploads stream directly through RAM with zero SSD temp files.
          </div>
        ) : (
          jobs.map((job) => <TransferRow key={job.id} job={job} onAction={handleAction} />)
        )}
      </div>

      <div className="p-3 border-t border-[var(--border-subtle)] grid grid-cols-3 gap-1.5">
        <button
          type="button"
          onClick={pauseAll}
          className="min-h-[36px] rounded-lg bg-elevated hover:bg-hover text-[11px] font-medium text-ink-2 inline-flex items-center justify-center gap-1"
        >
          <Pause className="w-3 h-3" /> Pause
        </button>
        <button
          type="button"
          onClick={resumeAll}
          className="min-h-[36px] rounded-lg bg-elevated hover:bg-hover text-[11px] font-medium text-drive inline-flex items-center justify-center gap-1"
        >
          <Play className="w-3 h-3" /> Resume
        </button>
        <button
          type="button"
          onClick={clearCompleted}
          className="min-h-[36px] rounded-lg bg-elevated hover:bg-hover text-[11px] font-medium text-ink-2 inline-flex items-center justify-center gap-1"
        >
          <Trash2 className="w-3 h-3" /> Clear
        </button>
      </div>
    </section>
  );
}
