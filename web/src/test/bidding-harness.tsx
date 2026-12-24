/*
 * Renders the bidding components against the simulated auction server, for component
 * tests. The components use the real API client; only `fetch` and `EventSource` are
 * replaced, so a test sees the same requests a browser would send.
 */
import { render } from '@testing-library/react';
import userEvent, { type UserEvent } from '@testing-library/user-event';
import type { ReactNode } from 'react';
import type { LiveTimings } from '@/components/bidding/auction-live.logic';
import type { FlowTimings } from '@/components/bidding/bid-flow.logic';
import { BidPanel } from '@/components/bidding/bid-panel';
import { BiddingProvider } from '@/components/bidding/bidding-provider';
import { Announcer } from '@/components/ui/announcer';
import { resetCsrfToken } from '@/lib/api/client';
import { resetClock } from '@/lib/clock';
import {
  FakeAuctionServer,
  installFakeNetwork,
  standingFor,
  type SimulatedAuction,
} from './fake-auction-server';
import { buyerTerms, lot024, simulatedLot024, type SimulatedLotOptions } from './fixtures/bidding';

/** Radix measures some controls; jsdom has nothing to measure with. */
class NoopResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= NoopResizeObserver as unknown as typeof ResizeObserver;

/** Waits short enough for a test and long enough to expose anything that should not happen. */
export const FAST_TIMINGS: Partial<LiveTimings & FlowTimings> = {
  armDelayMs: 40,
  placeBidTimeoutMs: 400,
  lookupTimeoutMs: 200,
  lookupRetryDelaysMs: [20, 20],
  estimateDebounceMs: 10,
};

export interface HarnessOptions extends Partial<Omit<SimulatedLotOptions, 'now'>> {
  /** What to render inside the provider. Default: the panel with its entry form. */
  ui?: ReactNode;
  timings?: Partial<LiveTimings & FlowTimings>;
  /** Leave the standing to be fetched instead of passing it with the page. */
  fetchStanding?: boolean;
}

export interface Harness {
  server: FakeAuctionServer;
  auction: SimulatedAuction;
  auctionId: string;
  user: UserEvent;
  /** Bids the browser has asked the server to place. */
  bidRequests: () => { method: string; path: string; idempotencyKey: string | null }[];
  quoteRequests: () => number;
  commandLookups: () => string[];
  /** What the announcer has most recently said. */
  announced: () => string;
}

let uninstall: (() => void) | undefined;

export function renderBidding(options: HarnessOptions = {}): Harness {
  const { ui, timings, fetchStanding = false, ...lot } = options;
  const now = Date.now();
  const auction = simulatedLot024({ now, endsInMs: 6 * 3_600_000, ...lot });
  const server = new FakeAuctionServer();
  server.add(auction);
  resetCsrfToken();
  uninstall = installFakeNetwork(server);
  const auctionId = auction.state.auction_id;

  render(
    <>
      <BiddingProvider
        lot={{ ...lot024, auction_id: auctionId }}
        initialState={auction.state}
        buyerTerms={buyerTerms}
        signedIn={auction.viewer.signedIn}
        initialStanding={fetchStanding ? null : standingFor(auction, now)}
        timings={{ ...FAST_TIMINGS, ...timings }}
      >
        {ui ?? <BidPanel entry="always" />}
      </BiddingProvider>
      <Announcer />
    </>,
  );

  // The announcer is shared by the whole page and outlives a test: start from what it holds.
  const spoken = () => document.querySelector('[aria-live="polite"]')?.textContent ?? '';
  const before = spoken();

  return {
    server,
    auction,
    auctionId,
    user: userEvent.setup(),
    bidRequests: () =>
      server.requests.filter(
        (request) => request.method === 'POST' && request.path.endsWith('/bids'),
      ),
    quoteRequests: () => server.countOf('POST', '/bid-quotes'),
    commandLookups: () =>
      server.requests
        .filter((request) => request.path.includes('/me/bid-commands/'))
        .map((request) => decodeURIComponent(request.path.split('/').at(-1) ?? '')),
    announced: () => {
      const text = spoken();
      return text === before ? '' : text.replace(/\u00a0/g, '');
    },
  };
}

/** Call from `afterEach`: puts the real network and clock back. */
export function resetBidding(): void {
  uninstall?.();
  uninstall = undefined;
  resetCsrfToken();
  resetClock();
}

/** Lets pending requests and timers run, to prove that something did not happen. */
export const settle = (milliseconds = 120) =>
  new Promise<void>((resolve) => {
    setTimeout(resolve, milliseconds);
  });
