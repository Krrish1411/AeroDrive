import { Navbar } from './components/Navbar';
import { HeroSection } from './components/HeroSection';
import { useGitHubRelease } from './hooks/useGitHubRelease';
import { useTheme } from './hooks/useTheme';

export default function App() {
  const { theme, toggleTheme } = useTheme();
  const release = useGitHubRelease();

  return (
    <div className="min-h-screen bg-[#F8FAFC] dark:bg-[#070B14] text-slate-900 dark:text-slate-100 overflow-x-clip transition-colors duration-200">
      <Navbar theme={theme} onToggleTheme={toggleTheme} />
      <main>
        <HeroSection release={release} />
      </main>
    </div>
  );
}
