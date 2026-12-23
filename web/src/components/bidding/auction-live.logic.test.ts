import { describe, expect, it } from 'vitest';
import { amount, lot024State } from '@/test/fixtures/bidding';
import {
  auctionOutcome,
  DEFAULT_TIMINGS,
  displayPhase,
  initLiveState,
  liveReducer,
  readStreamState,
  remainingMs,
  serverTimeAt,
  staleAfterMs,
  type AuctionLiveState,
  type AuctionState,
  type LiveAction,
} from './auction-live.logic';
import { liveAnnouncements, type AnnouncedView } from './bid-view.logic';

const T0 = Date.parse('2026-12-23T11:00:00Z');
const ENDS = Date.parse('2026-12-24T13:00:00Z');

const run = (live: AuctionLiveState, ...actions: LiveAction[]) => actions.reduce(liveReducer, live);

/** Version 18: Bidder 6 bid 8,475,000. */
const v18 = (overrides: Partial<AuctionState> = {}) =>
  lot024State({
    version: 18,
    current_bid: amount(8_475_000),
    bid_count: 15,
    min_next_bid: amount(8_500_000),
    leader_alias: 'Bidder 6',
    last_bid: {
      seq: 15,
      alias: 'Bidder 6',
      amount: amount(8_475_000),
      accepted_at: '2026-12-23T11:02:36Z',
      extended: false,
    },
    server_time: '2026-12-23T11:02:36Z',
    ...overrides,
  });

const v19 = (overrides: Partial<AuctionState> = {}) =>
  v18({ version: 19, current_bid: amount(8_500_000), bid_count: 16, ...overrides });

const closedSold = () =>
  v18({
    version: 19,
    status: 'closed',
    phase: 'closed',
    result: 'sold',
    final_amount: amount(8_475_000),
    closed_at: '2026-12-24T13:00:01Z',
    server_time: '2026-12-24T13:00:01Z',
  });

const start = () => initLiveState(lot024State());

describe('versions', () => {
  it('starts from the snapshot the page was rendered with, with nothing to report', () => {
    const live = start();
    expect(live.auction.version).toBe(17);
    expect(live.connection).toBe('live');
    expect(live.needsSnapshot).toBe(false);
    expect(live.extension).toBeNull();
  });

  it('replaces the state with a newer version', () => {
    const live = run(start(), { type: 'update', state: v18(), receivedAt: T0 });
    expect(live.auction.version).toBe(18);
    expect(live.auction.current_bid).toEqual(amount(8_475_000));
    expect(live.needsSnapshot).toBe(false);
  });

  it.each(['snapshot', 'resync', 'update', 'polled'] as const)(
    'ignores a %s whose version is not newer than the one held',
    (type) => {
      const held = run(start(), { type: 'update', state: v18(), receivedAt: T0 });
      const same = liveReducer(held, {
        type,
        state: v18({ current_bid: amount(1) }),
        receivedAt: T0,
      });
      const older = liveReducer(held, { type, state: lot024State(), receivedAt: T0 });
      expect(same.auction).toBe(held.auction);
      expect(older.auction).toBe(held.auction);
    },
  );

  it('ignores an old state replayed with a stored bid outcome, and changes nothing else', () => {
    const held = run(start(), { type: 'update', state: v19(), receivedAt: T0 });
    expect(liveReducer(held, { type: 'observed', state: v18() })).toBe(held);
  });

  it('applies a newer state that arrives with a bid response before the stream delivers it', () => {
    const live = run(start(), { type: 'observed', state: v18() });
    expect(live.auction.version).toBe(18);
    // The stream then delivers the same version: nothing changes.
    const after = liveReducer(live, { type: 'update', state: v18(), receivedAt: T0 });
    expect(after.auction).toBe(live.auction);
  });

  it('ignores a state that belongs to another auction', () => {
    const other = v18({ auction_id: '11111111-1111-4111-8111-111111111111' });
    expect(run(start(), { type: 'update', state: other, receivedAt: T0 }).auction.version).toBe(17);
  });

  it('accepts nothing after a final state', () => {
    const closed = run(start(), { type: 'update', state: closedSold(), receivedAt: T0 });
    const later = liveReducer(closed, {
      type: 'update',
      state: lot024State({ version: 12 }),
      receivedAt: T0,
    });
    expect(later.auction).toBe(closed.auction);
    expect(liveReducer(closed, { type: 'tick', now: T0 + 3_600_000 })).toBe(closed);
    expect(liveReducer(closed, { type: 'stream_lost' })).toBe(closed);
  });
});

describe('gaps', () => {
  it('asks for a fresh snapshot when an update skips a version, keeping the newer state', () => {
    const live = run(start(), { type: 'update', state: v19(), receivedAt: T0 });
    expect(live.auction.version).toBe(19);
    expect(live.needsSnapshot).toBe(true);
  });

  it('asks for a fresh snapshot when a bid response is more than one version ahead', () => {
    expect(run(start(), { type: 'observed', state: v19() }).needsSnapshot).toBe(true);
    expect(run(start(), { type: 'observed', state: v18() }).needsSnapshot).toBe(false);
  });

  it.each(['snapshot', 'resync', 'polled'] as const)('is satisfied by a %s', (type) => {
    const gapped = run(start(), { type: 'update', state: v19(), receivedAt: T0 });
    const fresh = liveReducer(gapped, { type, state: v19(), receivedAt: T0 + 50 });
    expect(fresh.needsSnapshot).toBe(false);
  });

  it('is not satisfied by further updates', () => {
    const gapped = run(start(), { type: 'update', state: v19(), receivedAt: T0 });
    const next = liveReducer(gapped, {
      type: 'update',
      state: v19({ version: 20 }),
      receivedAt: T0,
    });
    expect(next.needsSnapshot).toBe(true);
  });

  it('does not treat a snapshot that is several versions ahead as a gap', () => {
    const live = run(start(), { type: 'snapshot', state: v19(), receivedAt: T0 });
    expect(live.auction.version).toBe(19);
    expect(live.needsSnapshot).toBe(false);
  });
});

describe('reconnecting', () => {
  it('says so when the stream is lost and waits for a fresh snapshot', () => {
    const live = run(start(), { type: 'stream_lost' });
    expect(live.connection).toBe('reconnecting');
    expect(live.needsSnapshot).toBe(true);
  });

  it('is live again, and caught up, with the snapshot of the new connection', () => {
    const live = run(
      start(),
      { type: 'stream_lost' },
      { type: 'snapshot', state: v19(), receivedAt: T0 },
    );
    expect(live.connection).toBe('live');
    expect(live.needsSnapshot).toBe(false);
    expect(live.auction.version).toBe(19);
  });

  it('accepts the snapshot of a reconnection even when nothing changed meanwhile', () => {
    const live = run(
      start(),
      { type: 'stream_lost' },
      { type: 'snapshot', state: lot024State(), receivedAt: T0 },
    );
    expect(live.connection).toBe('live');
    expect(live.needsSnapshot).toBe(false);
    expect(live.auction.version).toBe(17);
  });

  it('does not trust replayed updates alone to have caught up', () => {
    const live = run(
      start(),
      { type: 'stream_lost' },
      { type: 'update', state: v18(), receivedAt: T0 },
    );
    expect(live.connection).toBe('live');
    expect(live.needsSnapshot).toBe(true);
  });

  it('asks for a fresh snapshot when the tab is resumed, without calling the pause silence', () => {
    const quiet = run(start(), { type: 'tick', now: T0 });
    const resumed = run(quiet, { type: 'resumed', now: T0 + 3_600_000 });
    expect(resumed.needsSnapshot).toBe(true);
    expect(liveReducer(resumed, { type: 'tick', now: T0 + 3_601_000 }).connection).toBe('live');
  });
});

describe('connection status', () => {
  const streamLimit = staleAfterMs('stream', DEFAULT_TIMINGS);
  const pollLimit = staleAfterMs('polling', DEFAULT_TIMINGS);

  it('allows two missed heartbeats on the stream and three missed polls', () => {
    expect(streamLimit).toBeGreaterThan(DEFAULT_TIMINGS.heartbeatIntervalMs * 2);
    expect(streamLimit).toBeLessThan(DEFAULT_TIMINGS.heartbeatIntervalMs * 3);
    expect(pollLimit).toBeGreaterThan(DEFAULT_TIMINGS.pollIntervalMs * 3);
  });

  it('stays live while heartbeats arrive', () => {
    let live = run(start(), { type: 'tick', now: T0 });
    for (let second = 15; second <= 120; second += 15) {
      live = run(
        live,
        {
          type: 'heartbeat',
          serverTime: new Date(T0 + second * 1000).toISOString(),
          receivedAt: T0 + second * 1000,
        },
        { type: 'tick', now: T0 + second * 1000 + 900 },
      );
    }
    expect(live.connection).toBe('live');
  });

  it('becomes stale when no heartbeat arrives within the expected interval', () => {
    const live = run(start(), { type: 'tick', now: T0 });
    expect(liveReducer(live, { type: 'tick', now: T0 + streamLimit }).connection).toBe('live');
    expect(liveReducer(live, { type: 'tick', now: T0 + streamLimit + 1 }).connection).toBe('stale');
  });

  it('measures silence from the last message of any kind', () => {
    const live = run(
      start(),
      { type: 'tick', now: T0 },
      { type: 'update', state: v18(), receivedAt: T0 + 30_000 },
    );
    expect(liveReducer(live, { type: 'tick', now: T0 + 30_000 + streamLimit }).connection).toBe(
      'live',
    );
  });

  it('is polling, in words, once the stream is given up and a poll has answered', () => {
    const waiting = run(
      start(),
      { type: 'stream_lost' },
      { type: 'transport', transport: 'polling' },
    );
    // Nothing has answered yet: it would be dishonest to claim fresh figures.
    expect(waiting.connection).toBe('reconnecting');
    const polled = liveReducer(waiting, { type: 'polled', state: v18(), receivedAt: T0 });
    expect(polled.connection).toBe('polling');
    expect(polled.auction.version).toBe(18);
    expect(polled.needsSnapshot).toBe(false);
  });

  it('becomes stale when polls stop answering, and recovers when one does', () => {
    const polling = run(
      start(),
      { type: 'transport', transport: 'polling' },
      { type: 'polled', state: lot024State(), receivedAt: T0 },
    );
    const stale = liveReducer(polling, { type: 'tick', now: T0 + pollLimit + 1 });
    expect(stale.connection).toBe('stale');
    const back = liveReducer(stale, {
      type: 'polled',
      state: v18(),
      receivedAt: T0 + pollLimit + 2_000,
    });
    expect(back.connection).toBe('polling');
  });

  it('stays stale, not reconnecting, when a silent stream finally reports its failure', () => {
    const stale = run(start(), { type: 'tick', now: T0 }, { type: 'tick', now: T0 + 60_000 });
    expect(liveReducer(stale, { type: 'stream_lost' }).connection).toBe('stale');
  });

  it('keeps polling when a background attempt to return to the stream fails', () => {
    const polling = run(
      start(),
      { type: 'transport', transport: 'polling' },
      { type: 'polled', state: lot024State(), receivedAt: T0 },
    );
    expect(liveReducer(polling, { type: 'stream_lost' })).toBe(polling);
  });

  it('returns to live as soon as the stream delivers again', () => {
    const live = run(
      start(),
      { type: 'transport', transport: 'polling' },
      { type: 'polled', state: lot024State(), receivedAt: T0 },
      { type: 'snapshot', state: v18(), receivedAt: T0 + 30_000 },
    );
    expect(live.connection).toBe('live');
    expect(live.transport).toBe('stream');
  });

  it('does not let a one-off fetch after a gap hide that the stream is reconnecting', () => {
    const live = run(
      start(),
      { type: 'stream_lost' },
      { type: 'polled', state: v18(), receivedAt: T0 },
    );
    expect(live.connection).toBe('reconnecting');
    expect(live.auction.version).toBe(18);
  });

  it('changes nothing on a tick while all is well', () => {
    const live = run(start(), { type: 'tick', now: T0 });
    expect(liveReducer(live, { type: 'tick', now: T0 + 1_000 })).toBe(live);
  });
});

describe('the clock', () => {
  // This device's clock is ten minutes fast.
  const DEVICE = T0 + 600_000;

  it('takes the server time from a snapshot, so a wrong device clock does not matter', () => {
    const live = run(start(), { type: 'snapshot', state: lot024State(), receivedAt: DEVICE });
    expect(live.clock?.offsetMs).toBe(-600_000);
    expect(serverTimeAt(live, DEVICE + 5_000)).toBe(T0 + 5_000);
    expect(remainingMs(live.auction, serverTimeAt(live, DEVICE))).toBe(ENDS - T0);
  });

  it.each(['resync', 'polled'] as const)('takes it from a %s', (type) => {
    const live = run(start(), { type, state: lot024State(), receivedAt: DEVICE });
    expect(live.clock?.offsetMs).toBe(-600_000);
  });

  it('takes it from a heartbeat', () => {
    const live = run(start(), {
      type: 'heartbeat',
      serverTime: '2026-12-23T11:00:15.000Z',
      receivedAt: DEVICE + 15_000,
    });
    expect(live.clock?.offsetMs).toBe(-600_000);
  });

  it('does not take it from an update, which may be a replay of an old moment', () => {
    const synced = run(start(), { type: 'snapshot', state: lot024State(), receivedAt: DEVICE });
    const replayed = liveReducer(synced, {
      type: 'update',
      state: v18({ server_time: '2026-12-23T09:00:00Z' }),
      receivedAt: DEVICE + 1_000,
    });
    expect(replayed.clock).toBe(synced.clock);
    expect(liveReducer(replayed, { type: 'observed', state: v19() }).clock).toBe(synced.clock);
  });

  it('ignores a heartbeat whose time cannot be read', () => {
    const synced = run(start(), { type: 'snapshot', state: lot024State(), receivedAt: DEVICE });
    const next = liveReducer(synced, { type: 'heartbeat', serverTime: 'soon', receivedAt: DEVICE });
    expect(next.clock).toBe(synced.clock);
  });

  it('assumes no offset until a message has carried the server time', () => {
    expect(serverTimeAt(start(), DEVICE)).toBe(DEVICE);
  });
});

describe('what may be shown', () => {
  it('counts down on the server clock and never below zero', () => {
    const auction = lot024State();
    expect(remainingMs(auction, ENDS - 90_000)).toBe(90_000);
    expect(remainingMs(auction, ENDS + 5_000)).toBe(0);
  });

  it('shows "Confirming result" from the deadline until the server reports a final state', () => {
    const auction = lot024State();
    expect(displayPhase(auction, ENDS - 1)).toBe('live');
    expect(displayPhase(auction, ENDS)).toBe('confirming');
    expect(displayPhase(auction, ENDS + 86_400_000)).toBe('confirming');
    expect(auctionOutcome(auction)).toBeNull();
  });

  it('never closes an auction by the clock, and never opens a closed one', () => {
    const closed = closedSold();
    expect(displayPhase(closed, ENDS - 3_600_000)).toBe('closed');
    const cancelled = lot024State({ status: 'cancelled', phase: 'cancelled', result: 'cancelled' });
    expect(displayPhase(cancelled, T0)).toBe('cancelled');
  });

  it('opens an upcoming auction when its start passes', () => {
    const upcoming = lot024State({ status: 'scheduled', phase: 'upcoming' });
    const starts = Date.parse(upcoming.starts_at);
    expect(displayPhase(upcoming, starts - 1)).toBe('upcoming');
    expect(displayPhase(upcoming, starts)).toBe('live');
  });

  it('keeps a phase the server reported even when the clock here is behind', () => {
    expect(displayPhase(lot024State({ phase: 'confirming' }), ENDS - 2_000)).toBe('confirming');
    expect(displayPhase(lot024State({ phase: 'live' }), 0)).toBe('live');
  });

  it('returns to live when a later deadline arrives while confirming', () => {
    const extended = v18({ ends_at: '2026-12-24T13:01:45Z', extended: true, extension_count: 1 });
    const live = run(start(), { type: 'update', state: extended, receivedAt: T0 });
    expect(displayPhase(live.auction, ENDS + 1_000)).toBe('live');
  });
});

describe('results', () => {
  const leadingAtZero = v18();

  it('has no result while the server has not reported one, whoever was leading at zero', () => {
    expect(displayPhase(leadingAtZero, ENDS + 10_000)).toBe('confirming');
    expect(auctionOutcome(leadingAtZero)).toBeNull();
    // Even a state that already names a result is not final until its phase is.
    expect(auctionOutcome(v18({ result: 'sold', final_amount: amount(8_475_000) }))).toBeNull();
  });

  it('reads a sale, its price and its winner from the closed state', () => {
    const live = run(start(), { type: 'update', state: closedSold(), receivedAt: T0 });
    expect(auctionOutcome(live.auction)).toEqual({
      result: 'sold',
      salePrice: amount(8_475_000),
      winnerAlias: 'Bidder 6',
    });
  });

  it('labels the highest bid of an unsold lot as an offer, never as a sale price', () => {
    const unsold = v18({
      status: 'closed',
      phase: 'closed',
      result: 'unsold_reserve_not_met',
      reserve_status: 'reserve_not_met',
      final_amount: amount(8_475_000),
    });
    const outcome = auctionOutcome(unsold);
    expect(outcome).toEqual({ result: 'unsold_reserve_not_met', finalOffer: amount(8_475_000) });
    expect(outcome).not.toHaveProperty('salePrice');
  });

  it('reports a lot without bids and a cancelled auction', () => {
    const noBids = lot024State({
      status: 'closed',
      phase: 'closed',
      result: 'unsold_no_bids',
      current_bid: null,
      bid_count: 0,
    });
    expect(auctionOutcome(noBids)).toEqual({ result: 'unsold_no_bids' });
    const cancelled = lot024State({
      status: 'cancelled',
      phase: 'cancelled',
      result: 'cancelled',
      final_amount: amount(8_450_000),
    });
    expect(auctionOutcome(cancelled)).toEqual({
      result: 'cancelled',
      finalOffer: amount(8_450_000),
    });
  });

  it('shows no sale when a closed state says sold without a price', () => {
    const broken = v18({ status: 'closed', phase: 'closed', result: 'sold', final_amount: null });
    expect(auctionOutcome(broken)).toBeNull();
  });
});

describe('extensions', () => {
  const extended = () =>
    v18({
      ends_at: '2026-12-24T13:01:45Z',
      extended: true,
      extension_count: 1,
      last_bid: {
        seq: 15,
        alias: 'Bidder 6',
        amount: amount(8_475_000),
        accepted_at: '2026-12-24T12:59:45Z',
        extended: true,
      },
    });

  /** What the announcer says over a sequence of actions, for someone who has not bid. */
  function announced(live: AuctionLiveState, actions: LiveAction[]): string[] {
    const view = (state: AuctionLiveState): AnnouncedView => ({
      phase: 'live',
      auction: state.auction,
      extension: state.extension,
      standing: { known: true, alias: null, leading: false, outbid: false },
    });
    const messages: string[] = [];
    let current = live;
    for (const action of actions) {
      const next = liveReducer(current, action);
      messages.push(...liveAnnouncements(view(current), view(next)));
      current = next;
    }
    return messages;
  }

  it('records the move of the deadline when a state arrives with a later one', () => {
    const live = run(start(), { type: 'update', state: extended(), receivedAt: T0 });
    expect(live.auction.ends_at).toBe('2026-12-24T13:01:45Z');
    expect(live.extension).toEqual({
      count: 1,
      previousEndsAt: '2026-12-24T13:00:00Z',
      endsAt: '2026-12-24T13:01:45Z',
    });
  });

  it('does not record one for a bid that leaves the deadline alone', () => {
    expect(run(start(), { type: 'update', state: v18(), receivedAt: T0 }).extension).toBeNull();
  });

  it('announces "Auction extended" once per extension, however often it is delivered', () => {
    const second = v19({
      version: 19,
      ends_at: '2026-12-24T13:03:30Z',
      extended: true,
      extension_count: 2,
    });
    const messages = announced(start(), [
      { type: 'update', state: extended(), receivedAt: T0 },
      // The same version again: from the stream, a poll, a resync and a bid response.
      { type: 'update', state: extended(), receivedAt: T0 + 10 },
      { type: 'polled', state: extended(), receivedAt: T0 + 20 },
      { type: 'resync', state: extended(), receivedAt: T0 + 30 },
      { type: 'observed', state: extended() },
      { type: 'heartbeat', serverTime: '2026-12-24T13:00:15Z', receivedAt: T0 + 40 },
      { type: 'tick', now: T0 + 1_000 },
      // A second extension is a second announcement.
      { type: 'update', state: second, receivedAt: T0 + 2_000 },
      { type: 'tick', now: T0 + 3_000 },
    ]);
    expect(messages).toEqual([
      'Auction extended. It now closes at 18:01:45 PKT.',
      'Auction extended. It now closes at 18:03:30 PKT.',
    ]);
  });

  it('keeps the newest deadline when an extension is skipped over', () => {
    const live = run(start(), {
      type: 'snapshot',
      state: v19({ ends_at: '2026-12-24T13:03:30Z', extended: true, extension_count: 2 }),
      receivedAt: T0,
    });
    expect(live.extension?.endsAt).toBe('2026-12-24T13:03:30Z');
    expect(live.extension?.count).toBe(2);
  });
});

describe('readStreamState', () => {
  const id = lot024State().auction_id;

  it('reads the state of an event of this auction', () => {
    expect(readStreamState({ type: 'bid_accepted', state: v18() }, id)?.version).toBe(18);
    expect(readStreamState({ state: lot024State() }, id)?.version).toBe(17);
  });

  it.each([
    ['nothing', null],
    ['text', 'state'],
    ['an event without a state', { type: 'closed' }],
    ['a state of another auction', { state: v18({ auction_id: 'other' }) }],
    ['a state without a version', { state: { ...lot024State(), version: 'seventeen' } }],
  ])('returns null for %s', (_, data) => {
    expect(readStreamState(data, id)).toBeNull();
  });
});
