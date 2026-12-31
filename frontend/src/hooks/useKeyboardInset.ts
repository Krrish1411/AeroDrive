import { useEffect } from 'react';
import { Capacitor } from '@capacitor/core';

/**
 * Tracks the active soft-keyboard height via window.visualViewport and exposes
 * it as the CSS custom property `--aero-kb-inset` on :root so fixed modals and
 * bottom sheets shift smoothly above the keyboard. On native Android, MainActivity
 * owns `--aero-kb-inset` directly so visualViewport never clobbers it with 0px.
 */
export function useKeyboardInset() {
  useEffect(() => {
    if (Capacitor.isNativePlatform() && Capacitor.getPlatform() === 'android') {
      return;
    }
    const vv = window.visualViewport;
    if (!vv) return;

    const update = () => {
      const inset = Math.max(0, Math.round(window.innerHeight - vv.height - vv.offsetTop));
      document.documentElement.style.setProperty('--aero-kb-inset', `${inset}px`);
    };

    update();
    vv.addEventListener('resize', update);
    vv.addEventListener('scroll', update);
    return () => {
      vv.removeEventListener('resize', update);
      vv.removeEventListener('scroll', update);
      document.documentElement.style.setProperty('--aero-kb-inset', '0px');
    };
  }, []);
}
