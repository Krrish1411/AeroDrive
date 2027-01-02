import { useTransferStore } from '../stores/useTransferStore';

export function RamUsagePill() {
  const ramUsedMB = useTransferStore((s) => s.ramUsedMB);
  const ramCapMB = useTransferStore((s) => s.ramCapMB);

  return (
    <div className="hidden md:inline-flex items-center gap-1.5 px-2.5 min-h-[34px] rounded-full bg-elevated border border-[var(--border-subtle)] text-[11px] font-mono tabular-nums text-drive shrink-0">
      <span>RAM {ramUsedMB} / {ramCapMB} MB</span>
    </div>
  );
}
