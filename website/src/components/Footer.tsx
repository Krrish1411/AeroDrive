export function Footer() {
  return (
    <footer className="border-t border-slate-200 dark:border-slate-800 bg-white/50 dark:bg-[#070B14]/80 mt-8">
      <div className="mx-auto max-w-6xl px-4 sm:px-6 py-10 space-y-6">
        <div className="flex flex-wrap items-center justify-between gap-6">
          <div className="flex items-center gap-3">
            <img
              src="./logo.png"
              alt="AeroDrive logo"
              className="w-8 h-8 rounded-lg object-cover ring-1 ring-slate-200 dark:ring-slate-700"
            />
            <div>
              <p className="text-sm font-bold text-slate-900 dark:text-white">AeroDrive</p>
              <p className="text-xs text-slate-600 dark:text-slate-400">
                RAM-first Telegram cloud drive &amp; encrypted vault.
              </p>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-x-5 gap-y-1 text-xs font-medium text-slate-600 dark:text-slate-300">
            <a
              href="https://github.com/krrish1411/AeroDrive"
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center min-h-[44px] sm:min-h-0 px-1 hover:text-[#0369a1] dark:hover:text-[#38bdf8]"
            >
              GitHub Repository
            </a>
            <a
              href="https://github.com/krrish1411/AeroDrive/releases"
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center min-h-[44px] sm:min-h-0 px-1 hover:text-[#0369a1] dark:hover:text-[#38bdf8]"
            >
              Latest Releases
            </a>
            <a
              href="https://github.com/krrish1411/AeroDrive/issues"
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center min-h-[44px] sm:min-h-0 px-1 hover:text-[#0369a1] dark:hover:text-[#38bdf8]"
            >
              Report an Issue
            </a>
            <a
              href="https://github.com/krrish1411/AeroDrive/blob/main/LICENSE"
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center min-h-[44px] sm:min-h-0 px-1 hover:text-[#0369a1] dark:hover:text-[#38bdf8]"
            >
              MIT License
            </a>
          </div>
        </div>

        <p className="text-xs text-slate-600 dark:text-slate-400">
          Zero tracking. Zero analytics. Open-source MIT.
        </p>
      </div>
    </footer>
  );
}
