/*
 * Lot 024 as the contract's examples describe it: a 2022 Honda Civic RS in Lahore with
 * 38,400 km, at 8,450,000 after 14 bids with an increment of 25,000, so the next
 * minimum is 8,475,000, the 1% buyer fee on that is 84,750 and the total 8,559,750.
 *
 * Typed against the generated contract, so a change to a schema fails compilation
 * here before it fails in a browser. Used by tests and by the preview at /dev/bidding.
 */
import { legalDocuments, market } from '@/config/market';
import { fromMinorUnits } from '@/lib/amount';
import type { Schema } from '@/lib/api/types';
import type { SimulatedAuction, SimulatedViewer } from '../fake-auction-server';

type AuctionState = Schema<'AuctionState'>;
type PublicBid = Schema<'PublicBid'>;
type Money = Schema<'Money'>;
type MyAuctionStatus = Schema<'MyAuctionStatus'>;
type BidQuote = Schema<'BidQuote'>;
type BuyerCostBreakdown = Schema<'BuyerCostBreakdown'>;
type TermsDocumentRef = Schema<'TermsDocumentRef'>;
type BidBlocker = Schema<'BidBlocker'>;

/** Whole currency units as the API's Money. */
export const amount = (units: number): Money => ({
  amount: fromMinorUnits(BigInt(units) * 10n ** BigInt(market.currency_minor_digits)),
  currency: market.currency,
});

export const LOT_024_AUCTION_ID = '0b9f6c1e-7d3a-4c58-9e21-4a6f0d2b8c24';

export const lot024 = {
  auction_id: LOT_024_AUCTION_ID,
  lot_number: 24,
  slug: '024-2022-honda-civic-rs',
  title: '2022 Honda Civic RS',
  city: 'Lahore',
  mileage_km: 38_400,
} as const;

const buyerTermsDocument = legalDocuments.find((document) => document.kind === 'buyer_terms');

export const buyerTerms: TermsDocumentRef = {
  kind: 'buyer_terms',
  version: buyerTermsDocument?.version ?? '0.1-draft',
  title: buyerTermsDocument?.title ?? 'Buyer Terms',
  needs_legal_review: buyerTermsDocument?.needs_legal_review ?? true,
};

/**
 * The reserve of the simulated lot, and a higher one for the states in which it is not
 * met. Confidential: they exist only inside the fake server, and no bid in these
 * fixtures has either amount, so a test can prove that neither is ever shown.
 */
export const LOT_024_RESERVE = '8410000';
export const UNMET_RESERVE = '9050000';

const EXCLUDED_COSTS = [
  'Transfer fee, token tax and any registration charges payable to the provincial excise authority',
  'Transport or delivery from the pickup city',
  'Insurance',
  'Any tax the buyer or seller owes directly to a tax authority',
];

const FEE_SCHEDULE = {
  code: 'PK-SAMPLE',
  version: 1,
  label: 'Sample fee schedule (demo)',
  is_sample: true,
};

/** The 14 accepted bids behind the contract's example state, oldest first. */
export function lot024Bids(lastAcceptedAt = '2026-12-23T09:42:17Z'): PublicBid[] {
  const ladder: [alias: number, units: number][] = [
    [1, 7_900_000],
    [2, 7_925_000],
    [1, 7_950_000],
    [3, 8_000_000],
    [2, 8_050_000],
    [4, 8_100_000],
    [3, 8_150_000],
    [2, 8_200_000],
    [5, 8_250_000],
    [3, 8_300_000],
    [4, 8_350_000],
    [2, 8_400_000],
    [5, 8_425_000],
    [3, 8_450_000],
  ];
  const last = Date.parse(lastAcceptedAt);
  return ladder.map(([alias, units], index) => ({
    seq: index + 1,
    alias: `Bidder ${alias}`,
    amount: amount(units),
    // Earlier bids are further apart, as they are in a real auction.
    accepted_at: new Date(last - (ladder.length - 1 - index) ** 2 * 7 * 60_000).toISOString(),
    extended: false,
  }));
}

/** The contract's example of `AuctionState`: version 17 of Lot 024. */
export function lot024State(overrides: Partial<AuctionState> = {}): AuctionState {
  return {
    auction_id: LOT_024_AUCTION_ID,
    lot_number: 24,
    version: 17,
    status: 'live',
    phase: 'live',
    currency: market.currency,
    opening_bid: amount(7_900_000),
    current_bid: amount(8_450_000),
    bid_count: 14,
    min_next_bid: amount(8_475_000),
    increment: amount(25_000),
    bid_unit: amount(1),
    reserve_status: 'reserve_met',
    starts_at: '2026-12-17T13:00:00Z',
    ends_at: '2026-12-24T13:00:00Z',
    scheduled_ends_at: '2026-12-24T13:00:00Z',
    extended: false,
    extension_count: 0,
    extension_window_seconds: 120,
    extension_seconds: 120,
    leader_alias: 'Bidder 3',
    last_bid: {
      seq: 14,
      alias: 'Bidder 3',
      amount: amount(8_450_000),
      accepted_at: '2026-12-23T09:42:17Z',
      extended: false,
    },
    result: null,
    final_amount: null,
    closed_at: null,
    server_time: '2026-12-23T11:00:00Z',
    ...overrides,
  };
}

/** The contract's example of `BuyerCostBreakdown`: the cost of the next minimum. */
export const lot024Estimate: BuyerCostBreakdown = {
  amount: amount(8_475_000),
  buyer_fee: amount(84_750),
  taxes: amount(0),
  total: amount(8_559_750),
  lines: [
    {
      code: 'hammer',
      label: 'Winning bid',
      direction: 'add',
      amount: amount(8_475_000),
      detail: null,
    },
    {
      code: 'buyer_fee',
      label: 'Buyer fee',
      direction: 'add',
      amount: amount(84_750),
      detail: '1% of the winning bid',
    },
  ],
  excluded_costs: EXCLUDED_COSTS,
  fee_schedule: FEE_SCHEDULE,
};

/** The contract's example of `BidQuote`: what the buyer confirms in the acceptance example. */
export const lot024Quote: BidQuote = {
  ...lot024Estimate,
  quote_id: 'c2a4e8f0-1b3d-4f6a-8c9e-0d1f2a3b4c5d',
  lot: {
    auction_id: LOT_024_AUCTION_ID,
    lot_number: 24,
    slug: lot024.slug,
    title: lot024.title,
  },
  terms: buyerTerms,
  auction_version: 17,
  min_required: amount(8_475_000),
  issued_at: '2026-12-23T11:01:10Z',
  expires_at: '2026-12-23T11:03:10Z',
};

/** The standing of an approved bidder who has not bid on this lot. */
export function standing(overrides: Partial<MyAuctionStatus> = {}): MyAuctionStatus {
  return {
    auction_id: LOT_024_AUCTION_ID,
    can_bid: true,
    blockers: [],
    my_alias: null,
    is_leading: false,
    is_outbid: false,
    my_highest_bid: null,
    my_bid_count: 0,
    watching: false,
    terms: {
      kind: buyerTerms.kind,
      version: buyerTerms.version,
      accepted: true,
      accepted_at: '2026-12-20T08:15:00Z',
    },
    bid_limit: null,
    ...overrides,
  };
}

export const blockers = {
  phone: {
    code: 'phone_unverified',
    message: 'Verify your mobile number.',
    action_path: '/verify/contact',
  },
  email: {
    code: 'email_unverified',
    message: 'Verify your email address.',
    action_path: '/verify/email',
  },
  approvalRequired: {
    code: 'bidder_approval_required',
    message: 'Complete bidder approval.',
    action_path: '/account/bidder-approval',
  },
  approvalPending: {
    code: 'bidder_approval_pending',
    message: 'Your bidder approval is being reviewed.',
    action_path: '/account/bidder-approval',
  },
  ownLot: {
    code: 'own_lot',
    message: 'You are the seller of this lot.',
    action_path: null,
  },
  staff: {
    code: 'staff_account',
    message: 'Staff accounts cannot bid.',
    action_path: null,
  },
} satisfies Record<string, BidBlocker>;

export const approvedBidder: SimulatedViewer = {
  signedIn: true,
  blockers: [],
  termsAccepted: true,
  bidLimit: null,
  verified: true,
  alias: null,
};

export const visitor: SimulatedViewer = {
  signedIn: false,
  blockers: [],
  termsAccepted: false,
  bidLimit: null,
  verified: true,
  alias: null,
};

export interface SimulatedLotOptions {
  auctionId?: string;
  /** The simulated server's clock when the auction is set up. Times are relative to it. */
  now: number;
  /** How long until the deadline; negative when it has passed. */
  endsInMs: number;
  viewer?: Partial<SimulatedViewer>;
  state?: Partial<AuctionState>;
  bids?: PublicBid[];
  reserve?: string | null;
  stream?: SimulatedAuction['stream'];
  closeDelayMs?: number | null;
  stateUnavailable?: boolean;
}

/**
 * Lot 024 for the simulated server, with its schedule moved so that the deadline is
 * `endsInMs` from `now`. Everything else is the contract's example unless overridden.
 */
export function simulatedLot024(options: SimulatedLotOptions): SimulatedAuction {
  const { now, endsInMs } = options;
  const endsAt = new Date(now + endsInMs).toISOString();
  const bids = options.bids ?? lot024Bids(new Date(now - 78 * 60_000).toISOString());
  const last = bids.at(-1) ?? null;
  const state = lot024State({
    auction_id: options.auctionId ?? LOT_024_AUCTION_ID,
    starts_at: new Date(now + endsInMs - 7 * 86_400_000).toISOString(),
    ends_at: endsAt,
    scheduled_ends_at: endsAt,
    bid_count: bids.length,
    current_bid: last?.amount ?? null,
    last_bid: last,
    leader_alias: last?.alias ?? null,
    server_time: new Date(now).toISOString(),
    ...options.state,
  });
  return {
    lot: { auction_id: state.auction_id, lot_number: 24, slug: lot024.slug, title: lot024.title },
    state,
    bids,
    reserve: options.reserve === undefined ? LOT_024_RESERVE : options.reserve,
    terms: buyerTerms,
    viewer: { ...approvedBidder, ...options.viewer },
    ...(options.stream ? { stream: options.stream } : {}),
    ...(options.closeDelayMs === undefined ? {} : { closeDelayMs: options.closeDelayMs }),
    ...(options.stateUnavailable ? { stateUnavailable: true } : {}),
  };
}
