import { useState } from 'react';
import { ArrowRight, Cpu, Layers, Lock, RefreshCw, Shield } from 'lucide-react';
import { useScrollReveal } from '../hooks/useScrollReveal';
import { useSlidingPill } from '../hooks/useSlidingPill';

const STEPS = [
  {
    num: '1. RAM Stream',
    desc: 'Files chunk through a 512 KB ring buffer with BLAKE3 hashing and optional client-side encryption.',
    icon: Cpu,
  },
  {
    num: '2. 6-Topic Supergroup',
    desc: 'Routed cleanly into #Normal-Drive, #Encrypted-Vault, #Normal-VFS-Backups, #Vault-VFS-Backups, #Thumbnails, and #Vault-Thumbnails.',
    icon: Layers,
  },
  {
    num: '3. Any-Device Sync',
    desc: 'Linux Desktop, Windows, and Android pull the latest Keep-3 VFS snapshot in seconds.',
    icon: RefreshCw,
  },
];

const SPECS = {
  normal: {
    label: 'Normal Drive',
    accent: 'text-[#0369a1] dark:text-[#38bdf8]',
    rows: [
      { k: 'Storage Topic', v: '#Normal-Drive (MTProto Document)' },
      { k: 'VFS Database', v: 'normal_vfs.db (SQLite WAL on disk)' },
      { k: 'Encryption & Lock', v: 'Telegram transport + OS-encrypted secrets' },
      { k: 'Thumbnail Strategy', v: 'Disk LRU cache + rolling .atp packs' },
      { k: 'Best For', v: 'Media libraries, backups, shared files' },
    ],
  },
  vault: {
    label: 'Encrypted Vault',
    accent: 'text-[#047857] dark:text-[#34d399]',
    rows: [
      { k: 'Storage Topic', v: '#Encrypted-Vault (ADVC v2 blobs)' },
      { k: 'VFS Database', v: 'vault_vfs.db (RAM-only, wiped on lock)' },
      { k: 'Encryption & Lock', v: 'AES-256-GCM 64 KB blocks + Argon2id' },
      { k: 'Thumbnail Strategy', v: 'RAM-only previews + encrypted .vatp packs' },
      { k: 'Best For', v: 'Sensitive archives & private files (pre-release Beta — keep offline backups)' },
    ],
  },
} as const;

export function ArchitectureSection() {
  const ref = useScrollReveal<HTMLElement>();
  const [mode, setMode] = useState<'normal' | 'vault'>('normal');
  const { containerRef, registerItem, pillStyle } = useSlidingPill(mode);
  const current = SPECS[mode];

  return (
    <section
      id="architecture"
      ref={ref}
      className="reveal-section mx-auto max-w-6xl px-4 sm:px-6 py-16 sm:py-20 space-y-12"
    >
      <div className="space-y-3 max-w-2xl">
        <p className="text-xs font-mono font-semibold uppercase tracking-wider text-[#0EA5E9] dark:text-[#06B6D4]">
          Architecture
        </p>
        <h2 className="text-2xl sm:text-4xl font-extrabold tracking-tight text-slate-900 dark:text-white">
          How Your Files Move
        </h2>
        <p className="text-sm sm:text-base text-slate-600 dark:text-slate-300">
          Direct RAM-to-Telegram MTProto streaming with isolated databases and automatic cloud indexing.
        </p>
      </div>

      <div className="grid grid-cols-1 md:grid-cols-3 gap-4 items-stretch">
        {STEPS.map((s, idx) => {
          const Icon = s.icon;
          return (
            <div key={s.num} className="relative flex flex-col md:flex-row items-center gap-3">
              <div className="w-full h-full rounded-2xl bg-white dark:bg-[#0F172A] border border-slate-200 dark:border-slate-800 p-5 space-y-3">
                <div className="w-10 h-10 rounded-xl bg-[#0EA5E9]/10 border border-[#0EA5E9]/20 flex items-center justify-center">
                  <Icon className="w-5 h-5 text-[#0EA5E9] dark:text-[#06B6D4]" />
                </div>
                <h3 className="text-sm font-bold text-slate-900 dark:text-white">{s.num}</h3>
                <p className="text-xs leading-relaxed text-slate-600 dark:text-slate-300">{s.desc}</p>
              </div>
              {idx < STEPS.length - 1 && (
                <ArrowRight className="hidden md:block w-4 h-4 text-[#06B6D4] shrink-0" />
              )}
            </div>
          );
        })}
      </div>

      <div className="rounded-2xl bg-white dark:bg-[#0F172A] border border-slate-200 dark:border-slate-800 p-5 sm:p-6 space-y-6">
        <div className="flex flex-wrap items-center justify-between gap-4">
          <div className="space-y-1">
            <h3 className="text-lg font-bold text-slate-900 dark:text-white">
              Normal Drive vs. Encrypted Vault
            </h3>
            <p className="text-xs text-slate-600 dark:text-slate-300">
              Switch between both isolated engines to inspect how data is stored and protected.
            </p>
          </div>

          <div
            ref={containerRef}
            className="relative inline-flex items-center p-1 rounded-xl bg-slate-100 dark:bg-[#070B14] border border-slate-200 dark:border-slate-800"
          >
            <div
              style={pillStyle}
              className={`absolute top-0 left-0 rounded-lg pointer-events-none ${
                mode === 'vault'
                  ? 'bg-[#10B981]/15 border border-[#10B981]/40'
                  : 'bg-[#0EA5E9]/15 border border-[#0EA5E9]/40'
              }`}
            />
            <button
              ref={registerItem('normal')}
              type="button"
              onClick={() => setMode('normal')}
              className={`relative z-10 min-h-[44px] sm:min-h-[38px] px-4 rounded-lg text-xs font-semibold inline-flex items-center gap-1.5 cursor-pointer ${
                mode === 'normal' ? 'text-[#0369a1] dark:text-[#38bdf8]' : 'text-slate-600 dark:text-slate-400'
              }`}
            >
              <Shield className="w-3.5 h-3.5" /> Normal Drive
            </button>
            <button
              ref={registerItem('vault')}
              type="button"
              onClick={() => setMode('vault')}
              className={`relative z-10 min-h-[44px] sm:min-h-[38px] px-4 rounded-lg text-xs font-semibold inline-flex items-center gap-1.5 cursor-pointer ${
                mode === 'vault' ? 'text-[#047857] dark:text-[#34d399]' : 'text-slate-600 dark:text-slate-400'
              }`}
            >
              <Lock className="w-3.5 h-3.5" /> Encrypted Vault
            </button>
          </div>
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-5 gap-3">
          {current.rows.map((r) => (
            <div
              key={r.k}
              className="rounded-xl bg-slate-50 dark:bg-[#070B14] border border-slate-200/80 dark:border-slate-800 p-3.5 space-y-1.5"
            >
              <p className={`text-[11px] font-mono font-semibold ${current.accent}`}>{r.k}</p>
              <p className="text-xs leading-snug text-slate-800 dark:text-slate-200">{r.v}</p>
            </div>
          ))}
        </div>
      </div>
    </section>
  );
}
