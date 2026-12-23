import { describe, expect, it } from 'vitest';
import { amount, blockers, lot024State, standing } from '@/test/fixtures/bidding';
import type { AuctionState, ExtensionNotice } from './auction-live.logic';
import {
  actionableBlockers,
  bidCountWords,
  connectionWords,
  countdownLabel,
  exactDateTime,
  extensionRule,
  liveAnnouncements,
  minimumNote,
  nextSteps,
  panelMode,
  phaseWords,
  priceHeadline,
  reserveWords,
  resolveStanding,
  signInStep,
  standingWords,
  type AnnouncedView,
  type Viewer,
} from './bid-view.logic';

const LOT = '/lots/024-2022-honda-civic-rs';
const RETURN = 'next=%2Flots%2F024-2022-honda-civic-rs';

const visitor: Viewer = { kind: 'visitor' };
const member = (overrides: Parameters<typeof standing>[0] = {}): Viewer => ({
  kind: 'member',
  standing: standing(overrides),
});

/** Bidder 6 holds the highest bid at 8,475,000. */
const led = (overrides: Partial<AuctionState> = {}) =>
  lot024State({
    version: 18,
    current_bid: amount(8_475_000),
    bid_count: 15,
    min_next_bid: amount(8_500_000),
    leader_alias: 'Bidder 6',
    ...overrides,
  });

const closed = (overrides: Partial<AuctionState>) =>
  led({ status: 'closed', phase: 'closed', closed_at: '2026-12-24T13:00:01Z', ...overrides });

const sold = () => closed({ result: 'sold', final_amount: amount(8_475_000) });
const unsold = () =>
  closed({
    result: 'unsold_reserve_not_met',
    reserve_status: 'reserve_not_met',
    final_amount: amount(8_475_000),
  });

const bidder6 = member({
  my_alias: 'Bidder 6',
  is_leading: true,
  my_highest_bid: amount(8_475_000),
  my_bid_count: 1,
});

describe('resolveStanding', () => {
  it('knows nothing personal about a visitor', () => {
    const result = resolveStanding(visitor, lot024State());
    expect(result).toMatchObject({ signedIn: false, known: true, alias: null, leading: false });
  });

  it('is not yet known for a signed-in caller whose standing is still loading', () => {
    const result = resolveStanding({ kind: 'member', standing: null }, lot024State());
    expect(result).toMatchObject({ signedIn: true, known: false });
  });

  it('follows the state being shown once the caller has an alias', () => {
    // The standing was fetched while the caller led; the state says someone else leads now.
    const outbidNow = resolveStanding(bidder6, led({ version: 19, leader_alias: 'Bidder 3' }));
    expect(outbidNow).toMatchObject({ leading: false, outbid: true });
    // And the other way round: an old standing, a state in which the caller leads.
    const stale = member({ my_alias: 'Bidder 6', is_leading: false, is_outbid: true });
    expect(resolveStanding(stale, led())).toMatchObject({ leading: true, outbid: false });
  });

  it("uses the server's flags for a caller who has no alias yet", () => {
    expect(resolveStanding(member(), lot024State())).toMatchObject({
      alias: null,
      leading: false,
      outbid: false,
      termsAccepted: true,
    });
  });
});

describe('panelMode', () => {
  const mode = (viewer: Viewer, auction = lot024State(), phase = auction.phase) =>
    panelMode(auction, phase, resolveStanding(viewer, auction)).kind;

  it('offers the amount to an approved bidder', () => {
    expect(mode(member())).toBe('entry');
  });

  it('does not offer it to the bidder who is leading', () => {
    expect(mode(bidder6, led())).toBe('leading');
  });

  it('shows what stands in the way to a visitor and to a blocked account', () => {
    expect(mode(visitor)).toBe('blocked');
    expect(mode(member({ can_bid: false, blockers: [blockers.phone] }))).toBe('blocked');
  });

  it('waits for the standing of a signed-in caller', () => {
    expect(mode({ kind: 'member', standing: null })).toBe('loading');
  });

  it('offers nothing once the deadline has passed, and a result only when there is one', () => {
    expect(mode(bidder6, led(), 'confirming')).toBe('confirming');
    expect(mode(bidder6, sold())).toBe('outcome');
    // A closed state whose result cannot be read is still not open for bids.
    expect(mode(bidder6, closed({ result: null }))).toBe('confirming');
  });

  it('says who won only from a closed state', () => {
    const won = panelMode(sold(), 'closed', resolveStanding(bidder6, sold()));
    expect(won).toMatchObject({ kind: 'outcome', won: true, lost: false });
    const other = member({ my_alias: 'Bidder 2', is_outbid: true });
    const lost = panelMode(sold(), 'closed', resolveStanding(other, sold()));
    expect(lost).toMatchObject({ kind: 'outcome', won: false, lost: true });
    const nobody = panelMode(unsold(), 'closed', resolveStanding(bidder6, unsold()));
    expect(nobody).toMatchObject({ kind: 'outcome', won: false, lost: false });
  });

  it('leaves out the blocker that only repeats the phase', () => {
    const notOpen = {
      code: 'auction_not_open',
      message: 'Bidding is not open.',
      action_path: null,
    } as const;
    expect(actionableBlockers([notOpen, blockers.phone])).toEqual([blockers.phone]);
    expect(mode(member({ can_bid: false, blockers: [notOpen] }))).toBe('entry');
  });
});

describe('next steps', () => {
  it('sends a visitor to sign in and back to this lot', () => {
    const step = signInStep(LOT);
    expect(step.action).toEqual({ label: 'Sign in to bid', href: `/sign-in?${RETURN}` });
  });

  it("gives each blocker the server's reason, one link and a way back to the lot", () => {
    const steps = nextSteps([blockers.phone, blockers.email, blockers.approvalRequired], LOT);
    expect(steps.map((step) => step.message)).toEqual([
      'Verify your mobile number.',
      'Verify your email address.',
      'Complete bidder approval.',
    ]);
    expect(steps.map((step) => step.action)).toEqual([
      { label: 'Verify mobile number', href: `/verify/contact?${RETURN}` },
      { label: 'Verify email address', href: `/verify/email?${RETURN}` },
      { label: 'Apply for bidder approval', href: `/account/bidder-approval?${RETURN}` },
    ]);
  });

  it('shows where a pending application stands', () => {
    const [step] = nextSteps([blockers.approvalPending], LOT);
    expect(step?.action?.label).toBe('View your application');
    expect(step?.detail).toContain('We will email you');
  });

  it('offers no link where nothing can be resolved', () => {
    const steps = nextSteps([blockers.ownLot, blockers.staff], LOT);
    expect(steps.map((step) => step.action)).toEqual([null, null]);
    expect(steps[0]?.detail).toBe('Sellers cannot bid on their own lots.');
  });

  it('follows the path of a blocker it does not know only when it is a path on this site', () => {
    const unknown = (action_path: string | null) =>
      nextSteps(
        [{ code: 'deposit_required', message: 'A deposit is required.', action_path }],
        LOT,
      );
    expect(unknown('/account/deposit')[0]?.action?.href).toBe(`/account/deposit?${RETURN}`);
    expect(unknown('https://evil.example/pay')[0]?.action).toBeNull();
    expect(unknown(null)[0]?.action).toBeNull();
  });
});

describe('facts', () => {
  it('shows the current bid, or the opening bid before the first', () => {
    expect(priceHeadline(lot024State(), 'live')).toMatchObject({
      label: 'Current bid',
      amount: amount(8_450_000),
    });
    const fresh = lot024State({ current_bid: null, bid_count: 0, min_next_bid: amount(7_900_000) });
    expect(priceHeadline(fresh, 'live')).toMatchObject({
      label: 'Opening bid',
      amount: amount(7_900_000),
    });
  });

  it('calls it the highest bid, not a price, while the result is being confirmed', () => {
    expect(priceHeadline(led(), 'confirming').label).toBe('Highest bid');
  });

  it('says "Sold for" only for a sale the server reported', () => {
    expect(priceHeadline(sold(), 'closed')).toMatchObject({
      label: 'Sold for',
      amount: amount(8_475_000),
    });
    // Leading at zero with the reserve met is still not a sale.
    expect(priceHeadline(led(), 'confirming').label).not.toBe('Sold for');
  });

  it('labels the highest bid of an unsold or cancelled lot as a final offer', () => {
    expect(priceHeadline(unsold(), 'closed')).toMatchObject({
      label: 'Final offer',
      amount: amount(8_475_000),
    });
    const cancelled = led({
      status: 'cancelled',
      phase: 'cancelled',
      result: 'cancelled',
      final_amount: amount(8_475_000),
    });
    expect(priceHeadline(cancelled, 'cancelled').label).toBe('Final offer');
    const noBids = closed({ result: 'unsold_no_bids', final_amount: null });
    expect(priceHeadline(noBids, 'closed')).toMatchObject({ amount: null, fallback: 'No bids' });
  });

  it('names the phase, and the result once there is one', () => {
    expect(phaseWords('live', lot024State()).label).toBe('Live');
    expect(phaseWords('confirming', led()).label).toBe('Confirming result');
    expect(phaseWords('closed', sold()).label).toBe('Sold');
    expect(phaseWords('closed', unsold()).label).toBe('Not sold');
    expect(phaseWords('upcoming').label).toBe('Upcoming');
    expect(phaseWords('cancelled').label).toBe('Cancelled');
  });

  it('puts the reserve in words without ever having its value', () => {
    expect(reserveWords('reserve_met').label).toBe('Reserve met');
    expect(reserveWords('reserve_not_met').label).toBe('Reserve not met');
    expect(reserveWords('no_reserve').label).toBe('No reserve');
    // With no bids yet there is nothing that could have met it.
    expect(reserveWords('reserve_not_met', 0).label).toBe('Has a reserve');
    expect(reserveWords('reserve_not_met', 3).label).toBe('Reserve not met');
  });

  it('counts the bids and explains the next minimum', () => {
    expect(bidCountWords(lot024State())).toBe('14 bids');
    expect(bidCountWords(lot024State({ bid_count: 1 }))).toBe('1 bid');
    expect(bidCountWords(lot024State({ bid_count: 0 }))).toBe('No bids yet');
    expect(minimumNote(lot024State())).toBe('The current bid plus the PKR 25,000 increment');
    expect(minimumNote(lot024State({ current_bid: null }))).toBe('The opening bid');
  });

  it('states the extension rule in one sentence', () => {
    expect(extensionRule(lot024State())).toBe(
      'A bid in the last 2 minutes moves the close to 2 minutes after that bid.',
    );
  });

  it('gives the exact closing time, with seconds only when there are any', () => {
    expect(exactDateTime('2026-12-24T13:00:00Z')).toBe('Thu 24 Dec 2026, 18:00 PKT');
    expect(exactDateTime('2026-12-24T13:01:45Z')).toBe('Thu 24 Dec 2026, 18:01:45 PKT');
    expect(countdownLabel(lot024State())).toBe('Closes Thu 24 Dec 2026, 18:00 PKT');
  });

  it('says how current the figures are, in words, whenever the connection is not live', () => {
    expect(connectionWords('live')).toBeNull();
    expect(connectionWords('reconnecting')?.label).toBe('Reconnecting');
    expect(connectionWords('polling')?.detail).toContain('refresh every few seconds');
    const stale = connectionWords('stale', Date.parse('2026-12-23T11:02:36Z'));
    expect(stale).toMatchObject({ tone: 'attention', label: 'Connection lost' });
    expect(stale?.detail).toContain('last confirmed at 16:02:36 PKT');
    expect(stale?.detail).toContain('may be out of date');
  });
});

describe('standingWords', () => {
  const words = (viewer: Viewer, auction: AuctionState, phase = auction.phase) =>
    standingWords(auction, phase, resolveStanding(viewer, auction));

  it('says nothing to someone who has not bid', () => {
    expect(words(visitor, lot024State())).toBeNull();
    expect(words(member(), lot024State())).toBeNull();
  });

  it('tells the leader they are leading', () => {
    expect(words(bidder6, led())).toMatchObject({
      tone: 'positive',
      label: "You're leading",
      detail: 'Your bid of PKR 8,475,000 is the highest.',
    });
  });

  it('adds that the lot will not sell while the reserve is not met', () => {
    const detail = words(bidder6, led({ reserve_status: 'reserve_not_met' }))?.detail;
    expect(detail).toContain('The reserve has not been met');
  });

  it('tells an outbid bidder so, with what it takes to lead again', () => {
    const outbid = led({ version: 19, leader_alias: 'Bidder 3', min_next_bid: amount(8_525_000) });
    expect(words(bidder6, outbid)).toMatchObject({
      tone: 'attention',
      label: "You've been outbid",
      detail: 'Your highest bid is PKR 8,475,000. To lead again, bid PKR 8,525,000 or more.',
    });
  });

  it('does not call the leader at zero a winner', () => {
    const atZero = words(bidder6, led(), 'confirming');
    expect(atZero?.label).toBe('You held the highest bid');
    expect(atZero?.label).not.toMatch(/won/i);
  });

  it('says "You won this lot" only from a closed, sold state', () => {
    expect(words(bidder6, sold())?.label).toBe('You won this lot');
    const other = member({ my_alias: 'Bidder 2', my_highest_bid: amount(8_400_000) });
    expect(words(other, sold())).toMatchObject({
      label: 'You did not win this lot',
      detail: 'Your highest bid was PKR 8,400,000. Nothing is owed.',
    });
  });

  it('does not tell the highest bidder of an unsold lot that they won', () => {
    const result = words(bidder6, unsold());
    expect(result?.label).toBe('Your bid was the highest');
    expect(result?.detail).toContain('not sold');
  });
});

describe('liveAnnouncements', () => {
  const view = (
    auction: AuctionState,
    viewer: Viewer,
    overrides: Partial<AnnouncedView> = {},
  ): AnnouncedView => ({
    phase: auction.phase,
    auction,
    extension: null,
    standing: resolveStanding(viewer, auction),
    ...overrides,
  });
  const rivalLeads = () =>
    led({
      version: 19,
      current_bid: amount(8_500_000),
      bid_count: 16,
      min_next_bid: amount(8_525_000),
      leader_alias: 'Bidder 3',
    });

  it('says nothing when nothing changed, which is what every tick is', () => {
    const same = view(led(), bidder6);
    expect(liveAnnouncements(same, same)).toEqual([]);
    expect(liveAnnouncements(same, { ...same })).toEqual([]);
  });

  it('says nothing about a bid between other people to someone who is not involved', () => {
    expect(liveAnnouncements(view(lot024State(), visitor), view(led(), visitor))).toEqual([]);
    expect(liveAnnouncements(view(lot024State(), member()), view(led(), member()))).toEqual([]);
  });

  it('tells the leader when they are outbid, once', () => {
    const before = view(led(), bidder6);
    const after = view(rivalLeads(), bidder6);
    expect(liveAnnouncements(before, after)).toEqual([
      "You've been outbid. The current bid is PKR 8,500,000.",
    ]);
    // A further bid by someone else is not a second outbidding.
    const further = view({ ...rivalLeads(), version: 20, leader_alias: 'Bidder 5' }, bidder6);
    expect(liveAnnouncements(after, further)).toEqual([]);
  });

  it('tells a bidder when they take the lead', () => {
    const outbid = member({ my_alias: 'Bidder 6', is_outbid: true });
    expect(liveAnnouncements(view(lot024State(), outbid), view(led(), outbid))).toEqual([
      "You're leading at PKR 8,475,000.",
    ]);
  });

  it('does not announce a standing that has only just been loaded', () => {
    const loading: Viewer = { kind: 'member', standing: null };
    expect(liveAnnouncements(view(led(), loading), view(led(), bidder6))).toEqual([]);
  });

  it('announces an extension to everyone, with the new closing time', () => {
    const extension: ExtensionNotice = {
      count: 1,
      previousEndsAt: '2026-12-24T13:00:00Z',
      endsAt: '2026-12-24T13:01:45Z',
    };
    const before = view(lot024State(), visitor);
    const after = view(led({ ends_at: extension.endsAt, extended: true }), visitor, { extension });
    expect(liveAnnouncements(before, after)).toEqual([
      'Auction extended. It now closes at 18:01:45 PKT.',
    ]);
    expect(liveAnnouncements(after, { ...after })).toEqual([]);
  });

  it('announces that the reserve has been met', () => {
    const below = lot024State({ reserve_status: 'reserve_not_met' });
    expect(liveAnnouncements(view(below, visitor), view(led(), visitor))).toEqual([
      'The reserve has been met.',
    ]);
  });

  it('announces the end of bidding as "Confirming result", not as a result', () => {
    const live = view(led(), bidder6);
    const atZero = view(led(), bidder6, { phase: 'confirming' });
    expect(liveAnnouncements(live, atZero)).toEqual(['Bidding has ended. Confirming result.']);
  });

  it('announces the result when the server reports it, and to the winner that they won', () => {
    const atZero = view(led(), bidder6, { phase: 'confirming' });
    expect(liveAnnouncements(atZero, view(sold(), bidder6))).toEqual([
      'Bidding has closed. You won this lot at PKR 8,475,000.',
    ]);
    expect(liveAnnouncements(view(led(), visitor), view(sold(), visitor))).toEqual([
      'Bidding has closed. Sold for PKR 8,475,000.',
    ]);
    expect(liveAnnouncements(view(led(), visitor), view(unsold(), visitor))).toEqual([
      'Bidding has closed. The reserve was not met and the lot was not sold.',
    ]);
    // Once announced, a closed auction has nothing more to say.
    expect(liveAnnouncements(view(sold(), bidder6), view(sold(), bidder6))).toEqual([]);
  });
});
