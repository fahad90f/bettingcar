'use client';

import { createContext, use, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { announce } from '@/components/ui/announcer';
import type { Schema } from '@/lib/api/types';
import { formatMoney } from '@/lib/format';
import { lotPath } from '@/lib/routes';
import type {
  AuctionLiveState,
  AuctionPhase,
  AuctionState,
  LiveTimings,
} from './auction-live.logic';
import { DEFAULT_FLOW_TIMINGS, toEntryAmount, type FlowTimings } from './bid-flow.logic';
import {
  liveAnnouncements,
  panelMode,
  resolveStanding,
  type AnnouncedView,
  type MyAuctionStatus,
  type PanelMode,
  type Standing,
  type TermsDocumentRef,
} from './bid-view.logic';
import { ReviewBidDialog } from './review-bid-dialog';
import { useAuctionLive, useDisplayPhase } from './use-auction-live';
import { useBidFlow, type BidFlow } from './use-bid-flow';
import {
  useBuyerEstimate,
  type BuyerCostBreakdown,
  type BuyerEstimate,
} from './use-buyer-estimate';
import { useMyStanding } from './use-my-standing';

/** What the bidding components need to name the lot: a `LotRef`, with two facts of the vehicle. */
export interface BiddingLot extends Schema<'LotRef'> {
  /** The pickup city, shown with the vehicle in the review. */
  city?: string | null;
  mileage_km?: number | null;
}

export interface BiddingContextValue {
  lot: BiddingLot;
  buyerTerms: TermsDocumentRef;
  /** The lot page, where links to sign-in and verification return. */
  returnTo: string;
  /** The server's time when the page was rendered, for the first paint of countdowns. */
  renderedAt: number | undefined;
  live: AuctionLiveState;
  /** The newest public state: `live.auction`. */
  auction: AuctionState;
  /** The phase to show now. `closed` and `cancelled` only ever come from the server. */
  phase: AuctionPhase;
  standing: Standing;
  mode: PanelMode;
  flow: BidFlow;
  /** The cost of the amount entered, or of the next minimum while there is none. */
  estimate: BuyerEstimate;
}

/** New prices are read out at most this often, and once the person's own standing is known. */
const PRICE_ANNOUNCEMENT_GAP_MS = 8_000;
const PRICE_ANNOUNCEMENT_DELAY_MS = 600;

const BiddingContext = createContext<BiddingContextValue | null>(null);

/** The live auction, the caller's standing and the bid flow of the surrounding `<BiddingProvider>`. */
export function useBidding(): BiddingContextValue {
  const value = use(BiddingContext);
  if (!value) throw new Error('Bidding components must be rendered inside <BiddingProvider>');
  return value;
}

export interface BiddingProviderProps {
  lot: BiddingLot;
  /** The public state the page was rendered with (`LotDetail.state`). */
  initialState: AuctionState;
  /** The buyer terms the auction was published with (`LotDetail.buyer_terms`). */
  buyerTerms: TermsDocumentRef;
  /** Whether the page was rendered for a signed-in account. */
  signedIn: boolean;
  /**
   * The caller's standing, if the server fetched it for the first paint. It is the
   * caller's own data: pass it only on a page rendered for that caller, never cached.
   */
  initialStanding?: MyAuctionStatus | null;
  /** The cost of the next minimum, if the server fetched it for the first paint. */
  initialEstimate?: BuyerCostBreakdown | null;
  /**
   * The server's time when the page was rendered: `requestTime()`. With it countdowns
   * show a value in the first paint instead of appearing once the page is interactive.
   */
  now?: number;
  /** Shorter waits for tests and previews. Read once, when the provider mounts. */
  timings?: Partial<LiveTimings & FlowTimings>;
  children: ReactNode;
}

/**
 * Everything the bidding interface of one lot shares: one connection to the live
 * auction, one copy of the caller's standing and one bid flow, whether the person
 * uses the panel or the bottom bar. Wrap the lot page's content in it and place
 * `<BidPanel>`, `<BidBar>` and `<BidHistory>` anywhere inside.
 *
 * It also owns the two things that must exist exactly once: the review dialog, whose
 * final button is the only control that places a bid, and the spoken announcements.
 */
export function BiddingProvider({
  lot,
  initialState,
  buyerTerms,
  signedIn,
  initialStanding = null,
  initialEstimate = null,
  now,
  timings,
  children,
}: BiddingProviderProps) {
  const [flowTimings] = useState<FlowTimings>(() => ({ ...DEFAULT_FLOW_TIMINGS, ...timings }));
  const { live, observe } = useAuctionLive(initialState, timings);
  const { auction } = live;
  const phase = useDisplayPhase(auction);

  const my = useMyStanding({
    auctionId: auction.auction_id,
    signedIn,
    initial: initialStanding,
    version: auction.version,
  });
  const standing = useMemo(() => resolveStanding(my.viewer, auction), [my.viewer, auction]);
  const mode = panelMode(auction, phase, standing);

  const flow = useBidFlow({
    auction,
    phase,
    standing,
    timings: flowTimings,
    observe,
    refreshStanding: my.refresh,
    noteAccepted: my.noteAccepted,
  });

  // Price the amount entered once it is a valid bid; otherwise what a bid would cost
  // at the least: the next minimum, or the caller's own bid while they lead.
  let estimateAmount: string | null = null;
  if (mode.kind === 'leading' && standing.highestBid) {
    estimateAmount = toEntryAmount(standing.highestBid, flow.fractionDigits);
  } else if (mode.kind !== 'outcome' && mode.kind !== 'confirming') {
    estimateAmount = flow.check.ok
      ? flow.check.amount
      : toEntryAmount(auction.min_next_bid, flow.fractionDigits);
  }
  const estimate = useBuyerEstimate(auction.auction_id, estimateAmount, {
    initial: initialEstimate,
    debounceMs: flowTimings.estimateDebounceMs,
  });

  // Speak the changes that matter, once each. The countdown is never spoken.
  const { known, alias, leading, outbid } = standing;
  const view = useMemo<AnnouncedView>(
    () => ({
      phase,
      auction,
      extension: live.extension,
      standing: { known, alias, leading, outbid },
    }),
    [phase, auction, live.extension, known, alias, leading, outbid],
  );
  const spoken = useRef(view);
  const spokenBid = useRef({ count: auction.bid_count, at: 0 });
  useEffect(() => {
    const messages = liveAnnouncements(spoken.current, view);
    spoken.current = view;
    if (messages.length === 0) return;
    announce(messages.join(' '));
    spokenBid.current = { count: view.auction.bid_count, at: Date.now() };
  }, [view]);

  // A new price is spoken too, unless a message above has just given it or the bid is the
  // person's own. While bids follow each other quickly only the latest price is, now and then.
  const { bid_count: bidCount, current_bid: currentBid } = auction;
  useEffect(() => {
    if (bidCount <= spokenBid.current.count) return undefined;
    if (phase !== 'live' || leading || !currentBid) {
      spokenBid.current.count = bidCount;
      return undefined;
    }
    const pause = spokenBid.current.at + PRICE_ANNOUNCEMENT_GAP_MS - Date.now();
    const timer = setTimeout(
      () => {
        spokenBid.current = { count: bidCount, at: Date.now() };
        announce(`New bid. The current bid is ${formatMoney(currentBid)}.`);
      },
      Math.max(PRICE_ANNOUNCEMENT_DELAY_MS, pause),
    );
    return () => clearTimeout(timer);
  }, [bidCount, currentBid, leading, phase]);

  const value: BiddingContextValue = {
    lot,
    buyerTerms,
    returnTo: lotPath(lot.slug),
    renderedAt: now,
    live,
    auction,
    phase,
    standing,
    mode,
    flow,
    estimate,
  };

  return (
    <BiddingContext value={value}>
      {children}
      <ReviewBidDialog />
    </BiddingContext>
  );
}
