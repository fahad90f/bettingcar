/*
 * The states shown in the gallery of /dev/bidding, each one Lot 024 in a different
 * situation. A specimen is a complete simulated auction, so the panel beside it is
 * fed by the same requests and events as on a lot page.
 */
import type { LiveTimings } from '@/components/bidding/auction-live.logic';
import type { SimulatedAuction } from '@/test/fake-auction-server';
import {
  amount,
  blockers,
  lot024Bids,
  simulatedLot024,
  UNMET_RESERVE,
  visitor,
  type SimulatedLotOptions,
} from '@/test/fixtures/bidding';

export interface Specimen {
  id: string;
  title: string;
  note: string;
  auction: SimulatedAuction;
  timings?: Partial<LiveTimings>;
}

export interface SpecimenGroup {
  id: string;
  title: string;
  lead: string;
  specimens: Specimen[];
}

const HOUR = 3_600_000;
const DAY = 24 * HOUR;

export function buildSpecimens(now: number): SpecimenGroup[] {
  let count = 0;
  const lot = (options: Omit<SimulatedLotOptions, 'now' | 'auctionId'>) => {
    count += 1;
    // Published deadlines fall on the hour; only an extended one has odd seconds.
    const distant = Math.abs(options.endsInMs) > HOUR;
    const endsInMs = distant
      ? Math.ceil((now + options.endsInMs) / HOUR) * HOUR - now
      : options.endsInMs;
    return simulatedLot024({
      ...options,
      endsInMs,
      now,
      auctionId: `0b9f6c1e-7d3a-4c58-9e21-${String(count).padStart(12, '0')}`,
    });
  };

  const earlier = (minutes: number) => new Date(now - minutes * 60_000).toISOString();
  const wholeMinute = Math.floor(now / 60_000) * 60_000;
  const base = lot024Bids(earlier(78));
  /** The viewer, as Bidder 6, has just bid the acceptance example's 8,475,000. */
  const withMyBid = (acceptedAt: string, extended = false) => [
    ...base,
    { seq: 15, alias: 'Bidder 6', amount: amount(8_475_000), accepted_at: acceptedAt, extended },
  ];
  const myBidState = {
    version: 18,
    min_next_bid: amount(8_500_000),
  };
  const me = { alias: 'Bidder 6' };
  const closed = (minutesAgo: number) => ({
    status: 'closed' as const,
    phase: 'closed' as const,
    closed_at: earlier(minutesAgo),
  });

  return [
    {
      id: 'live',
      title: 'While bidding is open',
      lead: 'The same lot seen by a visitor, by a bidder who has not bid yet, and by one who has.',
      specimens: [
        {
          id: 'visitor',
          title: 'Visitor',
          note: 'Not signed in. The cost of the next minimum is shown to everyone, with the one step needed to bid.',
          auction: lot({ endsInMs: DAY, viewer: visitor }),
        },
        {
          id: 'ready',
          title: 'Ready to bid',
          note: 'An approved bidder who has not bid on this lot. The acceptance example: 8,450,000 with a 25,000 increment.',
          auction: lot({ endsInMs: DAY }),
        },
        {
          id: 'leading',
          title: "You're leading",
          note: 'The highest bid is the caller’s own. There is nothing to enter: nobody can outbid themselves.',
          auction: lot({
            endsInMs: 4 * HOUR + 15 * 60_000,
            bids: withMyBid(earlier(3)),
            state: myBidState,
            viewer: me,
          }),
        },
        {
          id: 'outbid',
          title: "You've been outbid",
          note: 'The caller bid earlier, as Bidder 2, and no longer holds the highest bid.',
          auction: lot({ endsInMs: 4 * HOUR + 15 * 60_000, viewer: { alias: 'Bidder 2' } }),
        },
        {
          id: 'reserve-not-met',
          title: 'Reserve not met',
          note: 'Leading below the confidential reserve. The value of the reserve is never shown, only whether it has been reached.',
          auction: lot({
            endsInMs: 2 * DAY + 4 * HOUR,
            bids: withMyBid(earlier(3)),
            state: { ...myBidState, reserve_status: 'reserve_not_met' },
            reserve: UNMET_RESERVE,
            viewer: me,
          }),
        },
        {
          id: 'extended',
          title: 'Auction extended',
          note: 'A bid in the last two minutes moved the close. This deadline is real: the specimen moves on to “Confirming result” when it passes.',
          auction: lot({
            // Due to close on the minute; a bid 15 seconds before that moved it by 1m45s.
            endsInMs: wholeMinute + 105_000 - now,
            bids: [
              ...base,
              {
                seq: 15,
                alias: 'Bidder 5',
                amount: amount(8_475_000),
                accepted_at: new Date(wholeMinute - 15_000).toISOString(),
                extended: true,
              },
            ],
            state: {
              ...myBidState,
              scheduled_ends_at: new Date(wholeMinute).toISOString(),
              extended: true,
              extension_count: 1,
            },
            closeDelayMs: null,
          }),
        },
      ],
    },
    {
      id: 'ending',
      title: 'At and after the deadline',
      lead: 'Zero on the countdown decides nothing. A result appears only when the server reports one.',
      specimens: [
        {
          id: 'confirming',
          title: 'Confirming result',
          note: 'The deadline has passed and the close is not committed yet. Held here indefinitely; normally it lasts a moment.',
          auction: lot({
            endsInMs: -4_000,
            bids: withMyBid(earlier(31)),
            state: myBidState,
            viewer: me,
            closeDelayMs: null,
          }),
        },
        {
          id: 'sold-won',
          title: 'Sold: the caller won',
          note: 'A closed state with the result “sold” and the caller’s alias as the leader.',
          auction: lot({
            endsInMs: -26 * 60_000,
            bids: withMyBid(earlier(57)),
            state: {
              ...myBidState,
              ...closed(26),
              version: 19,
              result: 'sold',
              final_amount: amount(8_475_000),
            },
            viewer: me,
          }),
        },
        {
          id: 'sold',
          title: 'Sold: another bidder won',
          note: 'The same result seen by someone who bid and lost.',
          auction: lot({
            endsInMs: -26 * 60_000,
            state: {
              ...closed(26),
              version: 18,
              result: 'sold',
              final_amount: amount(8_450_000),
            },
            viewer: { alias: 'Bidder 2' },
          }),
        },
        {
          id: 'unsold',
          title: 'Not sold: reserve not met',
          note: 'The highest bid is labelled a final offer. It is never presented as a sale price.',
          auction: lot({
            endsInMs: -26 * 60_000,
            state: {
              ...closed(26),
              version: 18,
              reserve_status: 'reserve_not_met',
              result: 'unsold_reserve_not_met',
              final_amount: amount(8_450_000),
            },
            reserve: UNMET_RESERVE,
            viewer: visitor,
          }),
        },
        {
          id: 'no-bids',
          title: 'Not sold: no bids',
          note: 'Closed without a single bid.',
          auction: lot({
            endsInMs: -26 * 60_000,
            bids: [],
            state: {
              ...closed(26),
              version: 3,
              reserve_status: 'reserve_not_met',
              min_next_bid: amount(7_900_000),
              result: 'unsold_no_bids',
            },
            viewer: visitor,
          }),
        },
        {
          id: 'cancelled',
          title: 'Cancelled',
          note: 'Cancelled by staff after bidding had opened. The offers received are not sales.',
          auction: lot({
            endsInMs: 3 * DAY,
            state: {
              status: 'cancelled',
              phase: 'cancelled',
              version: 18,
              closed_at: earlier(190),
              result: 'cancelled',
              final_amount: amount(8_450_000),
            },
          }),
        },
        {
          id: 'upcoming',
          title: 'Upcoming',
          note: 'Published, not yet open. A visitor can see what a bid would cost and get ready.',
          auction: lot({
            endsInMs: 9 * DAY,
            bids: [],
            state: {
              status: 'scheduled',
              phase: 'upcoming',
              version: 1,
              reserve_status: 'reserve_not_met',
              min_next_bid: amount(7_900_000),
            },
            viewer: visitor,
          }),
        },
      ],
    },
    {
      id: 'blocked',
      title: 'People who cannot bid yet',
      lead: 'Each reason comes from the caller’s own standing, with one place to resolve it and a way back to this lot.',
      specimens: [
        {
          id: 'verification',
          title: 'Verification and approval needed',
          note: 'A new account: the mobile number is unverified and bidder approval has not been requested.',
          auction: lot({
            endsInMs: DAY,
            viewer: { blockers: [blockers.phone, blockers.approvalRequired], termsAccepted: false },
          }),
        },
        {
          id: 'approval-pending',
          title: 'Approval pending',
          note: 'The application is with staff. Nothing to do but wait; the link shows where it stands.',
          auction: lot({
            endsInMs: DAY,
            viewer: { blockers: [blockers.approvalPending], termsAccepted: false },
          }),
        },
        {
          id: 'seller',
          title: 'Seller of this lot',
          note: 'Sellers cannot bid on their own lots, and there is nothing to resolve.',
          auction: lot({ endsInMs: DAY, viewer: { blockers: [blockers.ownLot] } }),
        },
        {
          id: 'staff',
          title: 'Staff account',
          note: 'Accounts that work for the auction house never bid.',
          auction: lot({ endsInMs: DAY, viewer: { blockers: [blockers.staff] } }),
        },
      ],
    },
    {
      id: 'connection',
      title: 'When the connection is not live',
      lead: 'The panel says, in words, how current its figures are. These three reach their state a few seconds after the page loads.',
      specimens: [
        {
          id: 'reconnecting',
          title: 'Reconnecting',
          note: 'The event stream refuses the connection and the next attempt is some way off.',
          auction: lot({ endsInMs: DAY, stream: 'refused' }),
          timings: { reconnectDelaysMs: [600_000] },
        },
        {
          id: 'polling',
          title: 'Polling',
          note: 'The stream is unavailable, so the state is fetched every few seconds instead.',
          auction: lot({ endsInMs: DAY, stream: 'refused' }),
          timings: { reconnectDelaysMs: [] },
        },
        {
          id: 'stale',
          title: 'Stale',
          note: 'The stream connected and then went silent, and polling gets no answer either.',
          auction: lot({ endsInMs: DAY, stream: 'silent', stateUnavailable: true }),
          timings: { heartbeatIntervalMs: 1_000, pollIntervalMs: 1_000 },
        },
      ],
    },
  ];
}

/** The auction of the walkthrough: Lot 024 as the acceptance example describes it. */
export function walkthroughAuction(now: number): SimulatedAuction {
  return simulatedLot024({
    now,
    endsInMs: Math.ceil((now + DAY) / HOUR) * HOUR - now,
    // The first review asks for the buyer terms, as a first bid on a real lot would.
    viewer: { termsAccepted: false },
    closeDelayMs: 5_000,
  });
}
