import { Cpu, Database, FolderArchive, Shield } from 'lucide-react';
import { useScrollReveal } from '../hooks/useScrollReveal';

const ITEMS = [
  {
    title: 'Zero SSD Wear',
    desc: '512 KB in-RAM ring buffer streams uploads & downloads without touching disk temp files.',
    icon: Cpu,
    accent: 'text-[#0369A1] dark:text-[#38BDF8]',
  },
  {
    title: '2-DB Isolation',
    desc: 'normal_vfs.db stays fast on disk; vault_vfs.db lives strictly in RAM and vanishes on lock.',
    icon: Database,
    accent: 'text-[#047857] dark:text-[#34D399]',
  },
  {
    title: 'BLAKE3 Dedup & Auto-ZIP',
    desc: 'Instant hash deduplication plus automatic streaming .zip bundles for 20+ file batches.',
    icon: FolderArchive,
    accent: 'text-[#0E7490] dark:text-[#22D3EE]',
  },
  {
    title: '100% Yours (MIT)',
    desc: 'Bring your own Telegram API keys, zero middleman servers, zero telemetry.',
    icon: Shield,
    accent: 'text-indigo-700 dark:text-indigo-400',
  },
];

export function HighlightsStrip() {
  const ref = useScrollReveal<HTMLElement>();

  return (
    <section ref={ref} className="reveal-section mx-auto max-w-6xl px-4 sm:px-6 pb-16 sm:pb-20">
      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
        {ITEMS.map((item) => {
          const Icon = item.icon;
          return (
            <div
              key={item.title}
              className="rounded-2xl bg-white dark:bg-[#0F172A] border border-slate-200 dark:border-slate-800 p-5 space-y-2.5"
            >
              <div className="w-9 h-9 rounded-xl bg-slate-100 dark:bg-[#070B14] border border-slate-200 dark:border-slate-800 flex items-center justify-center">
                <Icon className={`w-4 h-4 ${item.accent}`} />
              </div>
              <h3 className="text-sm font-bold text-slate-900 dark:text-white">{item.title}</h3>
              <p className="text-xs leading-relaxed text-slate-600 dark:text-slate-300">
                {item.desc}
              </p>
            </div>
          );
        })}
      </div>
    </section>
  );
}
