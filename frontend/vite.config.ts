import path from 'node:path';
import { defineConfig, type Plugin } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';

/** Drops legacy .woff fallbacks emitted by @fontsource so dist/ ships Latin .woff2 only. */
function woff2Only(): Plugin {
  return {
    name: 'aerodrive-woff2-only',
    enforce: 'post',
    generateBundle(_, bundle) {
      for (const [fileName, asset] of Object.entries(bundle)) {
        if (fileName.endsWith('.woff') || /latin-ext|cyrillic|greek|vietnamese/i.test(fileName)) {
          delete bundle[fileName];
        } else if (fileName.endsWith('.css') && asset.type === 'asset' && typeof asset.source === 'string') {
          asset.source = asset.source
            .replace(/,\s*url\([^)]+\.woff\)\s*format\(["']woff["']\)/g, '')
            .replace(/@font-face\{[^}]*(?:latin-ext|cyrillic|greek|vietnamese)[^}]*\}/gi, '');
        }
      }
    },
  };
}

export default defineConfig({
  plugins: [react(), tailwindcss(), woff2Only()],
  resolve: {
    alias: {
      '@': path.resolve(__dirname, './src'),
    },
  },
  server: {
    host: '127.0.0.1',
    port: 5173,
    strictPort: true,
  },
  build: {
    outDir: 'dist',
    target: 'es2022',
    rollupOptions: {
      output: {
        manualChunks: {
          vendor: ['react', 'react-dom', 'zustand'],
          virtual: ['@tanstack/react-virtual'],
        },
      },
    },
  },
});
