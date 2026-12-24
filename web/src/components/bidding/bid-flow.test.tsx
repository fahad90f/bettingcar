import { cleanup, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { priceBid, SIMULATED_PASSWORD } from '@/test/fake-auction-server';
import { blockers, lot024Estimate, UNMET_RESERVE, visitor } from '@/test/fixtures/bidding';
import { renderBidding, resetBidding, settle } from '@/test/bidding-harness';
import { BidBar } from './bid-bar';
import { BidPanel } from './bid-panel';

afterEach(() => {
  cleanup();
  resetBidding();
});

const FINAL = 'Place bid of PKR 8,475,000';

const amountField = () => screen.getByRole('textbox', { name: /your bid/i });
const minimumButton = () => screen.getByRole('button', { name: 'Use minimum' });
const reviewBid = () => screen.getByRole('button', { name: 'Review bid' });
const finalButton = (name = FINAL) => screen.findByRole('button', { name });
const dialog = () => screen.getByRole('dialog');

/** Use minimum, Review bid, and wait until the final button answers. */
async function openReview(harness: ReturnType<typeof renderBidding>, name = FINAL) {
  await harness.user.click(minimumButton());
  await harness.user.click(reviewBid());
  const button = await finalButton(name);
  await settle(60);
  return button;
}

describe('the acceptance example', () => {
  it('prices the next minimum with the figures of the contract', () => {
    // The fixture is the contract's own example; the simulated calculator agrees with it.
    expect(priceBid('8475000')).toEqual(lot024Estimate);
  });

  it('shows the current bid, the next minimum, the fee, the total and the excluded costs', async () => {
    renderBidding();
    const panel = within(screen.getByRole('region', { name: 'Bidding on Lot 024' }));

    expect(panel.getByText('Current bid')).toBeInTheDocument();
    expect(panel.getByText('PKR 8,450,000')).toBeInTheDocument();
    expect(panel.getByText('14 bids')).toBeInTheDocument();
    expect(panel.getByText('Reserve met')).toBeInTheDocument();
    expect(panel.getByText('Minimum PKR 8,475,000')).toBeInTheDocument();
    expect(panel.getByText('Opening bid').nextElementSibling).toHaveTextContent('PKR 7,900,000');
    expect(panel.getByText(/A bid in the last 2 minutes moves the close/)).toBeInTheDocument();

    // The cost of the minimum arrives from the fee calculator.
    expect(await panel.findByText('PKR 84,750')).toBeInTheDocument();
    expect(panel.getByText('PKR 8,559,750')).toBeInTheDocument();
    const excluded = panel.getByText('Not included in this total').parentElement as HTMLElement;
    expect(within(excluded).getByText(/^Transfer fee, token tax/)).toBeInTheDocument();
    expect(within(excluded).getByText('Insurance')).toBeInTheDocument();
  });

  it('reviews the vehicle, the lot, the exact bid, the fee, the total, the exclusions and the terms', async () => {
    const harness = renderBidding();
    const button = await openReview(harness);
    const review = within(dialog());

    expect(dialog()).toHaveAccessibleName('Review bid');
    expect(review.getByText('Lot 024')).toBeInTheDocument();
    expect(review.getByText('2022 Honda Civic RS')).toBeInTheDocument();
    expect(review.getByText('Lahore · 38,400 km')).toBeInTheDocument();
    expect(review.getByText('Your bid').nextElementSibling).toHaveTextContent('PKR 8,475,000');
    expect(review.getByText('Buyer fee').closest('div')).toHaveTextContent('PKR 84,750');
    expect(review.getByText('Total if you win').nextElementSibling).toHaveTextContent(
      'PKR 8,559,750',
    );
    const excluded = review.getByText('Not included in this total').parentElement as HTMLElement;
    expect(within(excluded).getByText(/^Transfer fee, token tax/)).toBeInTheDocument();
    expect(review.getByRole('link', { name: /Buyer Terms, version 0\.1-draft/ })).toHaveAttribute(
      'href',
      '/legal/buyer-terms/0.1-draft',
    );
    expect(review.getByText('Valid until')).toBeInTheDocument();

    expect(button).toHaveTextContent('Place bid of PKR 8,475,000');
  });

  it('places the bid with the final button and says the bidder is leading', async () => {
    const harness = renderBidding();
    await harness.user.click(await openReview(harness));

    expect(await screen.findByText('Your bid of PKR 8,475,000 was accepted')).toBeInTheDocument();
    expect(harness.bidRequests()).toHaveLength(1);
    await harness.user.click(screen.getByRole('button', { name: 'Done' }));

    const panel = within(screen.getByRole('region', { name: 'Bidding on Lot 024' }));
    expect(await panel.findByText("You're leading")).toBeInTheDocument();
    expect(panel.getByText('15 bids')).toBeInTheDocument();
    // The leader cannot outbid themselves, so nothing is offered.
    expect(screen.queryByRole('textbox', { name: /your bid/i })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Review bid' })).toBeNull();
  });
});

describe('no single interaction places a bid', () => {
  it('"Use minimum" only fills the field', async () => {
    const harness = renderBidding();
    await harness.user.click(minimumButton());

    expect(amountField()).toHaveValue('8,475,000');
    await settle();
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(harness.quoteRequests()).toBe(0);
    expect(harness.bidRequests()).toHaveLength(0);
  });

  it('Enter in the amount field opens the review; it does not bid', async () => {
    const harness = renderBidding();
    await harness.user.type(amountField(), '8475000{Enter}');

    expect(await finalButton()).toBeInTheDocument();
    await settle();
    expect(harness.quoteRequests()).toBe(1);
    expect(harness.bidRequests()).toHaveLength(0);
  });

  it('Enter held down after the review opens still does not bid', async () => {
    const harness = renderBidding();
    await harness.user.type(amountField(), '8475000{Enter}');
    await finalButton();
    await settle(80);
    await harness.user.keyboard('{Enter}{Enter}[Space]');
    await settle();
    expect(harness.bidRequests()).toHaveLength(0);
  });

  it('opening the review does not bid, and the final button is not focused', async () => {
    const harness = renderBidding();
    const button = await openReview(harness);

    expect(button).not.toHaveFocus();
    expect(dialog()).toHaveFocus();
    await settle();
    expect(harness.bidRequests()).toHaveLength(0);
  });

  it('a double click on "Review bid" asks for one review and places nothing', async () => {
    const harness = renderBidding();
    await harness.user.click(minimumButton());
    await harness.user.dblClick(reviewBid());

    await finalButton();
    await settle();
    expect(harness.quoteRequests()).toBe(1);
    expect(harness.bidRequests()).toHaveLength(0);
  });

  it('the final button does not answer in the moment after it appears', async () => {
    const harness = renderBidding({ timings: { armDelayMs: 500 } });
    await harness.user.click(minimumButton());
    await harness.user.click(reviewBid());
    // The second half of a double tap on "Review bid" lands here.
    await harness.user.click(await finalButton());
    await settle();
    expect(harness.bidRequests()).toHaveLength(0);
    expect(screen.queryByText(/was accepted/)).toBeNull();

    // Once it has been on screen for a moment, it works.
    await settle(450);
    await harness.user.click(await finalButton());
    expect(await screen.findByText('Your bid of PKR 8,475,000 was accepted')).toBeInTheDocument();
    expect(harness.bidRequests()).toHaveLength(1);
  });

  it('the bar opens the amount, not a bid, and "Review bid" there opens the review', async () => {
    const harness = renderBidding({ ui: <BidBar /> });
    const bar = within(screen.getByRole('region', { name: 'Bid on this lot' }));
    await harness.user.click(bar.getByRole('button', { name: 'Review bid' }));

    expect(dialog()).toHaveAccessibleName('Your bid on Lot 024');
    await waitFor(() => expect(amountField()).toHaveFocus());
    await settle();
    expect(harness.quoteRequests()).toBe(0);
    expect(harness.bidRequests()).toHaveLength(0);

    await harness.user.click(within(dialog()).getByRole('button', { name: 'Use minimum' }));
    await harness.user.click(within(dialog()).getByRole('button', { name: 'Review bid' }));
    await finalButton();
    await settle();
    expect(harness.bidRequests()).toHaveLength(0);
  });

  it('an amount below the minimum opens nothing and says what to enter', async () => {
    const harness = renderBidding();
    await harness.user.type(amountField(), '8400000');
    await harness.user.click(reviewBid());

    expect(amountField()).toBeInvalid();
    expect(amountField()).toHaveAccessibleDescription(/Enter PKR 8,475,000 or more/);
    await settle();
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(harness.quoteRequests()).toBe(0);
  });

  it('only the final button places a bid, and once, even when clicked twice quickly', async () => {
    const harness = renderBidding();
    await harness.user.dblClick(await openReview(harness));

    expect(await screen.findByText('Your bid of PKR 8,475,000 was accepted')).toBeInTheDocument();
    await settle();
    const requests = harness.bidRequests();
    expect(requests).toHaveLength(1);
    expect(requests[0]?.idempotencyKey?.length).toBeGreaterThanOrEqual(16);
    expect(harness.server.bidsOf(harness.auctionId)).toHaveLength(15);
  });
});

describe('the buyer terms', () => {
  it('asks for an explicit acceptance before the review when they have not been accepted', async () => {
    const harness = renderBidding({ viewer: { termsAccepted: false } });
    await harness.user.click(minimumButton());
    await harness.user.click(reviewBid());

    expect(dialog()).toHaveAccessibleName('Accept the buyer terms');
    expect(
      within(dialog()).getByRole('link', { name: /Read the Buyer Terms, version 0\.1-draft/ }),
    ).toHaveAttribute('href', '/legal/buyer-terms/0.1-draft');
    expect(harness.quoteRequests()).toBe(0);

    // Continuing without ticking the box is refused in words.
    await harness.user.click(screen.getByRole('button', { name: 'Accept and continue' }));
    expect(screen.getByText('Tick the box to accept the terms')).toBeInTheDocument();
    expect(harness.quoteRequests()).toBe(0);

    await harness.user.click(
      screen.getByRole('checkbox', { name: /I have read and accept the Buyer Terms/ }),
    );
    await harness.user.click(screen.getByRole('button', { name: 'Accept and continue' }));
    expect(await finalButton()).toBeInTheDocument();
    expect(harness.bidRequests()).toHaveLength(0);
  });

  it('shows the acceptance step when the quote itself says acceptance is needed', async () => {
    // The page believes the terms were accepted; the server knows better.
    const harness = renderBidding();
    harness.server.setViewer(harness.auctionId, { termsAccepted: false });
    await harness.user.click(minimumButton());
    await harness.user.click(reviewBid());

    await waitFor(() => expect(dialog()).toHaveAccessibleName('Accept the buyer terms'));
    expect(harness.quoteRequests()).toBe(1);
    expect(screen.queryByRole('button', { name: /^Place bid of/ })).toBeNull();
  });
});

describe('a high bid', () => {
  const HIGH = '10,000,000';

  async function askForReview(options: Parameters<typeof renderBidding>[0] = {}) {
    const harness = renderBidding({ viewer: { verified: false }, ...options });
    await harness.user.type(amountField(), HIGH);
    await harness.user.click(reviewBid());
    await screen.findByRole('dialog', { name: 'Confirm it is you' });
    return harness;
  }

  it('asks who is bidding before the costs are shown, and still needs the final button', async () => {
    const harness = await askForReview();
    expect(dialog()).toHaveAccessibleDescription(/nothing has been placed/);
    expect(screen.queryByRole('button', { name: /^Place bid of/ })).toBeNull();

    await harness.user.type(screen.getByLabelText('Password'), 'not my password');
    await harness.user.click(screen.getByRole('button', { name: 'Confirm' }));
    expect(await screen.findByText('The password is not correct.')).toBeInTheDocument();
    expect(harness.quoteRequests()).toBe(1);

    await harness.user.clear(screen.getByLabelText('Password'));
    await harness.user.type(screen.getByLabelText('Password'), SIMULATED_PASSWORD);
    await harness.user.click(screen.getByRole('button', { name: 'Confirm' }));
    const place = await finalButton(`Place bid of PKR ${HIGH}`);
    expect(harness.quoteRequests()).toBe(2);
    expect(harness.bidRequests()).toHaveLength(0);

    await settle(60);
    await harness.user.click(place);
    expect(await screen.findByRole('dialog', { name: 'Bid accepted' })).toBeInTheDocument();
    expect(harness.bidRequests()).toHaveLength(1);
  });

  it('keeps the amount and places nothing when the person changes their mind', async () => {
    const harness = await askForReview();
    await harness.user.click(screen.getByRole('button', { name: 'Cancel' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(amountField()).toHaveValue(HIGH);
    expect(harness.bidRequests()).toHaveLength(0);
  });

  it('stops asking when bidding ends in the meantime', async () => {
    const harness = await askForReview({ endsInMs: 1_200, timings: { pollIntervalMs: 100 } });
    expect(
      await screen.findByRole('dialog', { name: 'Bidding has closed' }, { timeout: 3_000 }),
    ).toBeInTheDocument();
    expect(screen.queryByLabelText('Password')).toBeNull();
    expect(harness.bidRequests()).toHaveLength(0);
  });
});

describe('a stale minimum', () => {
  it('keeps the amount, explains the change and requires a fresh review and confirmation', async () => {
    const harness = renderBidding();
    const button = await openReview(harness);
    harness.server.armRivalBeforeNextBid(harness.auctionId);
    await harness.user.click(button);

    const notice = await screen.findByRole('status');
    expect(notice).toHaveTextContent('Your bid was not placed');
    expect(notice).toHaveTextContent('Another bid arrived. The minimum is now PKR 8,500,000.');
    expect(notice).toHaveTextContent('Your amount of PKR 8,475,000 is below it.');

    // The amount is exactly what was entered: not raised, not cleared.
    const field = within(dialog()).getByRole('textbox', { name: /your bid/i });
    expect(field).toHaveValue('8,475,000');
    expect(screen.queryByRole('button', { name: /^Place bid of/ })).toBeNull();
    await settle();
    expect(harness.bidRequests()).toHaveLength(1);

    // Asking for a review of the kept amount is refused: it is below the minimum now.
    await harness.user.click(within(dialog()).getByRole('button', { name: 'Review bid' }));
    expect(field).toHaveAccessibleDescription(/Enter PKR 8,500,000 or more/);
    await settle();
    expect(harness.quoteRequests()).toBe(1);
    expect(harness.bidRequests()).toHaveLength(1);

    // The person changes it, reviews again and confirms again: a second bid, a second key.
    await harness.user.clear(field);
    await harness.user.type(field, '8500000');
    await harness.user.click(within(dialog()).getByRole('button', { name: 'Review bid' }));
    const again = await finalButton('Place bid of PKR 8,500,000');
    await settle(60);
    expect(harness.bidRequests()).toHaveLength(1);
    await harness.user.click(again);

    expect(await screen.findByText('Your bid of PKR 8,500,000 was accepted')).toBeInTheDocument();
    const requests = harness.bidRequests();
    expect(requests).toHaveLength(2);
    expect(requests[1]?.idempotencyKey).not.toBe(requests[0]?.idempotencyKey);
  });

  it('interrupts the review when another bid arrives while it is open', async () => {
    const harness = renderBidding();
    await openReview(harness);
    harness.server.rivalBid(harness.auctionId);

    const notice = await screen.findByRole('status');
    expect(notice).toHaveTextContent('Nothing has been placed');
    expect(notice).toHaveTextContent('Another bid arrived. The minimum is now PKR 8,500,000.');
    expect(screen.queryByRole('button', { name: /^Place bid of/ })).toBeNull();
    expect(within(dialog()).getByRole('textbox', { name: /your bid/i })).toHaveValue('8,475,000');
    await settle();
    expect(harness.bidRequests()).toHaveLength(0);
  });

  it('still requires a new review when the kept amount is above the new minimum', async () => {
    const harness = renderBidding();
    await harness.user.type(amountField(), '8600000');
    await harness.user.click(reviewBid());
    const button = await finalButton('Place bid of PKR 8,600,000');
    await settle(60);
    harness.server.armRivalBeforeNextBid(harness.auctionId);
    await harness.user.click(button);

    const notice = await screen.findByRole('status');
    expect(notice).toHaveTextContent('Your amount of PKR 8,600,000 still meets it.');
    await settle();
    // Not resubmitted on the person's behalf.
    expect(harness.bidRequests()).toHaveLength(1);
    expect(harness.server.stateOf(harness.auctionId).leader_alias).not.toBe('Bidder 6');

    // A new review of the same amount, and a new confirmation.
    await harness.user.click(within(dialog()).getByRole('button', { name: 'Review bid' }));
    const again = await finalButton('Place bid of PKR 8,600,000');
    await settle(60);
    expect(harness.bidRequests()).toHaveLength(1);
    await harness.user.click(again);
    expect(await screen.findByText('Your bid of PKR 8,600,000 was accepted')).toBeInTheDocument();
    expect(harness.bidRequests()).toHaveLength(2);
  });
});

describe('a lost response', () => {
  it('asks for the stored outcome under the same key and shows an accepted bid once', async () => {
    const harness = renderBidding();
    const button = await openReview(harness);
    harness.server.failNextBid(harness.auctionId, 'lose_response');
    await harness.user.click(button);

    expect(await screen.findByText('Your bid of PKR 8,475,000 was accepted')).toBeInTheDocument();
    const [bid] = harness.bidRequests();
    expect(harness.bidRequests()).toHaveLength(1);
    expect(harness.commandLookups()).toEqual([bid?.idempotencyKey]);
    expect(screen.getAllByText('Your bid of PKR 8,475,000 was accepted')).toHaveLength(1);
    await settle();
    expect(harness.bidRequests()).toHaveLength(1);
    expect(harness.server.bidsOf(harness.auctionId)).toHaveLength(15);
  });

  it('says plainly what it is doing while it asks', async () => {
    const harness = renderBidding({ timings: { lookupRetryDelaysMs: [20, 20] } });
    const button = await openReview(harness);
    harness.server.failNextBid(harness.auctionId, 'lose_response');
    harness.server.setLatency(150);
    await harness.user.click(button);

    expect(await screen.findByRole('dialog', { name: 'Checking your bid' })).toBeInTheDocument();
    expect(
      await screen.findByText(/We are asking the auction whether it was placed/),
    ).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /^Place bid of/ })).toBeNull();
    expect(await screen.findByText('Your bid of PKR 8,475,000 was accepted')).toBeInTheDocument();
  });

  it('shows a stored rejection once, with its explanation', async () => {
    const harness = renderBidding();
    const button = await openReview(harness);
    harness.server.armRivalBeforeNextBid(harness.auctionId);
    harness.server.failNextBid(harness.auctionId, 'lose_response');
    await harness.user.click(button);

    const change = await screen.findByText(
      'Another bid arrived. The minimum is now PKR 8,500,000.',
    );
    expect(change.closest('[role="status"]')).toHaveTextContent('Your bid was not placed');
    expect(screen.getAllByText('Your bid was not placed')).toHaveLength(1);
    const [bid] = harness.bidRequests();
    expect(harness.commandLookups()).toEqual([bid?.idempotencyKey]);
    await settle();
    expect(harness.bidRequests()).toHaveLength(1);
  });

  it('says the bid never arrived when the server has no record, and sends it again only when asked', async () => {
    const harness = renderBidding();
    const button = await openReview(harness);
    harness.server.failNextBid(harness.auctionId, 'drop_request');
    await harness.user.click(button);

    expect(await screen.findByText('Your bid never reached the auction')).toBeInTheDocument();
    const [first] = harness.bidRequests();
    // Asked more than once: "not found" can also mean "not yet".
    expect(harness.commandLookups()).toEqual([
      first?.idempotencyKey,
      first?.idempotencyKey,
      first?.idempotencyKey,
    ]);
    await settle();
    expect(harness.bidRequests()).toHaveLength(1);
    expect(harness.server.bidsOf(harness.auctionId)).toHaveLength(14);

    // Sending again is the same confirmation: the same key.
    await harness.user.click(await finalButton());
    expect(await screen.findByText('Your bid of PKR 8,475,000 was accepted')).toBeInTheDocument();
    const requests = harness.bidRequests();
    expect(requests).toHaveLength(2);
    expect(requests[1]?.idempotencyKey).toBe(first?.idempotencyKey);
  });

  it('offers nothing new while the outcome is unknown, then settles it when asked again', async () => {
    const harness = renderBidding();
    const button = await openReview(harness);
    // The bid is decided, but the connection goes before the answer arrives and stays gone.
    harness.server.failNextBid(harness.auctionId, 'lose_connection');
    await harness.user.click(button);

    expect(
      await screen.findByText('We do not know yet whether your bid was placed'),
    ).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /^Place bid of/ })).toBeNull();

    // Behind the closed dialog the panel offers the check, not a new bid.
    await harness.user.click(
      screen.getAllByRole('button', { name: 'Close' }).at(-1) as HTMLElement,
    );
    const panel = within(screen.getByRole('region', { name: 'Bidding on Lot 024' }));
    expect(panel.getByText('We could not confirm your last bid')).toBeInTheDocument();
    expect(screen.queryByRole('textbox', { name: /your bid/i })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Review bid' })).toBeNull();
    expect(harness.bidRequests()).toHaveLength(1);

    harness.server.setOffline(false);
    await harness.user.click(panel.getByRole('button', { name: 'Check again' }));
    expect(await screen.findByText('Your bid of PKR 8,475,000 was accepted')).toBeInTheDocument();
    expect(harness.bidRequests()).toHaveLength(1);
    const keys = new Set(harness.commandLookups());
    expect([...keys]).toEqual([harness.bidRequests()[0]?.idempotencyKey]);
  });

  it('gives up waiting after the timeout and asks what happened', async () => {
    const harness = renderBidding({ timings: { placeBidTimeoutMs: 80 } });
    const button = await openReview(harness);
    harness.server.setLatency(400);
    await harness.user.click(button);
    await waitFor(() => expect(harness.commandLookups().length).toBeGreaterThan(0));
    harness.server.setLatency(0);

    // Abandoned in transit, so the server never saw it.
    expect(await screen.findByText('Your bid never reached the auction')).toBeInTheDocument();
    expect(harness.server.bidsOf(harness.auctionId)).toHaveLength(14);
  });
});

describe('other refusals', () => {
  it('gives a rate limit its retry time and keeps the amount', async () => {
    const harness = renderBidding();
    const button = await openReview(harness);
    harness.server.failNextBid(harness.auctionId, 'rate_limit');
    await harness.user.click(button);

    expect(
      await screen.findByRole('dialog', { name: 'Too many attempts in a short time' }),
    ).toBeInTheDocument();
    expect(screen.getByText(/You can try again in 30 seconds/)).toBeInTheDocument();
    await harness.user.click(screen.getByRole('button', { name: 'Review bid again' }));
    expect(within(dialog()).getByRole('textbox', { name: /your bid/i })).toHaveValue('8,475,000');
    expect(harness.bidRequests()).toHaveLength(1);
  });

  it('tells a bidder whose approval was withdrawn what stands in the way', async () => {
    const harness = renderBidding();
    const button = await openReview(harness);
    harness.server.setViewer(harness.auctionId, { blockers: [blockers.approvalPending] });
    await harness.user.click(button);

    expect(
      await screen.findByRole('dialog', { name: 'Your account cannot bid on this lot yet' }),
    ).toBeInTheDocument();
    expect(within(dialog()).getByRole('link', { name: 'View your application' })).toHaveAttribute(
      'href',
      '/account/bidder-approval?next=%2Flots%2F024-2022-honda-civic-rs',
    );
  });

  it('says the review could not be prepared when the auction cannot be reached', async () => {
    const harness = renderBidding();
    await harness.user.click(minimumButton());
    harness.server.setOffline(true);
    await harness.user.click(reviewBid());

    expect(
      await screen.findByRole('dialog', { name: 'We could not reach the auction' }),
    ).toBeInTheDocument();
    expect(screen.getByText(/Your bid has not been prepared or sent/)).toBeInTheDocument();
    expect(harness.bidRequests()).toHaveLength(0);
  });
});

describe('live costs', () => {
  const estimates = (harness: ReturnType<typeof renderBidding>) =>
    harness.server.countOf('POST', '/fees/buyer-estimate');

  it('prices the amount entered once typing pauses, with one request', async () => {
    const harness = renderBidding({ timings: { estimateDebounceMs: 150 } });
    const panel = within(screen.getByRole('region', { name: 'Bidding on Lot 024' }));
    await panel.findByText('PKR 84,750');
    expect(estimates(harness)).toBe(1);

    // 8,500,000 is a valid bid on the way to 85,000,000; only the amount left standing is priced.
    await harness.user.type(amountField(), '85000000');
    expect(await panel.findByText('PKR 850,000')).toBeInTheDocument();
    // "Your bid" labels the field and, below it, the first line of the costs.
    expect(panel.getAllByText('Your bid').at(-1)?.nextElementSibling).toHaveTextContent(
      'PKR 85,000,000',
    );
    expect(panel.getByText('PKR 85,850,000')).toBeInTheDocument();
    expect(estimates(harness)).toBe(2);
  });

  it('keeps showing the cost of the minimum while the amount is not yet a valid bid', async () => {
    const harness = renderBidding();
    const panel = within(screen.getByRole('region', { name: 'Bidding on Lot 024' }));
    await panel.findByText('PKR 84,750');
    await harness.user.type(amountField(), '84');

    await settle();
    expect(panel.getByText('Minimum bid').nextElementSibling).toHaveTextContent('PKR 8,475,000');
    expect(panel.getByText('PKR 8,559,750')).toBeInTheDocument();
    expect(estimates(harness)).toBe(1);
  });

  it('says so when the fees cannot be worked out, and keeps the last confirmed figures', async () => {
    const harness = renderBidding();
    const panel = within(screen.getByRole('region', { name: 'Bidding on Lot 024' }));
    await panel.findByText('PKR 84,750');

    harness.server.setOffline(true);
    await harness.user.type(amountField(), '8500000');
    expect(await panel.findByText(/We could not work out the fees just now/)).toBeInTheDocument();
    // The figures still shown say which bid they belong to; nothing is made up for the new one.
    expect(panel.getByText(/The figures below are for a bid of PKR 8,475,000/)).toBeInTheDocument();
    expect(panel.getByText('PKR 84,750')).toBeInTheDocument();
    expect(panel.queryByText('PKR 85,000')).toBeNull();

    harness.server.setOffline(false);
    await harness.user.click(panel.getByRole('button', { name: 'Try again' }));
    expect(await panel.findByText('PKR 85,000')).toBeInTheDocument();
    expect(panel.queryByText(/We could not work out the fees/)).toBeNull();
  });
});

describe('people who cannot bid yet', () => {
  it('shows a visitor the cost of the next minimum and the step to sign in', async () => {
    renderBidding({ viewer: visitor });
    const panel = within(screen.getByRole('region', { name: 'Bidding on Lot 024' }));

    expect(await panel.findByText('PKR 84,750')).toBeInTheDocument();
    expect(panel.getByText('Minimum bid').nextElementSibling).toHaveTextContent('PKR 8,475,000');
    expect(panel.getByText('PKR 8,559,750')).toBeInTheDocument();
    expect(panel.getByText(/^Transfer fee, token tax/)).toBeInTheDocument();

    expect(panel.getByRole('link', { name: 'Sign in to bid' })).toHaveAttribute(
      'href',
      '/sign-in?next=%2Flots%2F024-2022-honda-civic-rs',
    );
    expect(screen.queryByRole('textbox', { name: /your bid/i })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Review bid' })).toBeNull();
  });

  it('never asks the API for the standing of a visitor', async () => {
    const harness = renderBidding({ viewer: visitor });
    await settle();
    expect(harness.server.countOf('GET', '/me')).toBe(0);
  });

  it('lists each blocker with its next step and a way back to the lot', async () => {
    renderBidding({
      viewer: { blockers: [blockers.phone, blockers.approvalRequired] },
    });
    const panel = within(screen.getByRole('region', { name: 'Bidding on Lot 024' }));

    expect(panel.getByText('Before you can bid')).toBeInTheDocument();
    expect(panel.getByText('Verify your mobile number.')).toBeInTheDocument();
    expect(panel.getByRole('link', { name: 'Verify mobile number' })).toHaveAttribute(
      'href',
      '/verify/contact?next=%2Flots%2F024-2022-honda-civic-rs',
    );
    expect(panel.getByText('Complete bidder approval.')).toBeInTheDocument();
    expect(panel.getByRole('link', { name: 'Apply for bidder approval' })).toHaveAttribute(
      'href',
      '/account/bidder-approval?next=%2Flots%2F024-2022-honda-civic-rs',
    );
    expect(screen.queryByRole('button', { name: 'Review bid' })).toBeNull();
    // They still see what a bid would cost.
    expect(await panel.findByText('PKR 8,559,750')).toBeInTheDocument();
  });

  it.each([
    ['the seller of the lot', blockers.ownLot, 'Sellers cannot bid on their own lots.'],
    ['a staff account', blockers.staff, 'Accounts that work for the auction house cannot bid.'],
  ])('tells %s why, without a link that leads nowhere', (_, blocker, reason) => {
    renderBidding({ viewer: { blockers: [blocker] } });
    const panel = within(screen.getByRole('region', { name: 'Bidding on Lot 024' }));
    expect(panel.getByText(blocker.message)).toBeInTheDocument();
    expect(panel.getByText(reason)).toBeInTheDocument();
    expect(panel.queryByRole('link')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Review bid' })).toBeNull();
  });

  it('gives the bar the first step as its one action', () => {
    renderBidding({ ui: <BidBar />, viewer: { blockers: [blockers.phone] } });
    const bar = within(screen.getByRole('region', { name: 'Bid on this lot' }));
    expect(bar.getByRole('link', { name: 'Verify mobile number' })).toBeInTheDocument();
    expect(bar.queryByRole('button')).toBeNull();
  });

  it("refreshes the caller's standing when the version of the auction changes", async () => {
    const harness = renderBidding({ viewer: { alias: 'Bidder 2' } });
    const panel = within(screen.getByRole('region', { name: 'Bidding on Lot 024' }));
    expect(panel.getByText("You've been outbid")).toBeInTheDocument();
    await settle();
    // The page arrived with the standing for this version: nothing to ask yet.
    expect(harness.server.countOf('GET', '/me')).toBe(0);

    harness.server.rivalBid(harness.auctionId);
    await waitFor(() => expect(harness.server.countOf('GET', '/me')).toBe(1));
    // A burst of changes is one question, not one per change.
    harness.server.rivalBid(harness.auctionId, '8600000');
    harness.server.rivalBid(harness.auctionId, '8700000');
    await settle(500);
    expect(harness.server.countOf('GET', '/me')).toBe(2);
  });

  it('fetches the standing of a signed-in caller when the page did not bring it', async () => {
    const harness = renderBidding({ fetchStanding: true, viewer: { blockers: [blockers.phone] } });
    expect(await screen.findByText('Verify your mobile number.')).toBeInTheDocument();
    expect(harness.server.countOf('GET', '/me')).toBe(1);
  });
});

describe('live changes', () => {
  const asBidder6 = {
    viewer: { alias: 'Bidder 6' },
    bids: undefined,
  };

  it('tells the leader, in the panel and aloud, when they are outbid', async () => {
    const harness = renderBidding({ ...asBidder6, timings: { armDelayMs: 0 } });
    // Bidder 6 takes the lead with a bid of their own first.
    await harness.user.click(await openReview(harness));
    await screen.findByText('Your bid of PKR 8,475,000 was accepted');
    await harness.user.click(screen.getByRole('button', { name: 'Done' }));
    const panel = within(screen.getByRole('region', { name: 'Bidding on Lot 024' }));
    expect(await panel.findByText("You're leading")).toBeInTheDocument();

    harness.server.rivalBid(harness.auctionId);
    expect(await panel.findByText("You've been outbid")).toBeInTheDocument();
    expect(panel.getByText('PKR 8,500,000')).toBeInTheDocument();
    await waitFor(() =>
      expect(harness.announced()).toBe("You've been outbid. The current bid is PKR 8,500,000."),
    );
    // The amount entry is back, empty: nothing is carried over or raised.
    expect(amountField()).toHaveValue('');
  });

  it('shows a visitor the new price, and reads out only the latest of several', async () => {
    const harness = renderBidding({ viewer: visitor });
    const panel = within(screen.getByRole('region', { name: 'Bidding on Lot 024' }));
    await panel.findByText('PKR 84,750');
    harness.server.rivalBid(harness.auctionId);

    expect(await panel.findByText('15 bids')).toBeInTheDocument();
    expect(panel.getByText('Current bid').nextElementSibling).toHaveTextContent('PKR 8,475,000');
    harness.server.rivalBid(harness.auctionId);
    expect(await panel.findByText('16 bids')).toBeInTheDocument();
    // The first of the two prices was replaced before it was read out.
    expect(harness.announced()).toBe('');
    await waitFor(
      () => expect(harness.announced()).toBe('New bid. The current bid is PKR 8,500,000.'),
      { timeout: 2_000 },
    );

    // A bid straight after it waits: the price is not read out bid by bid.
    harness.server.rivalBid(harness.auctionId);
    expect(await panel.findByText('17 bids')).toBeInTheDocument();
    await settle(900);
    expect(harness.announced()).toBe('New bid. The current bid is PKR 8,500,000.');
  });

  it('shows and announces an extension once', async () => {
    const harness = renderBidding({ viewer: visitor, endsInMs: 60_000 });
    const panel = within(screen.getByRole('region', { name: 'Bidding on Lot 024' }));
    harness.server.rivalBid(harness.auctionId);

    expect(await panel.findByText('Auction extended')).toBeInTheDocument();
    await waitFor(() =>
      expect(harness.announced()).toMatch(/^Auction extended\. It now closes at/),
    );
    const first = harness.announced();
    // The next bid is still inside the window but does not move the close backwards.
    await settle(150);
    expect(harness.announced()).toBe(first);
  });

  it('shows "Confirming result" at zero and a result only when the server reports it', async () => {
    const harness = renderBidding({
      viewer: { alias: 'Bidder 3' },
      endsInMs: 700,
      closeDelayMs: 1_500,
      timings: { pollIntervalMs: 100 },
    });
    const panel = within(screen.getByRole('region', { name: 'Bidding on Lot 024' }));
    expect(panel.getByText("You're leading")).toBeInTheDocument();

    expect(await panel.findByText('Confirming result', {}, { timeout: 2_000 })).toBeInTheDocument();
    // Leading at zero is not winning.
    expect(panel.getByText('You held the highest bid')).toBeInTheDocument();
    expect(panel.queryByText(/won/i)).toBeNull();
    expect(panel.queryByText(/sold/i)).toBeNull();
    expect(panel.getByText('Highest bid')).toBeInTheDocument();
    expect(harness.server.stateOf(harness.auctionId).phase).toBe('confirming');

    expect(await panel.findByText('You won this lot', {}, { timeout: 3_000 })).toBeInTheDocument();
    expect(panel.getByText('Sold for').nextElementSibling).toHaveTextContent('PKR 8,450,000');
    expect(panel.getByText('Sold')).toBeInTheDocument();
    await waitFor(() =>
      expect(harness.announced()).toBe('Bidding has closed. You won this lot at PKR 8,450,000.'),
    );
  });

  it('labels the last bid of an unsold lot a final offer, never a sale price', async () => {
    renderBidding({
      viewer: visitor,
      endsInMs: -60_000,
      reserve: UNMET_RESERVE,
      state: {
        status: 'closed',
        phase: 'closed',
        reserve_status: 'reserve_not_met',
        result: 'unsold_reserve_not_met',
        final_amount: { amount: '8450000.00', currency: 'PKR' },
        closed_at: new Date().toISOString(),
      },
    });
    const panel = within(screen.getByRole('region', { name: 'Bidding on Lot 024' }));
    expect(panel.getByText('Final offer').nextElementSibling).toHaveTextContent('PKR 8,450,000');
    expect(panel.getByText('Not sold')).toBeInTheDocument();
    expect(panel.getByText('Reserve not met')).toBeInTheDocument();
    expect(panel.queryByText(/sold for/i)).toBeNull();
    expect(panel.getByText(/did not meet the reserve/)).toBeInTheDocument();
  });

  it('says when its figures may be out of date', async () => {
    renderBidding({
      viewer: visitor,
      stream: 'silent',
      stateUnavailable: true,
      timings: { heartbeatIntervalMs: 100, pollIntervalMs: 100 },
    });
    const panel = within(screen.getByRole('region', { name: 'Bidding on Lot 024' }));
    expect(await panel.findByText('Connection lost', {}, { timeout: 4_000 })).toBeInTheDocument();
    expect(panel.getByText(/may be out of date/)).toBeInTheDocument();
  });
});

describe('accessibility', () => {
  it('keeps focus inside the dialog and returns it to the button that opened it', async () => {
    const harness = renderBidding();
    await openReview(harness);

    for (let presses = 0; presses < 8; presses += 1) {
      await harness.user.tab();
      expect(dialog()).toContainElement(document.activeElement as HTMLElement);
    }
    await harness.user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await waitFor(() => expect(reviewBid()).toHaveFocus());
    expect(harness.bidRequests()).toHaveLength(0);
  });

  it('moves focus to the bidding region when the button that opened the dialog is gone', async () => {
    const harness = renderBidding();
    await harness.user.click(await openReview(harness));
    await screen.findByText('Your bid of PKR 8,475,000 was accepted');
    await harness.user.click(screen.getByRole('button', { name: 'Done' }));

    // The form, and its "Review bid" button, no longer exist: the bidder is leading.
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(document.activeElement).not.toBe(document.body);
  });

  it('gives the countdown a name that is not announced on every tick', async () => {
    const harness = renderBidding({ viewer: visitor, endsInMs: 600_000 });
    const panel = screen.getByRole('region', { name: 'Bidding on Lot 024' });
    const face = () => panel.querySelector('[aria-hidden="true"]:not(svg):not(span.size-2)');
    const before = face()?.textContent;
    expect(before).toMatch(/^\d\dm \d\ds$/);

    await settle(2_100);
    // The digits moved on...
    expect(face()?.textContent).not.toBe(before);
    // ...silently: nothing was announced, and no live region contains the countdown.
    expect(harness.announced()).toBe('');
    for (const region of document.querySelectorAll(
      '[aria-live], [role="status"], [role="timer"]',
    )) {
      expect(region).not.toContainElement(face() as HTMLElement);
    }
    // What assistive technology reads is the fixed deadline, with the time left in words.
    expect(
      within(panel).getByText(/^9 minutes \d+ seconds left\. Closes .* PKT$/),
    ).toBeInTheDocument();
  });

  it('gives every control a name, in the panel, the bar and the dialog', async () => {
    const harness = renderBidding({
      ui: (
        <>
          <BidPanel entry="always" />
          <BidBar />
        </>
      ),
    });
    const controls = () =>
      screen
        .getAllByRole('button')
        .concat(screen.queryAllByRole('link'))
        .concat(screen.queryAllByRole('textbox'))
        .concat(screen.queryAllByRole('checkbox'));

    for (const control of controls()) expect(control).toHaveAccessibleName();

    await harness.user.click(minimumButton());
    await harness.user.click(
      screen.getAllByRole('button', { name: 'Review bid' })[0] as HTMLElement,
    );
    await finalButton();
    expect(dialog()).toHaveAccessibleName('Review bid');
    expect(dialog()).toHaveAccessibleDescription(/A bid cannot be withdrawn/);
    for (const control of controls()) expect(control).toHaveAccessibleName();
  });
});
