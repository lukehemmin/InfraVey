'use client';

import { useEffect, useRef } from 'react';
import { POLL_INTERVAL_MS, startPoller } from '@/lib/poller';

/** Calls the latest `tick` periodically while the tab is visible; see `startPoller`. */
export function usePolling(tick: () => Promise<void>, intervalMs: number = POLL_INTERVAL_MS) {
  const tickRef = useRef(tick);
  useEffect(() => {
    tickRef.current = tick;
  }, [tick]);

  useEffect(() => {
    const poller = startPoller(() => tickRef.current(), intervalMs, {
      isVisible: () => document.visibilityState === 'visible',
      setTimer: (fn, ms) => window.setTimeout(fn, ms),
      clearTimer: (handle) => window.clearTimeout(handle as number | undefined),
    });
    document.addEventListener('visibilitychange', poller.visibilityChanged);
    return () => {
      document.removeEventListener('visibilitychange', poller.visibilityChanged);
      poller.stop();
    };
  }, [intervalMs]);
}
