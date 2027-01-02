import { ArchitectureSection } from './components/ArchitectureSection';
import { DownloadHub } from './components/DownloadHub';
import { FeatureBento } from './components/FeatureBento';
import { Footer } from './components/Footer';
import { HeroSection } from './components/HeroSection';
import { HighlightsStrip } from './components/HighlightsStrip';
import { Navbar } from './components/Navbar';
import { SetupAccordion } from './components/SetupAccordion';
import { useGitHubRelease } from './hooks/useGitHubRelease';
import { useTheme } from './hooks/useTheme';

export default function App() {
  const { theme, toggleTheme } = useTheme();
  const release = useGitHubRelease();

  return (
    <div className="min-h-screen bg-[#F8FAFC] dark:bg-[#070B14] text-slate-900 dark:text-slate-100 overflow-x-clip transition-colors duration-200">
      <a
        href="#main-content"
        className="sr-only focus:not-sr-only focus:fixed focus:top-3 focus:left-3 focus:z-[100] focus:px-4 focus:py-2 focus:rounded-xl focus:bg-[#0369a1] focus:text-white focus:text-sm focus:font-semibold"
      >
        Skip to content
      </a>
      <Navbar theme={theme} onToggleTheme={toggleTheme} />
      <main id="main-content">
        <HeroSection release={release} />
        <HighlightsStrip />
        <ArchitectureSection />
        <FeatureBento />
        <DownloadHub release={release} />
        <SetupAccordion />
      </main>
      <Footer />
    </div>
  );
}
