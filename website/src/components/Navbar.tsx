import { useEffect, useState } from 'react';
import { Github, Moon, Sun } from 'lucide-react';
import type { ThemeMode } from '../hooks/useTheme';

interface NavbarProps {
  theme: ThemeMode;
  onToggleTheme: () => void;
}

const LINKS = [
  { href: '#architecture', label: 'Architecture' },
  { href: '#features', label: 'Features' },
  { href: '#download', label: 'Download' },
  { href: '#setup', label: 'Setup' },
];

export function Navbar({ theme, onToggleTheme }: NavbarProps) {
  const [scrolled, setScrolled] = useState(false);

  useEffect(() => {
    const onScroll = () => setScrolled(window.scrollY > 24);
    onScroll();
    window.addEventListener('scroll', onScroll, { passive: true });
    return () => window.removeEventListener('scroll', onScroll);
  }, []);

  return (
    <header
      className={`sticky top-0 z-50 transition-colors duration-200 ${
        scrolled
          ? 'bg-white/85 dark:bg-[#070B14]/85 backdrop-blur-md border-b border-slate-200/80 dark:border-slate-800/80'
          : 'bg-transparent border-b border-transparent'
      }`}
    >
      <div
        className={`mx-auto max-w-6xl px-4 sm:px-6 flex items-center justify-between gap-3 transition-[padding] duration-200 ${
          scrolled ? 'py-2.5' : 'py-4'
        }`}
      >
        <a href="#" className="flex items-center gap-2.5 shrink-0">
          <img
            src="./logo.png"
            alt="AeroDrive logo"
            className="w-8 h-8 rounded-lg object-cover ring-1 ring-slate-200/80 dark:ring-slate-700/80"
          />
          <span className="text-base font-bold tracking-tight text-slate-900 dark:text-white">
            AeroDrive
          </span>
        </a>

        <nav className="hidden md:flex items-center gap-6 text-sm font-medium text-slate-600 dark:text-slate-300">
          {LINKS.map((l) => (
            <a
              key={l.href}
              href={l.href}
              className="hover:text-[#0EA5E9] dark:hover:text-[#06B6D4] transition-colors"
            >
              {l.label}
            </a>
          ))}
        </nav>

        <div className="flex items-center gap-1.5 sm:gap-2">
          <button
            type="button"
            onClick={onToggleTheme}
            aria-label={theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme'}
            className="min-h-[44px] min-w-[44px] rounded-xl inline-flex items-center justify-center text-slate-600 dark:text-slate-300 hover:bg-slate-200/70 dark:hover:bg-slate-800/80 transition-colors cursor-pointer"
          >
            {theme === 'dark' ? (
              <Sun key="sun" className="w-[18px] h-[18px] icon-swap-enter" />
            ) : (
              <Moon key="moon" className="w-[18px] h-[18px] icon-swap-enter" />
            )}
          </button>

          <a
            href="https://github.com/krrish1411/AeroDrive"
            target="_blank"
            rel="noreferrer"
            aria-label="View AeroDrive on GitHub"
            className="min-h-[44px] min-w-[44px] rounded-xl inline-flex items-center justify-center text-slate-600 dark:text-slate-300 hover:bg-slate-200/70 dark:hover:bg-slate-800/80 transition-colors"
          >
            <Github className="w-[18px] h-[18px]" />
          </a>

          <a
            href="#download"
            className="min-h-[40px] px-4 rounded-full bg-gradient-to-r from-[#0EA5E9] to-[#06B6D4] text-white text-xs sm:text-sm font-semibold inline-flex items-center justify-center shadow-sm active:scale-[0.97] transition-transform whitespace-nowrap"
          >
            Download
          </a>
        </div>
      </div>
    </header>
  );
}
