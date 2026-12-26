import type { ReactNode } from 'react';

interface IconCrossfadeProps {
  active: boolean;
  activeIcon: ReactNode;
  idleIcon: ReactNode;
  className?: string;
}

/** Smooth 160ms opacity + scale + 2px blur swap for binary icon toggles. */
export function IconCrossfade({ active, activeIcon, idleIcon, className = 'w-4 h-4' }: IconCrossfadeProps) {
  return (
    <span className={`relative inline-flex items-center justify-center shrink-0 ${className}`}>
      <span
        className={`absolute inset-0 inline-flex items-center justify-center transition-[opacity,transform,filter] duration-[160ms] ease-[cubic-bezier(0.23,1,0.32,1)] ${
          active ? 'opacity-100 scale-100 blur-0' : 'opacity-0 scale-85 blur-[2px] pointer-events-none'
        }`}
      >
        {activeIcon}
      </span>
      <span
        className={`absolute inset-0 inline-flex items-center justify-center transition-[opacity,transform,filter] duration-[160ms] ease-[cubic-bezier(0.23,1,0.32,1)] ${
          active ? 'opacity-0 scale-85 blur-[2px] pointer-events-none' : 'opacity-100 scale-100 blur-0'
        }`}
      >
        {idleIcon}
      </span>
    </span>
  );
}
