import { Capacitor } from '@capacitor/core';

export const isAndroidNative = (): boolean =>
  Capacitor.isNativePlatform() && Capacitor.getPlatform() === 'android';

export const isMobileDevice = (): boolean =>
  isAndroidNative() || (typeof window !== 'undefined' && window.matchMedia('(pointer: coarse)').matches);

export const isLinuxDesktop = (): boolean =>
  !isAndroidNative() && typeof navigator !== 'undefined' && /Linux/i.test(navigator.userAgent) && !/Android/i.test(navigator.userAgent);

export const isDesktopPlatform = (): boolean => !isAndroidNative();
