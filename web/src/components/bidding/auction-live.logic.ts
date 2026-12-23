/*
 * The live state of one auction as the browser holds it, as a pure reducer.
 *
 * The server decides everything: prices, deadlines, extensions and results arrive as
 * complete public states, each with a version. This module only keeps the newest one,
 * tracks how fresh the connection is, and derives what may be shown. It never works
 * out a winner, a price or a closing time of its own, and the clock it uses is the
 * server's, taken from the messages that carry it.
 *
 * Inputs are the page's initial snapshot, the events of
 * GET /v1/auctions/{auction_id}/events, polled GET /v1/auctions/{auction_id}/state
 * responses, states carried by bid responses, and connection changes reported by the
 * hook around this reducer (use-auction-live.ts).
 */
import type { Schema } from '@/lib/api/types';

export type AuctionState = Schema<'AuctionState'>;
export type AuctionPhase = Schema<'AuctionPhase'>;
export type AuctionResult = Schema<'AuctionResult'>;
export type PublicBid = Schema<'PublicBid'>;
type Money = Schema<'Money'>;

/**
 * How current the held state is, in the words the interface uses for it.
 * `live`: the event stream is delivering. `reconnecting`: the stream dropped and is
 * being reopened. `polling`: the stream is unavailable and the state is fetched every
 * few seconds instead. `stale`: nothing has been heard for longer than expected, so
 * what is shown may be out of date.
 */
export type ConnectionStatus = 'live' | 'reconnecting' | 'polling' | 'stale';

/** The mechanism currently in use. Chosen by the hook, recorded here. */
export type Transport = 'stream' | 'polling';

export interface LiveTimings {
  /** The server sends a heartbeat this often on the event stream. */
  heartbeatIntervalMs: number;
  /** How often the state is fetched while polling, and while a result is awaited. */
  pollIntervalMs: number;
  /** Pauses before each attempt to reopen a failed stream. When they run out, polling takes over. */
  reconnectDelaysMs: readonly number[];
  /** While polling, how often the stream is tried again. */
  streamRetryMs: number;
}

export const DEFAULT_TIMINGS: LiveTimings = {
  heartbeatIntervalMs: 15_000,
  pollIntervalMs: 3_000,
  reconnectDelaysMs: [1_000, 2_000, 4_000],
  streamRetryMs: 30_000,
};

/**
 * How long silence may last before the state is called stale: two missed heartbeats
 * on the stream, three missed polls otherwise, each with a little slack for latency.
 */
export function staleAfterMs(transport: Transport, timings: LiveTimings): number {
  return transport === 'stream'
    ? timings.heartbeatIntervalMs * 2 + Math.min(5_000, timings.heartbeatIntervalMs / 3)
    : timings.pollIntervalMs * 3 + Math.min(3_000, timings.pollIntervalMs);
}

/** The most recent move of the deadline seen by this page. */
export interface ExtensionNotice {
  /** `extension_count` of the state that moved the deadline; identifies the extension. */
  count: number;
  previousEndsAt: string;
  endsAt: string;
}

export interface ServerClock {
  /** Server clock minus this device's clock, in milliseconds. Display-only. */
  offsetMs: number;
  /** The server time the offset was taken from, and when it was received here. */
  serverTimeMs: number;
  receivedAt: number;
}

export interface AuctionLiveState {
  /** The newest public state held. Replaced only by a state with a higher version. */
  auction: AuctionState;
  connection: ConnectionStatus;
  transport: Transport;
  /**
   * True when the held state may have skipped something: a version gap was seen, the
   * stream was lost, or the page was resumed. Cleared by the next fresh snapshot.
   */
  needsSnapshot: boolean;
  /** This device's clock at the last message or poll response. Null before the first tick. */
  lastContactAt: number | null;
  /** Null until a message that carries the current server time has arrived. */
  clock: ServerClock | null;
  /** Set when an applied state moved the deadline; a new object for each extension. */
  extension: ExtensionNotice | null;
  timings: LiveTimings;
}

export type LiveAction =
  /** `snapshot` and `resync` stream events: the current state, with the current server time. */
  | { type: 'snapshot' | 'resync'; state: AuctionState; receivedAt: number }
  /** An `update` stream event: one committed change. It may be a replay of an old one. */
  | { type: 'update'; state: AuctionState; receivedAt: number }
  | { type: 'heartbeat'; serverTime: string; receivedAt: number }
  /** A GET /state response. */
  | { type: 'polled'; state: AuctionState; receivedAt: number }
  /** A state carried by a bid response or rejection. A replayed outcome can be old. */
  | { type: 'observed'; state: AuctionState }
  /** The event stream failed or closed without being asked to. */
  | { type: 'stream_lost' }
  /** The hook changed mechanism: gave up on the stream for now, or went back to it. */
  | { type: 'transport'; transport: Transport }
  /** The tab became visible again after a pause: whatever is held may be old. */
  | { type: 'resumed'; now: number }
  /** A regular look at the clock, to notice silence. Never changes the auction. */
  | { type: 'tick'; now: number };

export function initLiveState(
  auction: AuctionState,
  timings: Partial<LiveTimings> = {},
): AuctionLiveState {
  return {
    auction,
    // The page was rendered from this state a moment ago; nothing is wrong until a
    // connection attempt fails or the stream falls silent.
    connection: 'live',
    transport: 'stream',
    needsSnapshot: false,
    lastContactAt: null,
    clock: null,
    extension: null,
    timings: { ...DEFAULT_TIMINGS, ...timings },
  };
}

/** `closed` and `cancelled` are final: the server sends nothing after them. */
export function isTerminal(auction: AuctionState): boolean {
  return auction.phase === 'closed' || auction.phase === 'cancelled';
}

function clockFrom(serverTime: string, receivedAt: number): ServerClock | null {
  const serverTimeMs = Date.parse(serverTime);
  if (Number.isNaN(serverTimeMs)) return null;
  return { offsetMs: serverTimeMs - receivedAt, serverTimeMs, receivedAt };
}

/**
 * Replaces the held state when, and only when, the incoming one is newer. Returns the
 * same object otherwise, so a duplicate or an out-of-order message changes nothing.
 */
function applyState(live: AuctionLiveState, incoming: AuctionState): AuctionLiveState {
  const held = live.auction;
  if (incoming.auction_id !== held.auction_id) return live;
  if (incoming.version <= held.version) return live;

  const movedLater = Date.parse(incoming.ends_at) > Date.parse(held.ends_at);
  return {
    ...live,
    auction: incoming,
    extension: movedLater
      ? { count: incoming.extension_count, previousEndsAt: held.ends_at, endsAt: incoming.ends_at }
      : live.extension,
  };
}

/** A message or response arrived: the connection is as good as its mechanism. */
function contact(
  live: AuctionLiveState,
  via: Transport,
  receivedAt: number,
): Pick<AuctionLiveState, 'connection' | 'transport' | 'lastContactAt'> {
  if (via === 'stream') {
    return { connection: 'live', transport: 'stream', lastContactAt: receivedAt };
  }
  // A poll answered. While the stream is the mechanism this is a one-off fetch (after
  // a gap) and says nothing about the stream, unless everything had gone quiet.
  const connection: ConnectionStatus =
    live.transport === 'polling' || live.connection === 'stale' ? 'polling' : live.connection;
  return { connection, transport: live.transport, lastContactAt: receivedAt };
}

export function liveReducer(live: AuctionLiveState, action: LiveAction): AuctionLiveState {
  switch (action.type) {
    case 'snapshot':
    case 'resync': {
      const next = applyState(live, action.state);
      return {
        ...next,
        ...contact(live, 'stream', action.receivedAt),
        // This is the fresh snapshot a gap or a reconnection was waiting for, whether
        // or not its version turned out to be newer.
        needsSnapshot: false,
        clock: clockFrom(action.state.server_time, action.receivedAt) ?? live.clock,
      };
    }

    case 'update': {
      const next = applyState(live, action.state);
      // Versions increase by exactly one per committed change. A jump means events
      // were missed: keep the newer state and ask for a fresh snapshot.
      const gap = action.state.version > live.auction.version + 1;
      return {
        ...next,
        ...contact(live, 'stream', action.receivedAt),
        needsSnapshot: live.needsSnapshot || gap,
        // No clock: a replayed update carries the server time of when it was committed.
      };
    }

    case 'heartbeat':
      return {
        ...live,
        ...contact(live, 'stream', action.receivedAt),
        clock: clockFrom(action.serverTime, action.receivedAt) ?? live.clock,
      };

    case 'polled': {
      const next = applyState(live, action.state);
      return {
        ...next,
        ...contact(live, 'polling', action.receivedAt),
        needsSnapshot: false,
        clock: clockFrom(action.state.server_time, action.receivedAt) ?? live.clock,
      };
    }

    case 'observed': {
      const next = applyState(live, action.state);
      if (next === live) return live;
      const gap = action.state.version > live.auction.version + 1;
      return gap ? { ...next, needsSnapshot: true } : next;
    }

    case 'stream_lost':
      if (isTerminal(live.auction)) return live;
      // While polling, this is a failed attempt to return to the stream. Polling carries on.
      if (live.transport === 'polling') return live;
      return {
        ...live,
        // Already known to be out of date: losing the connection does not improve that.
        connection: live.connection === 'stale' ? 'stale' : 'reconnecting',
        needsSnapshot: true,
      };

    case 'transport':
      return live.transport === action.transport ? live : { ...live, transport: action.transport };

    case 'resumed':
      if (isTerminal(live.auction)) return live;
      // Silence while the tab was hidden was deliberate; start counting from now.
      return { ...live, needsSnapshot: true, lastContactAt: action.now };

    case 'tick': {
      if (isTerminal(live.auction)) return live;
      if (live.lastContactAt === null) return { ...live, lastContactAt: action.now };
      if (live.connection === 'stale') return live;
      const silence = action.now - live.lastContactAt;
      return silence > staleAfterMs(live.transport, live.timings)
        ? { ...live, connection: 'stale' }
        : live;
    }
  }
}

/**
 * Reads the `state` of a stream event's data. Returns null for anything that is not a
 * state of this auction, so that a malformed message is ignored rather than shown.
 */
export function readStreamState(data: unknown, auctionId: string): AuctionState | null {
  if (typeof data !== 'object' || data === null) return null;
  const state = (data as { state?: unknown }).state;
  if (typeof state !== 'object' || state === null) return null;
  const candidate = state as Partial<AuctionState>;
  if (candidate.auction_id !== auctionId) return null;
  if (typeof candidate.version !== 'number' || !Number.isInteger(candidate.version)) return null;
  if (typeof candidate.ends_at !== 'string' || typeof candidate.phase !== 'string') return null;
  return state as AuctionState;
}

/** The server's clock as far as this page knows it, for a reading of the device clock. */
export function serverTimeAt(live: AuctionLiveState, deviceNow: number): number {
  return deviceNow + (live.clock?.offsetMs ?? 0);
}

/**
 * The phase to show at `serverNow` (milliseconds on the server's clock).
 *
 * No event marks the moment a deadline passes, so between events the phase advances
 * from `upcoming` to `live` and from `live` to `confirming` by the clock. It never
 * advances to `closed`: that, like `cancelled`, is only ever reported by the server.
 */
export function displayPhase(auction: AuctionState, serverNow: number): AuctionPhase {
  if (isTerminal(auction)) return auction.phase;
  if (auction.phase === 'confirming' || serverNow >= Date.parse(auction.ends_at)) {
    return 'confirming';
  }
  if (auction.phase === 'live' || serverNow >= Date.parse(auction.starts_at)) return 'live';
  return 'upcoming';
}

/** Milliseconds until the deadline on the server's clock, never negative. For display only. */
export function remainingMs(auction: AuctionState, serverNow: number): number {
  return Math.max(0, Date.parse(auction.ends_at) - serverNow);
}

export type AuctionOutcome =
  | { result: 'sold'; salePrice: Money; winnerAlias: string | null }
  /** `finalOffer` is the highest bid received. It is an offer, never a sale price. */
  | { result: 'unsold_reserve_not_met'; finalOffer: Money | null }
  | { result: 'unsold_no_bids' }
  | { result: 'cancelled'; finalOffer: Money | null };

/**
 * The result of the auction, or null while there is none. It is read from a terminal
 * server state and from nowhere else: not from the countdown reaching zero, not from
 * who was leading when it did.
 */
export function auctionOutcome(auction: AuctionState): AuctionOutcome | null {
  if (!isTerminal(auction)) return null;
  if (auction.phase === 'cancelled' || auction.result === 'cancelled') {
    return { result: 'cancelled', finalOffer: auction.final_amount };
  }
  switch (auction.result) {
    case 'sold':
      // A sale without a price would be a contract violation; show no outcome rather
      // than invent one.
      return auction.final_amount
        ? { result: 'sold', salePrice: auction.final_amount, winnerAlias: auction.leader_alias }
        : null;
    case 'unsold_reserve_not_met':
      return { result: 'unsold_reserve_not_met', finalOffer: auction.final_amount };
    case 'unsold_no_bids':
      return { result: 'unsold_no_bids' };
    default:
      return null;
  }
}
