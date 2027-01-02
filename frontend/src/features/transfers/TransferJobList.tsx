import { memo, useMemo } from 'react';
import { useTransferStore } from '../../stores/useTransferStore';
import { TransferRow, type TransferRowAction } from './TransferRow';

const MAX_VISIBLE = 30;

const statusRank = (s: string): number => {
  if (s === 'running') return 0;
  if (s === 'paused') return 1;
  if (s === 'queued') return 2;
  if (s === 'failed') return 3;
  return 4;
};

interface TransferJobListProps {
  showAllTerminal: boolean;
  onToggleShowAll: () => void;
  onAction: (id: string, action: TransferRowAction) => void;
}

export const TransferJobList = memo(function TransferJobList({
  showAllTerminal,
  onToggleShowAll,
  onAction,
}: TransferJobListProps) {
  const jobs = useTransferStore((s) => s.jobs);
  const sortedJobs = useMemo(
    () => [...jobs].sort((a, b) => statusRank(a.status) - statusRank(b.status) || (b.updated_at ?? 0) - (a.updated_at ?? 0)),
    [jobs]
  );

  if (sortedJobs.length === 0) {
    return (
      <div className="py-10 text-center text-xs text-ink-muted">
        No active transfers — uploads stream directly through RAM with zero SSD temp files.
      </div>
    );
  }

  const visibleJobs = showAllTerminal || sortedJobs.length <= MAX_VISIBLE
    ? sortedJobs
    : sortedJobs.slice(0, MAX_VISIBLE);

  return (
    <>
      {visibleJobs.map((job) => <TransferRow key={job.id} job={job} onAction={onAction} />)}
      {sortedJobs.length > MAX_VISIBLE && (
        <button type="button" onClick={onToggleShowAll} className="w-full min-h-[44px] md:min-h-[36px] rounded-lg bg-elevated hover:bg-hover text-xs font-medium text-ink-2">
          {showAllTerminal ? 'Show fewer' : `Show all (${sortedJobs.length})`}
        </button>
      )}
    </>
  );
});
