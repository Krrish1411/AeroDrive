import { useEffect } from 'react';

/**
 * Tracks the active soft-keyboard height via window.visualViewport and exposes
 * it as the CSS custom property `--aero-kb-inset` on :root so fixed modals and
 * bottom sheets shift smoothly above the Android keyboard when adjustNothing is set.
 */
export function useKeyboardInset() {
  useEffect(() => {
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
