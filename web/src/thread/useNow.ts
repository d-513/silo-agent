import { useEffect, useState } from "react";

// useNow is the time, moved on every second while active: a running row's
// clock. Inactive it stands still and keeps no timer.
export function useNow(active: boolean): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!active) return;
    setNow(Date.now());
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, [active]);
  return now;
}
