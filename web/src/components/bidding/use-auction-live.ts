'use client';

import { useCallback, useEffect, useReducer, useRef, useSyncExternalStore } from 'react';
import { api, unwrap } from '@/lib/api/client';
import { serverNow, subscribeToSeconds, syncServerClock } from '@/lib/clock';
import {
  displayPhase,
  initLiveState,
  isTerminal,
  liveReducer,
  readStreamState,
  type AuctionLiveState,
  type AuctionPhase,
  type AuctionState,
  type LiveTimings,
} from './auction-live.logic';

const API_BASE = '/api';
const MAX_TIMEOUT_MS = 2 ** 31 - 1;

const subscribeToVisibility = (onChange: () => void) => {
  document.addEventListener('visibilitychange', onChange);
  return () => document.removeEventListener('visibilitychange', onChange);
};
const isHidden = () => document.visibilityState === 'hidden';
const neverHidden = () => false;

export interface AuctionLive {
  live: AuctionLiveState;
  /**
   * Offers a state that arrived another way, in the answer to a bid. It replaces the
   * held state only when its version is newer.
   */
  observe: (state: AuctionState) => void;
}

/**
 * Keeps the public state of one auction current while the page is open.
 *
 * It follows the event stream on this origin's /api path. Every connection is a new
 * one, so the server always begins with a snapshot. When the stream cannot be opened,
 * keeps failing or goes silent, the state is polled instead and the stream is tried
 * again from time to time. A hidden tab holds no connection; on return it catches up
 * from a fresh snapshot. The reducer (auction-live.logic.ts) decides what any of this
 * means for what is shown.
 */
export function useAuctionLive(
  initialState: AuctionState,
  timingOverrides?: Partial<LiveTimings>,
): AuctionLive {
  const [live, dispatch] = useReducer(liveReducer, undefined, () =>
    initLiveState(initialState, timingOverrides),
  );
  const auctionId = live.auction.auction_id;
  const terminal = isTerminal(live.auction);
  const { timings } = live;
  const hidden = useSyncExternalStore(subscribeToVisibility, isHidden, neverHidden);

  const pollOnce = useCallback(
    async (signal: AbortSignal): Promise<boolean> => {
      try {
        const state = await unwrap(
          api.GET('/v1/auctions/{auction_id}/state', {
            params: { path: { auction_id: auctionId } },
            signal,
          }),
        );
        if (signal.aborted) return false;
        dispatch({ type: 'polled', state, receivedAt: Date.now() });
        return true;
      } catch {
        // Silence is noticed by the tick; a failed poll needs no other handling.
        return false;
      }
    },
    [auctionId],
  );

  // Countdowns everywhere on the page read the shared clock: keep it on server time.
  useEffect(() => {
    if (live.clock) syncServerClock(live.clock.serverTimeMs, live.clock.receivedAt);
  }, [live.clock]);

  // Set by the connection effect; lets the staleness effect ask it to change mechanism.
  const fallBack = useRef<(() => void) | null>(null);

  useEffect(() => {
    if (terminal || hidden) return undefined;

    let stopped = false;
    let source: EventSource | null = null;
    let failures = 0;
    let polling = false;
    let reconnectTimer: ReturnType<typeof setTimeout> | undefined;
    let pollTimer: ReturnType<typeof setTimeout> | undefined;
    const requests = new AbortController();

    const closeSource = () => {
      source?.close();
      source = null;
    };

    const stopPolling = () => {
      polling = false;
      clearTimeout(pollTimer);
    };

    const pollLoop = async () => {
      await pollOnce(requests.signal);
      if (stopped || !polling) return;
      pollTimer = setTimeout(() => void pollLoop(), timings.pollIntervalMs);
    };

    const startPolling = () => {
      if (polling) return;
      polling = true;
      dispatch({ type: 'transport', transport: 'polling' });
      void pollLoop();
    };

    const handle =
      (kind: 'snapshot' | 'update' | 'resync' | 'heartbeat') => (event: MessageEvent<string>) => {
        if (stopped) return;
        const receivedAt = Date.now();
        let data: unknown;
        try {
          data = JSON.parse(event.data);
        } catch {
          return;
        }

        if (kind === 'heartbeat') {
          const serverTime = (data as { server_time?: unknown } | null)?.server_time;
          if (typeof serverTime !== 'string') return;
          dispatch({ type: 'heartbeat', serverTime, receivedAt });
        } else {
          const state = readStreamState(data, auctionId);
          if (!state) return;
          dispatch({ type: kind, state, receivedAt });
          if (isTerminal(state)) {
            // Final: the server ends the stream now. Do not let that look like a failure.
            stopped = true;
            closeSource();
            stopPolling();
            clearTimeout(reconnectTimer);
            return;
          }
        }
        // The stream is delivering again.
        failures = 0;
        if (polling) stopPolling();
      };

    const connect = () => {
      if (stopped) return;
      closeSource();
      if (typeof EventSource === 'undefined') {
        startPolling();
        return;
      }
      const opened = new EventSource(
        `${API_BASE}/v1/auctions/${encodeURIComponent(auctionId)}/events`,
      );
      source = opened;
      opened.addEventListener('snapshot', handle('snapshot'));
      opened.addEventListener('update', handle('update'));
      opened.addEventListener('resync', handle('resync'));
      opened.addEventListener('heartbeat', handle('heartbeat'));
      opened.addEventListener('error', () => {
        if (stopped || source !== opened) return;
        // Reconnection is handled here, not by the browser: a new connection starts
        // from a snapshot, and repeated failures must lead to polling.
        closeSource();
        dispatch({ type: 'stream_lost' });
        const delay = timings.reconnectDelaysMs[failures];
        failures += 1;
        if (polling) {
          reconnectTimer = setTimeout(connect, timings.streamRetryMs);
        } else if (delay === undefined) {
          startPolling();
          reconnectTimer = setTimeout(connect, timings.streamRetryMs);
        } else {
          reconnectTimer = setTimeout(connect, delay);
        }
      });
    };

    fallBack.current = () => {
      if (stopped || polling) return;
      closeSource();
      clearTimeout(reconnectTimer);
      startPolling();
      reconnectTimer = setTimeout(connect, timings.streamRetryMs);
    };

    connect();
    const tick = setInterval(() => dispatch({ type: 'tick', now: Date.now() }), 1_000);

    return () => {
      stopped = true;
      fallBack.current = null;
      closeSource();
      requests.abort();
      clearTimeout(reconnectTimer);
      clearTimeout(pollTimer);
      clearInterval(tick);
    };
  }, [auctionId, terminal, hidden, timings, pollOnce]);

  // Back from a hidden tab: whatever is held may be old.
  const wasHidden = useRef(false);
  useEffect(() => {
    if (wasHidden.current && !hidden) dispatch({ type: 'resumed', now: Date.now() });
    wasHidden.current = hidden;
  }, [hidden]);

  // A stream that has gone silent is probably dead: poll, and try the stream again later.
  useEffect(() => {
    if (live.connection === 'stale' && live.transport === 'stream') fallBack.current?.();
  }, [live.connection, live.transport]);

  // A gap, a lost stream or a resumed tab: fetch the authoritative state until one arrives.
  const { needsSnapshot } = live;
  useEffect(() => {
    if (!needsSnapshot || terminal || hidden) return undefined;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    const attempt = async () => {
      const answered = await pollOnce(controller.signal);
      if (!answered && !controller.signal.aborted) {
        timer = setTimeout(() => void attempt(), timings.pollIntervalMs);
      }
    };
    void attempt();
    return () => {
      controller.abort();
      clearTimeout(timer);
    };
  }, [needsSnapshot, terminal, hidden, timings, pollOnce]);

  // Past the deadline the result is the server's to report. Ask for it until it comes,
  // whatever the stream is doing; this never decides anything by itself.
  const endsAt = live.auction.ends_at;
  const clockOffset = live.clock?.offsetMs;
  useEffect(() => {
    if (terminal || hidden) return undefined;
    const deadline = Date.parse(endsAt);
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    const check = async () => {
      const remaining = deadline - serverNow();
      if (remaining > 0) {
        timer = setTimeout(() => void check(), Math.min(remaining + 250, MAX_TIMEOUT_MS));
        return;
      }
      await pollOnce(controller.signal);
      if (!controller.signal.aborted) {
        timer = setTimeout(() => void check(), timings.pollIntervalMs);
      }
    };
    timer = setTimeout(
      () => void check(),
      Math.min(Math.max(0, deadline - serverNow()) + 250, MAX_TIMEOUT_MS),
    );
    return () => {
      controller.abort();
      clearTimeout(timer);
    };
  }, [endsAt, clockOffset, terminal, hidden, timings, pollOnce]);

  const observe = useCallback((state: AuctionState) => dispatch({ type: 'observed', state }), []);

  return { live, observe };
}

/**
 * The phase to show right now. It moves from `live` to `confirming` when the server's
 * clock passes the deadline, at that moment rather than on the next whole second, and
 * to `closed` only when the server says so.
 */
export function useDisplayPhase(auction: AuctionState): AuctionPhase {
  const phase = useSyncExternalStore(
    subscribeToSeconds,
    () => displayPhase(auction, serverNow()),
    // The server evaluated `phase` when it read the state; start from that.
    () => auction.phase,
  );
  const [, recheck] = useReducer((count: number) => count + 1, 0);

  // The shared tick lands on whole seconds; a deadline rarely does.
  const boundary =
    phase === 'upcoming' ? auction.starts_at : phase === 'live' ? auction.ends_at : null;
  useEffect(() => {
    if (!boundary) return undefined;
    const delay = Date.parse(boundary) - serverNow();
    if (delay <= 0 || delay > MAX_TIMEOUT_MS) return undefined;
    const timer = setTimeout(recheck, delay + 4);
    return () => clearTimeout(timer);
  }, [boundary]);

  return phase;
}
