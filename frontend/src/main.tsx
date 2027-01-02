import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import '@fontsource/jetbrains-mono/latin-400.css';
import '@fontsource/jetbrains-mono/latin-500.css';
import '@fontsource/jetbrains-mono/latin-600.css';
import './styles/tokens.css';
import './styles/motion.css';
import { isAndroidNative, isLinuxDesktop } from './lib/platform';
import { ErrorBoundary } from './components/ui/ErrorBoundary';
import App from './App';

if (isLinuxDesktop()) {
  document.documentElement.classList.add('linux-desktop');
}
if (isAndroidNative()) {
  document.documentElement.classList.add('android-webview');
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ErrorBoundary scope="root">
      <App />
    </ErrorBoundary>
  </StrictMode>
);
