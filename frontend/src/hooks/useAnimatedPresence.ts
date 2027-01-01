import { useEffect, useState } from 'react';

export function useAnimatedPresence(open: boolean, exitMs = 120) {
  const [rendered, setRendered] = useState(open);
  const [exiting, setExiting] = useState(false);

  useEffect(() => {
    if (open) {
      setRendered(true);
      setExiting(false);
      return;
    }
    if (!rendered) return;
    setExiting(true);
    const t = window.setTimeout(() => {
      setRendered(false);
      setExiting(false);
    }, exitMs);
    return () => window.clearTimeout(t);
  }, [open, rendered, exitMs]);

  return { rendered, exiting };
}
