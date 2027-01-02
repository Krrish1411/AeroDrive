import { useEffect, useState } from 'react';

export function useAnimatedPresence(open: boolean, exitMs = 120) {
  const [rendered, setRendered] = useState(open);
  const [exiting, setExiting] = useState(false);

  useEffect(() => {
    if (open) {
      if (!rendered) setRendered(true);
      if (exiting) setExiting(false);
      return;
    }
    if (!rendered) return;
    setExiting(true);
    const t = window.setTimeout(() => {
      setRendered(false);
      setExiting(false);
    }, exitMs);
    return () => window.clearTimeout(t);
  }, [open, rendered, exiting, exitMs]);

  return { rendered, exiting };
}
