/** Refresh cadence for monitoring views. Agents sample every 5 s; Core marks a node offline after 30 s. */
export const POLL_INTERVAL_MS = 10_000;

export interface PollerEnv {
  isVisible: () => boolean;
  setTimer: (fn: () => void, ms: number) => unknown;
  clearTimer: (handle: unknown) => void;
}

export interface Poller {
  /** Call when page visibility changes; a visible page refreshes immediately. */
  visibilityChanged: () => void;
  stop: () => void;
}

/**
 * Runs `tick` every `intervalMs` while the page is visible. Calls never
 * overlap, hidden pages make no requests, and a failed tick does not stop
 * later ones (the caller surfaces its own error).
 */
export function startPoller(tick: () => Promise<void>, intervalMs: number, env: PollerEnv): Poller {
  let timer: unknown;
  let running = false;
  let stopped = false;

  const schedule = () => {
    env.clearTimer(timer);
    timer = stopped ? undefined : env.setTimer(run, intervalMs);
  };

  async function run() {
    timer = undefined;
    if (stopped || running || !env.isVisible()) return;
    running = true;
    try {
      await tick();
    } catch {
      // The tick owns error reporting; keep polling.
    } finally {
      running = false;
      schedule();
    }
  }

  schedule();
  return {
    visibilityChanged() {
      if (stopped || !env.isVisible()) return;
      if (running) return; // the in-flight tick reschedules itself
      env.clearTimer(timer);
      void run();
    },
    stop() {
      stopped = true;
      env.clearTimer(timer);
      timer = undefined;
    },
  };
}
