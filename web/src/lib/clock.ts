/*
 * A clock that follows the server. The browser's own clock can be minutes out, so
 * anything that counts down to a deadline reads `serverNow()` instead of
 * `Date.now()`. The offset is display-only: the server alone decides whether a bid
 * arrived in time.
 *
 * Sources of truth, from coarse to exact:
 *   - <ServerClockSync>, rendered once by the root layout with the server's time;
 *   - `server_time` in live-event heartbeats (call `syncServerClock` on each one).
 */

type Listener = () => void;

let offsetMs = 0;
let timer: ReturnType<typeof setTimeout> | undefined;
const listeners = new Set<Listener>();

/** Milliseconds since the epoch according to the server. */
export function serverNow(): number {
  return Date.now() + offsetMs;
}

/** How far the server clock is ahead of this device, in milliseconds. */
export function clockOffset(): number {
  return offsetMs;
}

/**
 * Records what time the server reported. `receivedAt` is the local time at which that
 * value was current: the moment the response or event arrived.
 */
export function syncServerClock(serverTime: number | string | Date, receivedAt = Date.now()): void {
  const serverMs = new Date(serverTime).getTime();
  if (Number.isNaN(serverMs)) return;
  offsetMs = serverMs - receivedAt;
  if (listeners.size > 0) {
    restart();
    notify();
  }
}

function notify(): void {
  for (const listener of listeners) listener();
}

/** Fires just after each whole second of server time, so every countdown turns together. */
function schedule(): void {
  const untilNextSecond = 1000 - (((serverNow() % 1000) + 1000) % 1000);
  timer = setTimeout(() => {
    notify();
    schedule();
  }, untilNextSecond + 4);
}

function restart(): void {
  if (timer !== undefined) clearTimeout(timer);
  schedule();
}

function onVisibilityChange(): void {
  // Timers are throttled in background tabs; catch up as soon as the tab returns.
  if (document.visibilityState === 'visible') {
    restart();
    notify();
  }
}

/**
 * Subscribes to the once-per-second tick. The timer runs only while something is
 * subscribed. Shaped for `useSyncExternalStore`.
 */
export function subscribeToSeconds(listener: Listener): () => void {
  listeners.add(listener);
  if (listeners.size === 1) {
    schedule();
    document.addEventListener('visibilitychange', onVisibilityChange);
  }
  return () => {
    listeners.delete(listener);
    if (listeners.size === 0) {
      if (timer !== undefined) clearTimeout(timer);
      timer = undefined;
      document.removeEventListener('visibilitychange', onVisibilityChange);
    }
  };
}

/** Test helper: forget the offset and stop the timer. */
export function resetClock(): void {
  offsetMs = 0;
  if (timer !== undefined) clearTimeout(timer);
  timer = undefined;
  listeners.clear();
}
