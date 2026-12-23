import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { clockOffset, resetClock, serverNow } from '@/lib/clock';
import { FakeAuctionServer, installFakeNetwork } from '@/test/fake-auction-server';
import { simulatedLot024, type SimulatedLotOptions } from '@/test/fixtures/bidding';
import { displayPhase, type LiveTimings } from './auction-live.logic';
import { useAuctionLive, useDisplayPhase } from './use-auction-live';

const START = Date.parse('2026-12-23T11:00:00Z');
const HOUR = 3_600_000;

const TIMINGS: LiveTimings = {
  heartbeatIntervalMs: 15_000,
  pollIntervalMs: 3_000,
  reconnectDelaysMs: [1_000, 2_000],
  streamRetryMs: 30_000,
};

let server: FakeAuctionServer;
let uninstall: () => void;
let visibility: DocumentVisibilityState;

const advance = (milliseconds: number) =>
  act(async () => {
    await vi.advanceTimersByTimeAsync(milliseconds);
  });

function setVisibility(state: DocumentVisibilityState) {
  visibility = state;
  act(() => {
    document.dispatchEvent(new Event('visibilitychange'));
  });
}

function mount(options: Partial<SimulatedLotOptions> = {}, timings: Partial<LiveTimings> = {}) {
  const auction = simulatedLot024({ now: START, endsInMs: HOUR, ...options });
  server.add(auction);
  const id = auction.state.auction_id;
  const hook = renderHook(() => useAuctionLive(auction.state, { ...TIMINGS, ...timings }));
  return {
    id,
    hook,
    live: () => hook.result.current.live,
    stateRequests: () => server.countOf('GET', '/state'),
  };
}

beforeEach(() => {
  vi.useFakeTimers();
  vi.setSystemTime(START);
  resetClock();
  visibility = 'visible';
  vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visibility);
  server = new FakeAuctionServer({ heartbeatIntervalMs: TIMINGS.heartbeatIntervalMs });
  uninstall = installFakeNetwork(server);
});

afterEach(() => {
  uninstall();
  resetClock();
  vi.useRealTimers();
});

describe('useAuctionLive', () => {
  it('follows the event stream on the same-origin API path', async () => {
    const { id, live, stateRequests } = mount();
    await advance(10);
    expect(server.streamCount(id)).toBe(1);
    expect(live().connection).toBe('live');

    act(() => void server.rivalBid(id));
    expect(live().auction.version).toBe(18);
    expect(live().auction.current_bid?.amount).toBe('8475000.00');
    // The stream is enough: nothing is polled while it delivers.
    await advance(60_000);
    expect(stateRequests()).toBe(0);
    expect(live().connection).toBe('live');
  });

  it('keeps the shared clock on server time, from snapshots and heartbeats', async () => {
    const { live } = mount();
    await advance(10);
    expect(clockOffset()).toBe(0);

    // The server's clock is ten minutes ahead of this device's.
    act(() => server.setNow(Date.now() + 600_000));
    expect(live().clock?.offsetMs).toBe(600_000);
    expect(clockOffset()).toBe(600_000);
  });

  it('reconnects with a fresh snapshot after the stream drops', async () => {
    const { id, live } = mount();
    await advance(10);

    act(() => server.setStream(id, 'refused'));
    expect(live().connection).toBe('reconnecting');
    // Two bids are accepted while nothing is connected.
    server.rivalBid(id);
    server.rivalBid(id);
    server.setStateUnavailable(id, true);
    await advance(500);
    expect(live().auction.version).toBe(17);

    server.setStream(id, 'open');
    await advance(1_000);
    expect(server.streamCount(id)).toBe(1);
    expect(live().connection).toBe('live');
    expect(live().auction.version).toBe(19);
    expect(live().needsSnapshot).toBe(false);
  });

  it('fetches the state at once when the stream is lost, without waiting to reconnect', async () => {
    const { id, live, stateRequests } = mount();
    await advance(10);
    server.rivalBid(id);
    act(() => server.setStream(id, 'refused'));
    await advance(50);
    expect(stateRequests()).toBe(1);
    expect(live().auction.version).toBe(18);
    // Fresh figures do not make a broken stream live.
    expect(live().connection).toBe('reconnecting');
  });

  it('falls back to polling when the stream keeps failing, and says so', async () => {
    const { id, live, stateRequests } = mount({ stream: 'refused' });
    await advance(10);
    expect(live().connection).toBe('reconnecting');
    await advance(1_000 + 2_000 + 50);
    expect(live().transport).toBe('polling');
    expect(live().connection).toBe('polling');
    expect(server.streamAttempts).toBe(3);

    server.rivalBid(id);
    await advance(TIMINGS.pollIntervalMs);
    expect(live().auction.version).toBe(18);
    const polls = stateRequests();
    await advance(TIMINGS.pollIntervalMs * 3);
    expect(stateRequests()).toBe(polls + 3);
  });

  it('goes back to the stream when it works again, and stops polling', async () => {
    const { id, live, stateRequests } = mount({ stream: 'refused' });
    await advance(3_100);
    expect(live().connection).toBe('polling');

    server.setStream(id, 'open');
    await advance(TIMINGS.streamRetryMs);
    expect(live().connection).toBe('live');
    expect(server.streamCount(id)).toBe(1);
    const polls = stateRequests();
    await advance(60_000);
    expect(stateRequests()).toBe(polls);
  });

  it('polls from the start where the browser has no EventSource', async () => {
    vi.stubGlobal('EventSource', undefined);
    const { id, live } = mount();
    await advance(50);
    expect(server.streamAttempts).toBe(0);
    expect(live().connection).toBe('polling');
    server.rivalBid(id);
    await advance(TIMINGS.pollIntervalMs);
    expect(live().auction.version).toBe(18);
  });

  it('says stale when the stream goes silent, then polls instead', async () => {
    const { id, live } = mount({ stream: 'silent', stateUnavailable: true });
    await advance(10);
    expect(live().connection).toBe('live');

    // Two heartbeats missed, plus the allowance.
    await advance(37_000);
    expect(live().connection).toBe('stale');
    expect(live().transport).toBe('polling');
    expect(server.streamCount(id)).toBe(0);

    // Polling starts to answer: no longer stale, but not live either.
    server.rivalBid(id);
    server.setStateUnavailable(id, false);
    await advance(TIMINGS.pollIntervalMs + 100);
    expect(live().connection).toBe('polling');
    expect(live().auction.version).toBe(18);
  });

  it('asks for a fresh snapshot when a version was skipped', async () => {
    const { id, hook, live, stateRequests } = mount();
    await advance(10);
    server.setStream(id, 'silent');
    server.rivalBid(id);
    const skipped = server.rivalBid(id);
    expect(skipped?.seq).toBe(16);
    server.rivalBid(id);

    // A bid response from two versions back arrives; the stream delivered nothing.
    const behind = { ...server.stateOf(id), version: 19 };
    act(() => hook.result.current.observe(behind));
    expect(live().needsSnapshot).toBe(true);
    await advance(50);
    expect(stateRequests()).toBe(1);
    expect(live().auction.version).toBe(20);
    expect(live().needsSnapshot).toBe(false);
  });

  it('holds no connection while the tab is hidden and catches up when it returns', async () => {
    const { id, live, stateRequests } = mount();
    await advance(10);
    setVisibility('hidden');
    expect(server.streamCount(id)).toBe(0);

    server.rivalBid(id);
    server.rivalBid(id);
    const attempts = server.streamAttempts;
    await advance(120_000);
    // Paused: no stream, no polling, and silence is not called stale.
    expect(server.streamAttempts).toBe(attempts);
    expect(stateRequests()).toBe(0);
    expect(live().connection).toBe('live');
    expect(live().auction.version).toBe(17);

    setVisibility('visible');
    await advance(50);
    expect(server.streamCount(id)).toBe(1);
    expect(live().auction.version).toBe(19);
    expect(live().needsSnapshot).toBe(false);
    expect(live().connection).toBe('live');
  });

  it('asks the server for the result once the deadline has passed, and stops at the final state', async () => {
    const { id, live, stateRequests } = mount(
      { endsInMs: 2_000, stream: 'silent', closeDelayMs: 4_000 },
      { pollIntervalMs: 1_000 },
    );
    await advance(1_900);
    expect(stateRequests()).toBe(0);

    await advance(1_500);
    expect(stateRequests()).toBeGreaterThan(0);
    // The server has not closed it, so nothing here has either: same version, no result.
    expect(server.stateOf(id).phase).toBe('confirming');
    expect(live().auction.version).toBe(17);
    expect(live().auction.result).toBeNull();
    expect(displayPhase(live().auction, serverNow())).toBe('confirming');

    await advance(4_000);
    expect(live().auction.phase).toBe('closed');
    expect(live().auction.result).toBe('sold');

    const requests = stateRequests();
    const attempts = server.streamAttempts;
    await advance(120_000);
    expect(stateRequests()).toBe(requests);
    expect(server.streamAttempts).toBe(attempts);
    expect(server.streamCount(id)).toBe(0);
  });

  it('does not reconnect after the stream ends with the final event', async () => {
    const { id, live } = mount({ endsInMs: 2_000, closeDelayMs: 500 });
    await advance(10);
    const attempts = server.streamAttempts;
    await advance(3_000);
    expect(live().auction.phase).toBe('closed');
    await advance(120_000);
    expect(server.streamAttempts).toBe(attempts);
    expect(server.streamCount(id)).toBe(0);
    expect(live().connection).toBe('live');
  });

  it('closes the stream and stops every timer when it unmounts', async () => {
    const { id, hook, stateRequests } = mount();
    await advance(10);
    expect(server.streamCount(id)).toBe(1);

    hook.unmount();
    expect(server.streamCount(id)).toBe(0);
    const attempts = server.streamAttempts;
    await advance(300_000);
    expect(server.streamAttempts).toBe(attempts);
    expect(stateRequests()).toBe(0);
  });
});

describe('useDisplayPhase', () => {
  it('shows "confirming" at the deadline itself, and "closed" only when the server says so', async () => {
    const auction = simulatedLot024({ now: START, endsInMs: 2_300, closeDelayMs: 1_000 });
    server.add(auction);
    const hook = renderHook(() => {
      const { live } = useAuctionLive(auction.state, TIMINGS);
      return { phase: useDisplayPhase(live.auction), live };
    });
    await advance(10);
    expect(hook.result.current.phase).toBe('live');

    await advance(2_280);
    expect(hook.result.current.phase).toBe('live');
    // The deadline does not fall on a whole second; the phase still turns with it.
    await advance(20);
    expect(hook.result.current.phase).toBe('confirming');
    expect(hook.result.current.live.auction.result).toBeNull();

    await advance(1_300);
    expect(hook.result.current.phase).toBe('closed');
    expect(hook.result.current.live.auction.result).toBe('sold');
  });

  it('returns to live when a bid in the last moments moves the deadline', async () => {
    const auction = simulatedLot024({ now: START, endsInMs: 1_500, closeDelayMs: 1_000 });
    server.add(auction);
    const hook = renderHook(() => {
      const { live } = useAuctionLive(auction.state, TIMINGS);
      return { phase: useDisplayPhase(live.auction), live };
    });
    await advance(1_000);
    act(() => void server.rivalBid(auction.state.auction_id));
    expect(hook.result.current.live.extension?.count).toBe(1);

    await advance(1_000);
    // Past the old deadline, well before the new one.
    expect(hook.result.current.phase).toBe('live');
  });
});
