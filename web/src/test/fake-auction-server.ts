/*
 * A simulated auction server that lives in memory, for component tests and for the
 * preview at /dev/bidding. It is not part of the application: nothing under
 * src/components imports it.
 *
 * It answers the same requests as the real API, in the contract's own shapes and
 * status codes: the state, the bid history, the caller's standing, cost estimates, bid
 * quotes, bid placement with idempotency keys, stored bid outcomes and the event
 * stream. Its rules follow docs/ARCHITECTURE.md section 5 closely enough to exercise
 * every path of the client: direct ascending bids, the extension window, stale and
 * expired quotes, replayed commands, and a close that is committed a moment after the
 * deadline. Faults (a lost response, a request that never arrives, a refused stream)
 * are switched on by the test or by the person driving the preview.
 */
import { bidding, feeSchedules, market } from '@/config/market';
import { compareAmounts, fromMinorUnits, toMinorUnits } from '@/lib/amount';
import type { Schema } from '@/lib/api/types';
import { formatBasisPoints, formatMoney } from '@/lib/format';

type AuctionState = Schema<'AuctionState'>;
type PublicBid = Schema<'PublicBid'>;
type Money = Schema<'Money'>;
type BidBlocker = Schema<'BidBlocker'>;
type BidQuote = Schema<'BidQuote'>;
type PlaceBidResult = Schema<'PlaceBidResult'>;
type BidRejection = Schema<'BidRejection'>;
type BidRejectionCode = Schema<'BidRejectionCode'>;
type BuyerCostBreakdown = Schema<'BuyerCostBreakdown'>;
type MyAuctionStatus = Schema<'MyAuctionStatus'>;
type LotRef = Schema<'LotRef'>;
type TermsDocumentRef = Schema<'TermsDocumentRef'>;

const API_PREFIX = '/api/v1';
const CSRF_TOKEN = 'simulated-csrf-token';
const WORKER_INTERVAL_MS = 250;

/** The account the simulated requests come from. */
export interface SimulatedViewer {
  /** Without a session the standing endpoint answers 401, as for any visitor. */
  signedIn: boolean;
  blockers: BidBlocker[];
  termsAccepted: boolean;
  bidLimit: Money | null;
  /** Whether the account proved who it is recently enough for a high bid. */
  verified: boolean;
  /** The alias the account already has in this auction, when it has bid before. */
  alias: string | null;
}

/** The password of the simulated account. */
export const SIMULATED_PASSWORD = 'correct horse battery';

export type StreamMode =
  /** Snapshot, updates and heartbeats, as the contract describes. */
  | 'open'
  /** Every connection attempt fails. */
  | 'refused'
  /** Connects and sends a snapshot, then nothing: no updates and no heartbeats. */
  | 'silent';

export interface SimulatedAuction {
  lot: LotRef;
  state: AuctionState;
  /** Every accepted bid, oldest first. `seq` must run from 1 without gaps. */
  bids: PublicBid[];
  /** The confidential reserve in major units. Used to work out `reserve_status`; never sent. */
  reserve: string | null;
  terms: TermsDocumentRef;
  viewer: SimulatedViewer;
  stream?: StreamMode;
  /**
   * How long after the deadline the close is committed. Null leaves the auction
   * unconfirmed for ever, which holds "Confirming result" on screen.
   */
  closeDelayMs?: number | null;
  /** When true the state endpoint fails too, so that nothing can refresh the page. */
  stateUnavailable?: boolean;
}

export type BidFault =
  /** The bid is decided and stored, but the answer never reaches the browser. */
  | 'lose_response'
  /** The request never reaches the server. Nothing is decided. */
  | 'drop_request'
  /** The bid is decided and stored; then the connection goes, and stays gone. */
  | 'lose_connection'
  /** The server answers 429 before deciding anything. */
  | 'rate_limit';

export interface ServerLogEntry {
  id: number;
  /** Server time of the entry. */
  at: number;
  text: string;
}

interface StoredQuote {
  quote: BidQuote;
  consumed: boolean;
}

interface StoredCommand {
  requestHash: string;
  status: number;
  body: PlaceBidResult | BidRejection;
  decidedAt: number;
  auctionVersion: number;
  amount: Money;
  quoteId: string;
}

interface Connection {
  source: FakeEventSource;
  auctionId: string;
  silent: boolean;
}

interface AuctionRecord {
  lot: LotRef;
  state: AuctionState;
  bids: PublicBid[];
  reserveMinor: bigint | null;
  terms: TermsDocumentRef;
  viewer: SimulatedViewer;
  stream: StreamMode;
  closeDelayMs: number | null;
  stateUnavailable: boolean;
  nextAlias: number;
  quotes: Map<string, StoredQuote>;
  commands: Map<string, StoredCommand>;
  rivalBeforeNextBid: boolean;
  rivalAfterQuoteMs: number | null;
  nextBidFault: BidFault | null;
}

type Listener = (event: MessageEvent<string>) => void;

/** The part of the browser's EventSource that the client uses, fed by the simulated server. */
export class FakeEventSource {
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSED = 2;

  readonly CONNECTING = 0;
  readonly OPEN = 1;
  readonly CLOSED = 2;
  readonly withCredentials = false;
  readyState: number = FakeEventSource.CONNECTING;

  private readonly listeners = new Map<string, Set<Listener>>();

  constructor(
    readonly url: string,
    private readonly onClose: (source: FakeEventSource) => void,
  ) {}

  addEventListener(type: string, listener: Listener): void {
    let listeners = this.listeners.get(type);
    if (!listeners) {
      listeners = new Set();
      this.listeners.set(type, listeners);
    }
    listeners.add(listener);
  }

  removeEventListener(type: string, listener: Listener): void {
    this.listeners.get(type)?.delete(listener);
  }

  close(): void {
    if (this.readyState === FakeEventSource.CLOSED) return;
    this.readyState = FakeEventSource.CLOSED;
    this.onClose(this);
  }

  /** Delivers one server-sent event to the listeners for its name. */
  emit(type: string, data?: unknown, lastEventId = ''): void {
    const event = {
      type,
      data: data === undefined ? '' : JSON.stringify(data),
      lastEventId,
    } as MessageEvent<string>;
    for (const listener of this.listeners.get(type) ?? []) listener(event);
  }
}

const money = (minor: bigint, currency: string = market.currency): Money => ({
  amount: fromMinorUnits(minor),
  currency,
});

const iso = (milliseconds: number) => new Date(milliseconds).toISOString();

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'content-type': 'application/json', 'cache-control': 'no-store' },
  });
}

const PROBLEM_TITLES: Record<number, string> = {
  400: 'The request was not understood',
  401: 'Sign in to continue',
  403: 'Not allowed',
  404: 'Not found',
  409: 'Conflict with the current state',
  422: 'The request could not be carried out',
  429: 'Too many requests',
};

function problem(
  status: number,
  code: string,
  detail: string,
  extensions: Record<string, unknown> = {},
  headers: Record<string, string> = {},
): Response {
  return new Response(
    JSON.stringify({
      type: `https://simulation.invalid/problems/${code}`,
      title: PROBLEM_TITLES[status] ?? 'Request failed',
      status,
      code,
      detail,
      request_id: 'SIMULATED',
      ...extensions,
    }),
    { status, headers: { 'content-type': 'application/problem+json', ...headers } },
  );
}

/** What a browser's fetch rejects with when the network fails. */
const networkFailure = () => new TypeError('Failed to fetch');

/**
 * The one fee calculation of the simulation: estimates and quotes both come from here,
 * as they come from one calculator in the real API.
 */
export function priceBid(amount: string | bigint): BuyerCostBreakdown {
  const amountMinor = typeof amount === 'bigint' ? amount : toMinorUnits(amount);
  const schedule = feeSchedules[0];
  if (!schedule) throw new Error('The market has no fee schedule');
  const unit = 10n ** BigInt(market.currency_minor_digits);
  // Half-up to a whole currency unit, as the sample schedule rounds.
  const raw = amountMinor * BigInt(schedule.buyer_fee.rate_bps);
  const feeMinor = ((raw + 5_000n * unit) / (10_000n * unit)) * unit;
  return {
    amount: money(amountMinor),
    buyer_fee: money(feeMinor),
    taxes: money(0n),
    total: money(amountMinor + feeMinor),
    lines: [
      {
        code: 'hammer',
        label: 'Winning bid',
        direction: 'add',
        amount: money(amountMinor),
        detail: null,
      },
      {
        code: 'buyer_fee',
        label: 'Buyer fee',
        direction: 'add',
        amount: money(feeMinor),
        detail: `${formatBasisPoints(schedule.buyer_fee.rate_bps)} of the winning bid`,
      },
    ],
    excluded_costs: [...schedule.excluded_costs],
    fee_schedule: {
      code: schedule.code,
      version: schedule.version,
      label: schedule.label,
      is_sample: schedule.is_sample,
    },
  };
}

/** What GET /v1/auctions/{auction_id}/me answers for the simulated viewer; null without a session. */
export function standingFor(
  auction: Pick<SimulatedAuction, 'state' | 'bids' | 'terms' | 'viewer'>,
  now: number,
): MyAuctionStatus | null {
  const { viewer, state } = auction;
  if (!viewer.signedIn) return null;
  const mine = auction.bids.filter((bid) => bid.alias === viewer.alias);
  const leading = viewer.alias !== null && state.leader_alias === viewer.alias;
  return {
    auction_id: state.auction_id,
    can_bid: viewer.blockers.length === 0,
    blockers: viewer.blockers,
    my_alias: viewer.alias,
    is_leading: leading,
    is_outbid: viewer.alias !== null && !leading,
    my_highest_bid: mine.at(-1)?.amount ?? null,
    my_bid_count: mine.length,
    watching: false,
    terms: {
      kind: auction.terms.kind,
      version: auction.terms.version,
      accepted: viewer.termsAccepted,
      accepted_at: viewer.termsAccepted ? iso(now) : null,
    },
    bid_limit: viewer.bidLimit,
  };
}

let nextId = 1;

/** A UUID-shaped identifier. The simulation needs uniqueness, not secrecy. */
function simulatedId(): string {
  const counter = (nextId++).toString(16).padStart(12, '0');
  return `51b0c0de-0000-4000-8000-${counter}`;
}

export interface FakeAuctionServerOptions {
  heartbeatIntervalMs?: number;
  /** Added to every answer, so that waiting states can be seen. */
  latencyMs?: number;
  /** How long a quote stays valid. Defaults to the market's rule. */
  quoteTtlSeconds?: number;
}

export class FakeAuctionServer {
  /** How many times a browser has tried to open an event stream. */
  streamAttempts = 0;

  /** Every request received, for assertions: "POST /api/v1/auctions/…/bids". */
  readonly requests: { method: string; path: string; idempotencyKey: string | null }[] = [];

  private offline = false;
  private latencyMs: number;

  private readonly auctions = new Map<string, AuctionRecord>();
  private readonly connections = new Set<Connection>();
  private readonly heartbeatIntervalMs: number;
  private readonly quoteTtlSeconds: number;
  private clockSkewMs = 0;
  private worker: ReturnType<typeof setInterval> | undefined;
  private heartbeat: ReturnType<typeof setInterval> | undefined;
  private readonly timers = new Set<ReturnType<typeof setTimeout>>();
  private logEntries: readonly ServerLogEntry[] = [];
  private readonly logListeners = new Set<() => void>();
  private running = false;

  constructor(options: FakeAuctionServerOptions = {}) {
    this.heartbeatIntervalMs = options.heartbeatIntervalMs ?? 15_000;
    this.latencyMs = options.latencyMs ?? 0;
    this.quoteTtlSeconds = options.quoteTtlSeconds ?? bidding.quote_ttl_seconds;
  }

  /* --- Set-up and controls ---------------------------------------------------------- */

  /** The simulated server's clock. It can be moved; the browser's cannot. */
  now(): number {
    return Date.now() + this.clockSkewMs;
  }

  /** Moves the server's clock and tells every open stream the new time. */
  setNow(milliseconds: number): void {
    this.clockSkewMs = milliseconds - Date.now();
    this.note(`Server clock moved to ${iso(this.now())}`);
    this.runWorkers();
    this.sendHeartbeats();
  }

  add(auction: SimulatedAuction): void {
    this.auctions.set(auction.state.auction_id, {
      lot: auction.lot,
      state: { ...auction.state },
      bids: [...auction.bids],
      reserveMinor: auction.reserve === null ? null : toMinorUnits(auction.reserve),
      terms: auction.terms,
      viewer: { ...auction.viewer, blockers: [...auction.viewer.blockers] },
      stream: auction.stream ?? 'open',
      closeDelayMs: auction.closeDelayMs === undefined ? 1_500 : auction.closeDelayMs,
      stateUnavailable: auction.stateUnavailable ?? false,
      nextAlias:
        Math.max(0, ...auction.bids.map((bid) => Number(bid.alias.replace('Bidder ', '')))) + 1,
      quotes: new Map(),
      commands: new Map(),
      rivalBeforeNextBid: false,
      rivalAfterQuoteMs: null,
      nextBidFault: null,
    });
  }

  /**
   * Starts the start-and-close workers. Until then the server only holds data, so
   * creating one while a page is rendered on the server leaves nothing running.
   */
  start(): void {
    if (this.running) return;
    this.running = true;
    this.worker = setInterval(() => this.runWorkers(), WORKER_INTERVAL_MS);
  }

  has(auctionId: string): boolean {
    return this.auctions.has(auctionId);
  }

  /** The public state as the API would return it now. */
  stateOf(auctionId: string): AuctionState {
    return this.publicState(this.record(auctionId));
  }

  bidsOf(auctionId: string): readonly PublicBid[] {
    return this.record(auctionId).bids;
  }

  /** Another bidder bids. Without an amount, the next minimum. Returns null when bidding is not open. */
  rivalBid(auctionId: string, amount?: string): PublicBid | null {
    const record = this.record(auctionId);
    if (this.publicState(record).phase !== 'live') return null;
    const bidAmount = amount ?? record.state.min_next_bid.amount;
    if (compareAmounts(bidAmount, record.state.min_next_bid.amount) < 0) return null;
    return this.accept(record, this.rivalAlias(record), toMinorUnits(bidAmount)).bid;
  }

  /** A rival's bid is accepted a moment before the viewer's next bid is decided. */
  armRivalBeforeNextBid(auctionId: string): void {
    this.record(auctionId).rivalBeforeNextBid = true;
    this.note('Armed: a rival will bid just before your next bid is decided');
  }

  /** A rival bids this long after the next quote is issued, while it is being reviewed. */
  armRivalDuringReview(auctionId: string, delayMs: number): void {
    this.record(auctionId).rivalAfterQuoteMs = delayMs;
    this.note('Armed: a rival will bid while you review your next quote');
  }

  /** The next bid request suffers this fault. */
  failNextBid(auctionId: string, fault: BidFault): void {
    this.record(auctionId).nextBidFault = fault;
    const words: Record<BidFault, string> = {
      lose_response: 'the answer to your next bid will be lost',
      drop_request: 'your next bid will never reach the server',
      lose_connection: 'the connection will be lost while your next bid is being answered',
      rate_limit: 'your next bid will be rate limited',
    };
    this.note(`Armed: ${words[fault]}`);
  }

  setStream(auctionId: string, mode: StreamMode): void {
    const record = this.record(auctionId);
    record.stream = mode;
    this.note(`Event stream: ${mode}`);
    if (mode === 'open') return;
    for (const connection of [...this.connections]) {
      if (connection.auctionId !== auctionId) continue;
      if (mode === 'refused') this.drop(connection);
      else connection.silent = true;
    }
  }

  /** How long every answer takes from now on. */
  setLatency(milliseconds: number): void {
    this.latencyMs = milliseconds;
    this.note(`Answers now take ${milliseconds} ms`);
  }

  /** Offline, requests fail as they do without a network and every stream is cut. */
  setOffline(offline: boolean): void {
    this.offline = offline;
    this.note(offline ? 'Server offline' : 'Server back online');
    if (offline) for (const connection of [...this.connections]) this.drop(connection);
  }

  setStateUnavailable(auctionId: string, unavailable: boolean): void {
    this.record(auctionId).stateUnavailable = unavailable;
  }

  setViewer(auctionId: string, viewer: Partial<SimulatedViewer>): void {
    Object.assign(this.record(auctionId).viewer, viewer);
  }

  /** What the simulated server did, newest last. */
  log(): readonly ServerLogEntry[] {
    return this.logEntries;
  }

  onLog(listener: () => void): () => void {
    this.logListeners.add(listener);
    return () => this.logListeners.delete(listener);
  }

  /** Open event streams of one auction. */
  streamCount(auctionId: string): number {
    return [...this.connections].filter((connection) => connection.auctionId === auctionId).length;
  }

  /** Requests of one kind, for assertions: `countOf('POST', '/bids')`. */
  countOf(method: string, pathEnding: string): number {
    return this.requests.filter(
      (request) => request.method === method && request.path.endsWith(pathEnding),
    ).length;
  }

  /** Stops every timer and ends every stream. `start()` brings the server back. */
  stop(): void {
    this.running = false;
    clearInterval(this.worker);
    clearInterval(this.heartbeat);
    this.worker = undefined;
    this.heartbeat = undefined;
    for (const timer of this.timers) clearTimeout(timer);
    this.timers.clear();
    for (const connection of [...this.connections]) connection.source.close();
    this.connections.clear();
  }

  /* --- The network ------------------------------------------------------------------ */

  /** True for the URLs this server answers; everything else belongs to the real network. */
  handles(url: string): boolean {
    const { pathname } = new URL(url, 'http://simulation.invalid');
    if (pathname === `${API_PREFIX}/session`) return true;
    if (pathname === `${API_PREFIX}/auth/reauth`) return true;
    if (pathname === `${API_PREFIX}/fees/buyer-estimate`) return true;
    if (pathname.startsWith(`${API_PREFIX}/me/bid-commands/`)) return true;
    const match = /^\/api\/v1\/auctions\/([^/]+)\//.exec(pathname);
    return match !== null && this.auctions.has(decodeURIComponent(match[1] ?? ''));
  }

  /** A stand-in for `fetch`, bound so that it can be passed around. */
  readonly fetch = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const request =
      input instanceof Request
        ? input
        : new Request(new URL(String(input), 'http://simulation.invalid'), init);
    const { pathname, searchParams } = new URL(request.url);
    this.requests.push({
      method: request.method,
      path: pathname,
      idempotencyKey: request.headers.get('Idempotency-Key'),
    });

    if (this.requests.length > 2_000) this.requests.splice(0, 1_000);

    // A request abandoned in transit is never seen by the server.
    if (this.latencyMs > 0) await this.sleep(this.latencyMs, request.signal);
    if (request.signal.aborted) throw new DOMException('The request was aborted', 'AbortError');
    if (this.offline) throw networkFailure();

    if (pathname === `${API_PREFIX}/session` && request.method === 'GET') {
      return json({ authenticated: false, user: null, csrf_token: CSRF_TOKEN });
    }
    if (request.method !== 'GET' && request.headers.get('X-CSRF-Token') !== CSRF_TOKEN) {
      return problem(403, 'csrf_invalid', 'The request did not carry a valid CSRF token.');
    }

    if (pathname === `${API_PREFIX}/auth/reauth` && request.method === 'POST') {
      if ((await this.body(request)).password !== SIMULATED_PASSWORD) {
        return problem(422, 'invalid_credentials', 'The password is not correct.');
      }
      for (const { viewer } of this.auctions.values()) viewer.verified = true;
      return json({
        fresh_until: iso(this.now() + bidding.high_bid.verified_within_seconds * 1000),
      });
    }
    if (pathname === `${API_PREFIX}/fees/buyer-estimate` && request.method === 'POST') {
      return this.estimate(await this.body(request));
    }
    const command = /^\/api\/v1\/me\/bid-commands\/([^/]+)$/.exec(pathname);
    if (command && request.method === 'GET') {
      return this.storedCommand(decodeURIComponent(command[1] ?? ''));
    }

    const match = /^\/api\/v1\/auctions\/([^/]+)\/([a-z-]+)$/.exec(pathname);
    const record = match ? this.auctions.get(decodeURIComponent(match[1] ?? '')) : undefined;
    if (!match || !record) return problem(404, 'not_found', 'No such auction.');

    switch (`${request.method} ${match[2]}`) {
      case 'GET state':
        if (record.stateUnavailable) throw networkFailure();
        return json(this.publicState(record));
      case 'GET bids':
        return this.bidPage(record, searchParams);
      case 'GET me':
        return this.standing(record);
      case 'POST bid-quotes':
        return this.createQuote(record, await this.body(request));
      case 'POST bids':
        return this.placeBid(record, request, await this.body(request));
      default:
        return problem(404, 'not_found', 'No such operation.');
    }
  };

  /** A stand-in for the `EventSource` constructor, connected to this server. */
  readonly EventSource = (() => {
    // The class closes over the server so that `new EventSource(url)` needs nothing else.
    const connect = (source: FakeEventSource) => this.connect(source);
    const disconnect = (source: FakeEventSource) => this.disconnect(source);
    return class SimulatedEventSource extends FakeEventSource {
      constructor(url: string | URL) {
        super(String(url), disconnect);
        connect(this);
      }
    };
  })();

  /* --- Requests ----------------------------------------------------------------------- */

  private record(auctionId: string): AuctionRecord {
    const record = this.auctions.get(auctionId);
    if (!record) throw new Error(`No simulated auction ${auctionId}`);
    return record;
  }

  private async body(request: Request): Promise<Record<string, unknown>> {
    const parsed: unknown = await request.json().catch(() => null);
    return typeof parsed === 'object' && parsed !== null ? (parsed as Record<string, unknown>) : {};
  }

  private sleep(milliseconds: number, signal?: AbortSignal): Promise<void> {
    return new Promise((resolve) => {
      const finish = () => {
        clearTimeout(timer);
        this.timers.delete(timer);
        signal?.removeEventListener('abort', finish);
        resolve();
      };
      const timer = setTimeout(finish, milliseconds);
      this.timers.add(timer);
      signal?.addEventListener('abort', finish);
    });
  }

  private later(milliseconds: number, task: () => void): void {
    const timer = setTimeout(() => {
      this.timers.delete(timer);
      if (this.running) task();
    }, milliseconds);
    this.timers.add(timer);
  }

  private note(text: string): void {
    const entry = { id: this.logEntries.length + 1, at: this.now(), text };
    this.logEntries = [...this.logEntries, entry].slice(-40);
    for (const listener of this.logListeners) listener();
  }

  private publicState(record: AuctionRecord): AuctionState {
    const now = this.now();
    const { state } = record;
    const phase: AuctionState['phase'] =
      state.status === 'closed'
        ? 'closed'
        : state.status === 'cancelled'
          ? 'cancelled'
          : now < Date.parse(state.starts_at)
            ? 'upcoming'
            : now >= Date.parse(state.ends_at)
              ? 'confirming'
              : 'live';
    return { ...state, phase, server_time: iso(now) };
  }

  private bidPage(record: AuctionRecord, query: URLSearchParams): Response {
    const page = Math.max(1, Number(query.get('page') ?? 1) || 1);
    const pageSize = Math.min(60, Math.max(1, Number(query.get('page_size') ?? 24) || 24));
    const newestFirst = [...record.bids].reverse();
    const total = newestFirst.length;
    return json({
      items: newestFirst.slice((page - 1) * pageSize, page * pageSize),
      page: { page, page_size: pageSize, total, total_pages: Math.ceil(total / pageSize) },
    });
  }

  private standing(record: AuctionRecord): Response {
    const body = standingFor(record, this.now());
    return body ? json(body) : problem(401, 'unauthenticated', 'Sign in to continue.');
  }

  private readAmount(value: unknown): bigint | null {
    if (typeof value !== 'string') return null;
    try {
      const minor = toMinorUnits(value);
      return minor > 0n ? minor : null;
    } catch {
      return null;
    }
  }

  private estimate(body: Record<string, unknown>): Response {
    const amountMinor = this.readAmount(body.amount);
    if (amountMinor === null) {
      return problem(400, 'validation_failed', 'Enter an amount greater than zero.');
    }
    if (typeof body.auction_id === 'string' && !this.auctions.has(body.auction_id)) {
      return problem(404, 'not_found', 'No such auction.');
    }
    return json(priceBid(amountMinor));
  }

  private rejection(
    record: AuctionRecord,
    status: number,
    code: BidRejectionCode,
    detail: string,
    extensions: Partial<Pick<BidRejection, 'min_next_bid' | 'blockers'>> = {},
  ): { status: number; body: BidRejection } {
    return {
      status,
      body: {
        type: `https://simulation.invalid/problems/${code}`,
        title: PROBLEM_TITLES[status] ?? 'Request failed',
        status,
        code,
        detail,
        request_id: 'SIMULATED',
        state: this.publicState(record),
        ...extensions,
      },
    };
  }

  /** The checks a quote and a bid share, in the order the engine applies them. */
  private refuse(
    record: AuctionRecord,
    amountMinor: bigint,
  ): { status: number; body: BidRejection } | null {
    const state = this.publicState(record);
    const { viewer } = record;
    if (state.phase === 'cancelled') {
      return this.rejection(record, 409, 'auction_cancelled', 'The auction was cancelled.');
    }
    if (state.phase === 'upcoming') {
      return this.rejection(record, 409, 'auction_not_started', 'Bidding has not opened.');
    }
    if (state.phase !== 'live') {
      return this.rejection(record, 409, 'auction_closed', 'The deadline has passed.');
    }
    if (viewer.blockers.length > 0) {
      return this.rejection(record, 403, 'not_eligible', 'This account may not bid on this lot.', {
        blockers: viewer.blockers,
      });
    }
    if (viewer.alias !== null && state.leader_alias === viewer.alias) {
      return this.rejection(record, 409, 'already_leading', 'You already hold the highest bid.');
    }
    if (viewer.bidLimit && amountMinor > toMinorUnits(viewer.bidLimit.amount)) {
      return this.rejection(
        record,
        403,
        'bid_limit_exceeded',
        `The amount is above your bid limit of ${formatMoney(viewer.bidLimit)}.`,
      );
    }
    const unit = toMinorUnits(state.bid_unit.amount);
    if (amountMinor % unit !== 0n) {
      return this.rejection(
        record,
        422,
        'invalid_amount',
        `Bids are whole multiples of ${formatMoney(state.bid_unit)}.`,
      );
    }
    if (amountMinor < toMinorUnits(state.min_next_bid.amount)) {
      return this.rejection(
        record,
        409,
        'bid_too_low',
        `The minimum bid is now ${formatMoney(state.min_next_bid)}.`,
        { min_next_bid: state.min_next_bid },
      );
    }
    return null;
  }

  private createQuote(record: AuctionRecord, body: Record<string, unknown>): Response {
    const amountMinor = this.readAmount(body.amount);
    if (!record.viewer.signedIn) return problem(401, 'unauthenticated', 'Sign in to continue.');
    if (amountMinor === null) return problem(400, 'validation_failed', 'Enter an amount.');

    const refused = this.refuse(record, amountMinor);
    if (refused) return this.send(refused);

    if (!record.viewer.termsAccepted) {
      const { terms } = record;
      if (body.accept_terms_version === undefined) {
        return problem(
          422,
          'terms_acceptance_required',
          `Bids on this lot are bound by ${terms.title} version ${terms.version}, which you have not accepted yet.`,
        );
      }
      if (body.accept_terms_version !== terms.version) {
        return problem(
          422,
          'terms_version_mismatch',
          `This auction was published with ${terms.title} version ${terms.version}.`,
        );
      }
      record.viewer.termsAccepted = true;
      this.note(`${terms.title} ${terms.version} accepted`);
    }

    if (amountMinor >= BigInt(bidding.high_bid.from_minor) && !record.viewer.verified) {
      return problem(403, 'reauth_required', 'For a bid of this size we check again it is you.');
    }

    const now = this.now();
    const quote: BidQuote = {
      ...priceBid(amountMinor),
      quote_id: simulatedId(),
      lot: record.lot,
      terms: record.terms,
      auction_version: record.state.version,
      min_required: record.state.min_next_bid,
      issued_at: iso(now),
      expires_at: iso(now + this.quoteTtlSeconds * 1000),
    };
    record.quotes.set(quote.quote_id, { quote, consumed: false });
    this.note(`Quote issued for ${formatMoney(quote.amount)} at version ${quote.auction_version}`);

    if (record.rivalAfterQuoteMs !== null) {
      const delay = record.rivalAfterQuoteMs;
      record.rivalAfterQuoteMs = null;
      this.later(delay, () => this.rivalBid(record.state.auction_id));
    }
    return json(quote, 201);
  }

  private send(outcome: { status: number; body: unknown }): Response {
    return new Response(JSON.stringify(outcome.body), {
      status: outcome.status,
      headers: {
        'content-type': outcome.status < 300 ? 'application/json' : 'application/problem+json',
      },
    });
  }

  private placeBid(
    record: AuctionRecord,
    request: Request,
    body: Record<string, unknown>,
  ): Response {
    const key = request.headers.get('Idempotency-Key');
    if (!record.viewer.signedIn) return problem(401, 'unauthenticated', 'Sign in to continue.');
    if (!key || key.length < 16 || key.length > 128) {
      return problem(400, 'validation_failed', 'Idempotency-Key must be 16 to 128 characters.');
    }

    const fault = record.nextBidFault;
    record.nextBidFault = null;
    if (fault === 'drop_request') {
      this.note('Your bid request was dropped before it arrived');
      throw networkFailure();
    }
    if (fault === 'rate_limit') {
      this.note('Your bid request was rate limited');
      return problem(
        429,
        'rate_limited',
        'Too many requests. Try again in 30 seconds.',
        { retry_after_seconds: 30 },
        { 'retry-after': '30' },
      );
    }

    const outcome = this.decide(record, key, body);
    if (fault === 'lose_response') {
      this.note('The answer to your bid was lost on its way back');
      throw networkFailure();
    }
    if (fault === 'lose_connection') {
      this.setOffline(true);
      throw networkFailure();
    }
    return this.send(outcome);
  }

  /** Decides one bid and stores the decision under its key, accepted or not. */
  private decide(
    record: AuctionRecord,
    key: string,
    body: Record<string, unknown>,
  ): { status: number; body: PlaceBidResult | BidRejection } {
    const requestHash = JSON.stringify([record.state.auction_id, body.quote_id, body.amount]);
    const stored = record.commands.get(key);
    if (stored) {
      if (stored.requestHash === requestHash) return { status: stored.status, body: stored.body };
      return {
        status: 422,
        body: {
          type: 'https://simulation.invalid/problems/idempotency_key_reused',
          title: PROBLEM_TITLES[422] ?? '',
          status: 422,
          code: 'idempotency_key_reused',
          detail: 'The idempotency key was first used with a different quote or amount.',
          request_id: 'SIMULATED',
        },
      };
    }

    if (record.rivalBeforeNextBid) {
      record.rivalBeforeNextBid = false;
      this.rivalBid(record.state.auction_id);
    }

    const amountMinor = this.readAmount(body.amount);
    const held = typeof body.quote_id === 'string' ? record.quotes.get(body.quote_id) : undefined;
    const amount = money(amountMinor ?? 0n);

    let outcome: { status: number; body: PlaceBidResult | BidRejection } | null = null;
    if (amountMinor === null) {
      outcome = this.rejection(record, 422, 'invalid_amount', 'Enter an amount.');
    } else {
      outcome = this.refuseBid(record, held, amountMinor);
    }

    if (!outcome && amountMinor !== null && held) {
      held.consumed = true;
      record.viewer.alias ??= `Bidder ${record.nextAlias++}`;
      outcome = { status: 201, body: this.accept(record, record.viewer.alias, amountMinor) };
    }
    if (!outcome) throw new Error('A bid was neither accepted nor refused');

    record.commands.set(key, {
      requestHash,
      status: outcome.status,
      body: outcome.body,
      decidedAt: this.now(),
      auctionVersion: record.state.version,
      amount,
      quoteId: typeof body.quote_id === 'string' ? body.quote_id : '',
    });
    if (outcome.status !== 201) {
      this.note(
        `Your bid of ${formatMoney(amount)} was refused: ${(outcome.body as BidRejection).code}`,
      );
    }
    return outcome;
  }

  private refuseBid(
    record: AuctionRecord,
    held: StoredQuote | undefined,
    amountMinor: bigint,
  ): { status: number; body: BidRejection } | null {
    const state = this.publicState(record);
    const { viewer } = record;
    // State and eligibility first, then the quote, then the price: the engine's order.
    if (state.phase !== 'live' || viewer.blockers.length > 0)
      return this.refuse(record, amountMinor);
    if (viewer.alias !== null && state.leader_alias === viewer.alias) {
      return this.refuse(record, amountMinor);
    }
    if (
      !held ||
      held.consumed ||
      toMinorUnits(held.quote.amount.amount) !== amountMinor ||
      held.quote.lot.auction_id !== state.auction_id
    ) {
      return this.rejection(
        record,
        422,
        'quote_mismatch',
        'The quote is unknown, was already used, or was issued for another amount.',
      );
    }
    if (this.now() >= Date.parse(held.quote.expires_at)) {
      return this.rejection(record, 409, 'quote_expired', 'The quote is past its expiry.', {
        min_next_bid: state.min_next_bid,
      });
    }
    if (held.quote.auction_version !== state.version) {
      return this.rejection(
        record,
        409,
        'quote_stale',
        `Another bid was accepted after your quote was issued. The minimum bid is now ${formatMoney(state.min_next_bid)}.`,
        { min_next_bid: state.min_next_bid },
      );
    }
    return this.refuse(record, amountMinor);
  }

  private storedCommand(key: string): Response {
    for (const record of this.auctions.values()) {
      const stored = record.commands.get(key);
      if (!stored) continue;
      const accepted = stored.status === 201;
      const body: Schema<'BidCommandStatus'> = {
        idempotency_key: key,
        auction_id: record.state.auction_id,
        status: accepted ? 'accepted' : 'rejected',
        http_status: stored.status as 201 | 403 | 409 | 422,
        rejection_code: accepted ? null : (stored.body as BidRejection).code,
        amount: stored.amount,
        quote_id: stored.quoteId || null,
        decided_at: iso(stored.decidedAt),
        auction_version: stored.auctionVersion,
        result: accepted ? (stored.body as PlaceBidResult) : null,
        rejection: accepted ? null : (stored.body as BidRejection),
      };
      return json(body);
    }
    return problem(404, 'not_found', 'No decision is stored under this key.');
  }

  /* --- The engine --------------------------------------------------------------------- */

  private rivalAlias(record: AuctionRecord): string {
    // The most recent other bidder bids again; otherwise a new bidder joins.
    const other = [...record.bids].reverse().find((bid) => bid.alias !== record.viewer.alias);
    return other?.alias ?? `Bidder ${record.nextAlias++}`;
  }

  private accept(record: AuctionRecord, alias: string, amountMinor: bigint): PlaceBidResult {
    const now = this.now();
    const { state } = record;
    const previousEndsAt = state.ends_at;
    let endsAt = Date.parse(state.ends_at);
    const extended = endsAt - now <= state.extension_window_seconds * 1000;
    if (extended) endsAt = Math.max(endsAt, now + state.extension_seconds * 1000);
    const moved = endsAt > Date.parse(previousEndsAt);

    const bid: PublicBid = {
      seq: state.bid_count + 1,
      alias,
      amount: money(amountMinor, state.currency),
      accepted_at: iso(now),
      extended: moved,
    };
    record.bids.push(bid);
    record.state = {
      ...state,
      version: state.version + 1,
      status: 'live',
      current_bid: bid.amount,
      bid_count: bid.seq,
      min_next_bid: money(amountMinor + toMinorUnits(state.increment.amount), state.currency),
      reserve_status:
        record.reserveMinor === null
          ? 'no_reserve'
          : amountMinor >= record.reserveMinor
            ? 'reserve_met'
            : 'reserve_not_met',
      ends_at: iso(endsAt),
      extended: endsAt > Date.parse(state.scheduled_ends_at),
      extension_count: state.extension_count + (moved ? 1 : 0),
      leader_alias: alias,
      last_bid: bid,
    };
    const next = this.publicState(record);
    this.note(
      `Version ${next.version}: ${alias} bid ${formatMoney(bid.amount)}${moved ? ', which extended the auction' : ''}`,
    );
    this.broadcast(record, 'bid_accepted');
    return {
      status: 'accepted',
      bid,
      state: next,
      extended: moved,
      previous_ends_at: previousEndsAt,
    };
  }

  /** The start and close workers of section 5.3, run a few times a second. */
  private runWorkers(): void {
    if (!this.running) return;
    const now = this.now();
    for (const record of this.auctions.values()) {
      const { state } = record;
      if (state.status === 'scheduled' && now >= Date.parse(state.starts_at)) {
        record.state = { ...state, status: 'live', version: state.version + 1 };
        this.note(`Version ${record.state.version}: bidding opened`);
        this.broadcast(record, 'started');
        continue;
      }
      const open = state.status === 'scheduled' || state.status === 'live';
      if (!open || record.closeDelayMs === null) continue;
      if (now < Date.parse(state.ends_at) + record.closeDelayMs) continue;

      const sold = state.bid_count > 0 && state.reserve_status !== 'reserve_not_met';
      record.state = {
        ...state,
        status: 'closed',
        version: state.version + 1,
        result: sold ? 'sold' : state.bid_count > 0 ? 'unsold_reserve_not_met' : 'unsold_no_bids',
        final_amount: state.current_bid,
        closed_at: iso(now),
      };
      this.note(`Version ${record.state.version}: closed, ${record.state.result ?? ''}`);
      this.broadcast(record, 'closed');
    }
  }

  /* --- The event stream ----------------------------------------------------------------- */

  private connect(source: FakeEventSource): void {
    this.streamAttempts += 1;
    // Connecting is never synchronous in a browser either.
    this.later(0, () => {
      if (source.readyState === FakeEventSource.CLOSED) return;
      const match = /\/auctions\/([^/]+)\/events$/.exec(
        new URL(source.url, 'http://x.invalid').pathname,
      );
      const record = match ? this.auctions.get(decodeURIComponent(match[1] ?? '')) : undefined;
      const state = record ? this.publicState(record) : null;
      const finished = state?.phase === 'closed' || state?.phase === 'cancelled';
      if (!record || !state || this.offline || record.stream === 'refused' || finished) {
        source.readyState = FakeEventSource.CLOSED;
        source.emit('error');
        return;
      }
      source.readyState = FakeEventSource.OPEN;
      const connection: Connection = {
        source,
        auctionId: state.auction_id,
        silent: record.stream === 'silent',
      };
      this.connections.add(connection);
      this.heartbeat ??= setInterval(() => this.sendHeartbeats(), this.heartbeatIntervalMs);
      source.emit('open');
      source.emit('snapshot', { state }, String(state.version));
    });
  }

  private disconnect(source: FakeEventSource): void {
    for (const connection of this.connections) {
      if (connection.source === source) this.connections.delete(connection);
    }
  }

  /** The server ends a connection: the browser reports an error on it. */
  private drop(connection: Connection): void {
    this.connections.delete(connection);
    connection.source.readyState = FakeEventSource.CLOSED;
    connection.source.emit('error');
  }

  private broadcast(record: AuctionRecord, type: Schema<'AuctionEventType'>): void {
    const state = this.publicState(record);
    const final = type === 'closed' || type === 'cancelled';
    for (const connection of [...this.connections]) {
      if (connection.auctionId !== state.auction_id || connection.silent) continue;
      connection.source.emit('update', { type, state }, String(state.version));
      // The stream ends after a final event.
      if (final) this.drop(connection);
    }
  }

  private sendHeartbeats(): void {
    if (!this.running || this.offline) return;
    const payload = { server_time: iso(this.now()) };
    for (const connection of this.connections) {
      if (!connection.silent) connection.source.emit('heartbeat', payload);
    }
  }
}

/**
 * Routes this page's requests for the simulated auctions to `server` and leaves every
 * other request alone. Returns the function that puts the real network back.
 */
export function installFakeNetwork(server: FakeAuctionServer): () => void {
  server.start();
  const realFetch = globalThis.fetch;
  const RealEventSource = globalThis.EventSource as typeof EventSource | undefined;

  const urlOf = (input: RequestInfo | URL) =>
    input instanceof Request ? input.url : String(input);

  globalThis.fetch = (input: RequestInfo | URL, init?: RequestInit) =>
    server.handles(urlOf(input)) ? server.fetch(input, init) : realFetch(input, init);

  const Simulated = server.EventSource;
  function RoutedEventSource(url: string | URL, init?: EventSourceInit) {
    if (server.handles(String(url)) || !RealEventSource) return new Simulated(url);
    return new RealEventSource(url, init);
  }
  globalThis.EventSource = RoutedEventSource as unknown as typeof EventSource;

  return () => {
    server.stop();
    globalThis.fetch = realFetch;
    if (RealEventSource) globalThis.EventSource = RealEventSource;
    else delete (globalThis as { EventSource?: unknown }).EventSource;
  };
}
