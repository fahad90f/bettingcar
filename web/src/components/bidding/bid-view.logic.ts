/*
 * What the bidding panel says, worked out from the public state of the auction and
 * the caller's own standing. Everything here is a pure function of data the server
 * sent; nothing is predicted. In particular a result ("Sold", "You won") exists only
 * once `auctionOutcome` finds one in a terminal state.
 */
import type { StatusTone } from '@/components/ui/status-label';
import type { Schema } from '@/lib/api/types';
import {
  formatCount,
  formatDateTime,
  formatDuration,
  formatMoney,
  formatTime,
  type Money,
} from '@/lib/format';
import { routes, safeNextPath, signInPath, withNextPath } from '@/lib/routes';
import {
  auctionOutcome,
  type AuctionOutcome,
  type AuctionPhase,
  type AuctionState,
  type ConnectionStatus,
  type ExtensionNotice,
} from './auction-live.logic';

export type MyAuctionStatus = Schema<'MyAuctionStatus'>;
export type BidBlocker = Schema<'BidBlocker'>;
export type TermsDocumentRef = Schema<'TermsDocumentRef'>;

export interface StatusWords {
  tone: StatusTone;
  label: string;
}

/* --- The caller ---------------------------------------------------------------------- */

/** Who is looking: a visitor without a session, or a signed-in account. */
export type Viewer =
  | { kind: 'visitor' }
  /** `standing` is null until GET /v1/auctions/{auction_id}/me has answered. */
  | { kind: 'member'; standing: MyAuctionStatus | null };

export interface Standing {
  signedIn: boolean;
  /** False while a signed-in caller's standing is still being loaded. */
  known: boolean;
  alias: string | null;
  leading: boolean;
  outbid: boolean;
  highestBid: Money | null;
  bidLimit: Money | null;
  blockers: readonly BidBlocker[];
  termsAccepted: boolean;
}

/**
 * The caller's standing against the state being shown. With an alias the standing
 * follows the public state directly (`leader_alias`), so it can never disagree with
 * the price beside it; without one the server's own flags are used.
 */
export function resolveStanding(viewer: Viewer, auction: AuctionState): Standing {
  if (viewer.kind === 'visitor' || !viewer.standing) {
    return {
      signedIn: viewer.kind === 'member',
      known: viewer.kind === 'visitor',
      alias: null,
      leading: false,
      outbid: false,
      highestBid: null,
      bidLimit: null,
      blockers: [],
      termsAccepted: false,
    };
  }
  const { standing } = viewer;
  const alias = standing.my_alias;
  const leading = alias ? auction.leader_alias === alias : standing.is_leading;
  const outbid = alias ? auction.leader_alias !== alias : standing.is_outbid;
  return {
    signedIn: true,
    known: true,
    alias,
    leading,
    outbid,
    highestBid: standing.my_highest_bid,
    bidLimit: standing.bid_limit,
    blockers: standing.blockers,
    termsAccepted: standing.terms.accepted,
  };
}

/* --- What stands between the caller and a bid ---------------------------------------- */

/** One thing to do before bidding, with the single place to do it. */
export interface NextStep {
  code: string;
  /** The reason, in words. */
  message: string;
  /** A second sentence when the reason alone leaves a question open. */
  detail: string | null;
  action: { label: string; href: string } | null;
}

interface StepCopy {
  detail: string | null;
  action: { label: string; path: string } | null;
}

const STEP_COPY: Record<Schema<'BidBlockerCode'>, StepCopy> = {
  email_unverified: {
    detail: 'We sent a link when you signed up. You can ask for a new one.',
    action: { label: 'Verify email address', path: routes.verifyEmail },
  },
  phone_unverified: {
    detail: 'We send a code by text message. It takes about a minute.',
    action: { label: 'Verify mobile number', path: routes.verifyContact },
  },
  bidder_approval_required: {
    detail: 'We check who you are before your first bid.',
    action: { label: 'Apply for bidder approval', path: routes.accountBidderApproval },
  },
  bidder_approval_pending: {
    detail: 'Your application is with our team. We will email you when it is decided.',
    action: { label: 'View your application', path: routes.accountBidderApproval },
  },
  bidder_approval_rejected: {
    detail: 'You can read the reason and apply again.',
    action: { label: 'Review your application', path: routes.accountBidderApproval },
  },
  bidder_approval_suspended: {
    detail: 'Our support team can tell you why and what happens next.',
    action: { label: 'Contact support', path: routes.helpContact },
  },
  own_lot: { detail: 'Sellers cannot bid on their own lots.', action: null },
  seller_team: { detail: "Members of the seller's team cannot bid on this lot.", action: null },
  staff_account: { detail: 'Accounts that work for the auction house cannot bid.', action: null },
  auction_not_open: { detail: null, action: null },
  deposit_required: { detail: null, action: null },
};

/**
 * Turns the server's blockers into steps. The reason is the server's own sentence;
 * the link is built from the route table and returns to `returnTo` (this lot) when
 * the step is done. A blocker the server says cannot be resolved has no link.
 */
export function nextSteps(blockers: readonly BidBlocker[], returnTo: string): NextStep[] {
  return blockers.map((blocker) => {
    const copy: StepCopy | undefined = STEP_COPY[blocker.code];
    let action: NextStep['action'] = null;
    if (copy?.action) {
      action = { label: copy.action.label, href: withNextPath(copy.action.path, returnTo) };
    } else if (blocker.action_path) {
      // A code this version does not know: follow the server's path if it is one of ours.
      const path = safeNextPath(blocker.action_path, '');
      if (path) action = { label: 'Resolve this', href: withNextPath(path, returnTo) };
    }
    return {
      code: blocker.code,
      message: blocker.message,
      detail: copy?.detail ?? null,
      action,
    };
  });
}

/** The one step for a visitor: sign in, and come back to this lot. */
export function signInStep(returnTo: string): NextStep {
  return {
    code: 'sign_in',
    message: 'You need an account to bid.',
    detail: 'Sign in, or create an account from the sign-in page. You come back to this lot.',
    action: { label: 'Sign in to bid', href: signInPath(returnTo) },
  };
}

/* --- Facts ----------------------------------------------------------------------------- */

/** The state of the auction in a word or two. A result is named only when the server reported one. */
export function phaseWords(phase: AuctionPhase, auction?: AuctionState): StatusWords {
  const outcome = auction ? auctionOutcome(auction) : null;
  if (outcome) {
    switch (outcome.result) {
      case 'sold':
        return { tone: 'inactive', label: 'Sold' };
      case 'cancelled':
        return { tone: 'inactive', label: 'Cancelled' };
      default:
        return { tone: 'inactive', label: 'Not sold' };
    }
  }
  switch (phase) {
    case 'upcoming':
      return { tone: 'neutral', label: 'Upcoming' };
    case 'live':
      return { tone: 'positive', label: 'Live' };
    case 'confirming':
      return { tone: 'neutral', label: 'Confirming result' };
    case 'closed':
      return { tone: 'inactive', label: 'Closed' };
    case 'cancelled':
      return { tone: 'inactive', label: 'Cancelled' };
  }
}

/**
 * Whether the confidential reserve has been reached, in words. Before the first bid
 * there is nothing to have met it, so the lot is simply said to have one.
 */
export function reserveWords(status: Schema<'ReserveStatus'>, bidCount = 1): StatusWords {
  switch (status) {
    case 'no_reserve':
      return { tone: 'neutral', label: 'No reserve' };
    case 'reserve_met':
      return { tone: 'positive', label: 'Reserve met' };
    case 'reserve_not_met':
      return { tone: 'neutral', label: bidCount === 0 ? 'Has a reserve' : 'Reserve not met' };
  }
}

export interface PriceHeadline {
  /** What the amount is. Never "Sold for" unless the server reported a sale. */
  label: string;
  amount: Money | null;
  /** Shown in place of an amount when there is none. */
  fallback: string;
}

/** The one large figure of the panel, and what it is. */
export function priceHeadline(auction: AuctionState, phase: AuctionPhase): PriceHeadline {
  const outcome = auctionOutcome(auction);
  if (outcome) {
    switch (outcome.result) {
      case 'sold':
        return { label: 'Sold for', amount: outcome.salePrice, fallback: '' };
      case 'unsold_reserve_not_met':
      case 'cancelled':
        return outcome.finalOffer
          ? { label: 'Final offer', amount: outcome.finalOffer, fallback: '' }
          : { label: 'Bids', amount: null, fallback: 'No bids' };
      case 'unsold_no_bids':
        return { label: 'Bids', amount: null, fallback: 'No bids' };
    }
  }
  if (!auction.current_bid) {
    return { label: 'Opening bid', amount: auction.opening_bid, fallback: '' };
  }
  return {
    label: phase === 'confirming' ? 'Highest bid' : 'Current bid',
    amount: auction.current_bid,
    fallback: '',
  };
}

/** "14 bids", "1 bid", "No bids yet". */
export function bidCountWords(auction: AuctionState): string {
  return auction.bid_count === 0 ? 'No bids yet' : formatCount(auction.bid_count, 'bid');
}

/** Why the next minimum is what it is. */
export function minimumNote(auction: AuctionState): string {
  return auction.current_bid
    ? `The current bid plus the ${formatMoney(auction.increment)} increment`
    : 'The opening bid';
}

/** The extension rule of this auction in one sentence. */
export function extensionRule(auction: AuctionState): string {
  const window = formatDuration(auction.extension_window_seconds * 1000);
  const extension = formatDuration(auction.extension_seconds * 1000);
  return `A bid in the last ${window} moves the close to ${extension} after that bid.`;
}

/** True when a time does not fall on a whole minute, as an extended deadline usually does not. */
export function hasSeconds(instant: string): boolean {
  return new Date(instant).getUTCSeconds() !== 0;
}

/** A deadline as exactly as it needs to be said: seconds only when there are any. */
export function exactDateTime(instant: string): string {
  return formatDateTime(instant, { seconds: hasSeconds(instant) });
}

/** What the screen reader hears for the countdown: the fixed deadline, never the ticking digits. */
export function countdownLabel(auction: AuctionState): string {
  return `Closes ${exactDateTime(auction.ends_at)}`;
}

/**
 * The connection in words, when it is anything other than live. `lastConfirmedAt` is
 * the server time of the last message or answer, shown when the figures may be old.
 */
export function connectionWords(
  status: ConnectionStatus,
  lastConfirmedAt?: number | null,
): { tone: StatusTone; label: string; detail: string } | null {
  switch (status) {
    case 'live':
      return null;
    case 'reconnecting':
      return {
        tone: 'neutral',
        label: 'Reconnecting',
        detail: 'Live updates were interrupted. We are reconnecting.',
      };
    case 'polling':
      return {
        tone: 'neutral',
        label: 'Updating every few seconds',
        detail: 'Live updates are unavailable, so the figures refresh every few seconds.',
      };
    case 'stale':
      return {
        tone: 'attention',
        label: 'Connection lost',
        detail: lastConfirmedAt
          ? `These figures were last confirmed at ${formatTime(lastConfirmedAt, { seconds: true })} and may be out of date. We are trying to reconnect.`
          : 'These figures may be out of date. We are trying to reconnect.',
      };
  }
}

/* --- The caller's situation ---------------------------------------------------------- */

/** What the panel offers below the facts. */
export type PanelMode =
  /** A result from the server. */
  | { kind: 'outcome'; outcome: AuctionOutcome; won: boolean; lost: boolean }
  /** The deadline has passed and the server has not reported the result. */
  | { kind: 'confirming' }
  | { kind: 'upcoming' }
  /** The caller holds the highest bid and cannot outbid themselves. */
  | { kind: 'leading' }
  /** The caller may enter an amount. */
  | { kind: 'entry' }
  /** Something stands in the way. */
  | { kind: 'blocked' }
  /** A signed-in caller whose standing has not arrived yet. */
  | { kind: 'loading' };

export function panelMode(
  auction: AuctionState,
  phase: AuctionPhase,
  standing: Standing,
): PanelMode {
  const outcome = auctionOutcome(auction);
  if (outcome) {
    const sold = outcome.result === 'sold';
    return {
      kind: 'outcome',
      outcome,
      won: sold && standing.alias !== null && outcome.winnerAlias === standing.alias,
      lost: sold && standing.alias !== null && outcome.winnerAlias !== standing.alias,
    };
  }
  // A terminal phase without a readable result still ends bidding.
  if (phase === 'closed' || phase === 'cancelled' || phase === 'confirming') {
    return { kind: 'confirming' };
  }
  if (phase === 'upcoming') return { kind: 'upcoming' };
  if (!standing.signedIn) return { kind: 'blocked' };
  if (!standing.known) return { kind: 'loading' };
  if (standing.leading) return { kind: 'leading' };
  return actionableBlockers(standing.blockers).length > 0 ? { kind: 'blocked' } : { kind: 'entry' };
}

/**
 * `auction_not_open` only repeats what the phase already says, and the phase shown
 * can be a moment ahead of the standing last fetched. It is never listed as a step.
 */
export function actionableBlockers(blockers: readonly BidBlocker[]): BidBlocker[] {
  return blockers.filter((blocker) => blocker.code !== 'auction_not_open');
}

export interface StandingWords extends StatusWords {
  detail: string;
}

/** The caller's own position, when they have one: leading, outbid, won, not won. */
export function standingWords(
  auction: AuctionState,
  phase: AuctionPhase,
  standing: Standing,
): StandingWords | null {
  if (!standing.alias) return null;
  const mine = standing.highestBid ? formatMoney(standing.highestBid) : null;
  const outcome = auctionOutcome(auction);

  if (outcome) {
    if (outcome.result === 'sold') {
      return outcome.winnerAlias === standing.alias
        ? {
            tone: 'positive',
            label: 'You won this lot',
            detail: `Your bid of ${formatMoney(outcome.salePrice)} was the highest. Payment and collection are arranged from your wins.`,
          }
        : {
            tone: 'inactive',
            label: 'You did not win this lot',
            detail: mine
              ? `Your highest bid was ${mine}. Nothing is owed.`
              : 'Another bidder made the highest bid. Nothing is owed.',
          };
    }
    if (outcome.result === 'unsold_reserve_not_met') {
      return {
        tone: 'inactive',
        label: standing.leading ? 'Your bid was the highest' : 'The lot was not sold',
        detail: 'The reserve was not met, so the lot was not sold. Nothing is owed.',
      };
    }
    return null;
  }

  if (phase === 'confirming') {
    return standing.leading
      ? {
          tone: 'neutral',
          label: 'You held the highest bid',
          detail: mine
            ? `Your bid of ${mine} was the highest when bidding ended.`
            : 'Your bid was the highest when bidding ended.',
        }
      : null;
  }
  if (phase !== 'live') return null;

  if (standing.leading) {
    const reserve =
      auction.reserve_status === 'reserve_not_met'
        ? ' The reserve has not been met, so the lot will not sell at this price.'
        : '';
    return {
      tone: 'positive',
      label: "You're leading",
      detail: `${mine ? `Your bid of ${mine} is the highest.` : 'Your bid is the highest.'}${reserve}`,
    };
  }
  if (standing.outbid) {
    return {
      tone: 'attention',
      label: "You've been outbid",
      detail: `${mine ? `Your highest bid is ${mine}. ` : ''}To lead again, bid ${formatMoney(auction.min_next_bid)} or more.`,
    };
  }
  return null;
}

/* --- Announcements --------------------------------------------------------------------- */

/** The few things that are spoken when they change. */
export interface AnnouncedView {
  phase: AuctionPhase;
  auction: AuctionState;
  extension: ExtensionNotice | null;
  standing: Pick<Standing, 'known' | 'alias' | 'leading' | 'outbid'>;
}

/**
 * The messages for a change from `previous` to `next`: being outbid, taking the lead,
 * an extension, the reserve being met, bidding ending and the result. A countdown
 * tick changes none of these, and neither does a bid between other people, so
 * neither says anything.
 */
export function liveAnnouncements(previous: AnnouncedView, next: AnnouncedView): string[] {
  const messages: string[] = [];
  const outcome = auctionOutcome(next.auction);

  if (outcome && !auctionOutcome(previous.auction)) {
    switch (outcome.result) {
      case 'sold':
        if (next.standing.alias && outcome.winnerAlias === next.standing.alias) {
          messages.push(
            `Bidding has closed. You won this lot at ${formatMoney(outcome.salePrice)}.`,
          );
        } else {
          messages.push(`Bidding has closed. Sold for ${formatMoney(outcome.salePrice)}.`);
        }
        break;
      case 'unsold_reserve_not_met':
        messages.push('Bidding has closed. The reserve was not met and the lot was not sold.');
        break;
      case 'unsold_no_bids':
        messages.push('Bidding has closed. There were no bids and the lot was not sold.');
        break;
      case 'cancelled':
        messages.push('This auction was cancelled.');
        break;
    }
    return messages;
  }
  if (outcome) return messages;

  if (next.extension && next.extension !== previous.extension) {
    messages.push(
      `Auction extended. It now closes at ${formatTime(next.extension.endsAt, { seconds: hasSeconds(next.extension.endsAt) })}.`,
    );
  }
  // A standing that has only just been loaded is part of the page, not a change to it.
  const standingChanged = previous.standing.known && next.standing.known;
  if (
    standingChanged &&
    next.standing.outbid &&
    !previous.standing.outbid &&
    next.phase === 'live'
  ) {
    messages.push(
      `You've been outbid. The current bid is ${next.auction.current_bid ? formatMoney(next.auction.current_bid) : 'higher than yours'}.`,
    );
  }
  if (
    standingChanged &&
    next.standing.leading &&
    !previous.standing.leading &&
    next.phase === 'live'
  ) {
    messages.push(
      next.auction.current_bid
        ? `You're leading at ${formatMoney(next.auction.current_bid)}.`
        : "You're leading.",
    );
  }
  if (
    next.auction.reserve_status === 'reserve_met' &&
    previous.auction.reserve_status === 'reserve_not_met'
  ) {
    messages.push('The reserve has been met.');
  }
  if (next.phase === 'confirming' && previous.phase !== 'confirming') {
    messages.push('Bidding has ended. Confirming result.');
  }
  return messages;
}
