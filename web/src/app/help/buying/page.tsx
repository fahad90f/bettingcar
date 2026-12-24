import { GuidePage } from '@/components/help/guide-page';
import { TextLink } from '@/components/ui/link';
import { bidding, feeSchedules, settlement } from '@/config/market';
import { moneyFromMinor } from '@/lib/amount';
import { formatBasisPoints, formatDuration, formatMoney } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { legalPath, routes } from '@/lib/routes';

const lead =
  'How to judge a car from its lot page, what a bid commits you to, and what happens after you win.';

export const metadata = pageMetadata({
  title: 'Buying guide',
  description: lead,
  path: routes.helpBuying,
});

export default function BuyingGuidePage() {
  const fees = feeSchedules[0]!;
  return (
    <GuidePage path={routes.helpBuying} title="Buying guide" lead={lead}>
      <h2>Before you have an account</h2>
      <p>
        Every lot page is open to everyone: photographs, the Condition index, the inspection, the
        seller’s statement, the bid history and the total cost of the next bid. Use them to decide
        whether the car is worth a closer look.
      </p>
      <h2>Judge the car</h2>
      <ul>
        <li>
          Start with the <strong>Condition index</strong>. Each finding has a number, a close-up and
          a source. A finding marked “No photograph provided” is known about but not shown.
        </li>
        <li>
          Look at who says what. “Seller statement” is what the seller told us. “Independent
          inspection” is what a third party found. Neither is a guarantee.
        </li>
        <li>
          “Unknown” means nobody has given us that fact. Ask before the auction closes: questions
          and answers are published on the lot page once staff have read them.
        </li>
        <li>If the seller offers viewings, request one from the Collection section.</li>
      </ul>
      <h2>Get approved to bid</h2>
      <ol>
        <li>Create an account and verify your email address and mobile number.</li>
        <li>Send your bidder details and an identity document. Staff review them.</li>
        <li>
          Accept the <TextLink href={legalPath('buyer_terms')}>Buyer Terms</TextLink> of the auction
          when you review your first bid on it.
        </li>
      </ol>
      <h2>Place a bid</h2>
      <p>
        Enter the exact amount you are willing to pay. There is no automatic bidding: we never raise
        your bid for you. The review shows the bid, the buyer fee (
        {formatBasisPoints(fees.buyer_fee.rate_bps)} of the winning bid), known taxes, the total and
        what is not included. Only the final button, which carries the amount, places the bid. A bid
        cannot be withdrawn.
      </p>
      <p>
        If somebody bids while you are reviewing, we keep your amount, tell you the new minimum and
        ask you to confirm again. A bid in the last {bidding.extension_window_seconds / 60} minutes
        moves the closing time; see{' '}
        <TextLink href={routes.helpReserves}>Reserves and extensions</TextLink>.
      </p>
      <p>
        For a bid of {formatMoney(moneyFromMinor(bidding.high_bid.from_minor))} or more we check
        that it is really you: if you last gave your password or passkey more than{' '}
        {formatDuration(bidding.high_bid.verified_within_seconds * 1000)} ago, we ask for it before
        the review. Leave a little time for this when a lot is about to close.
      </p>
      <h2>After you win</h2>
      <ol>
        <li>Pay the total within {fees.payment_window_hours} hours of the close.</li>
        <li>
          Agree a pickup time and place with the seller in your handover checklist, within{' '}
          {settlement.pickup_window_days} days.
        </li>
        <li>Check the car and its documents before you confirm that you have collected it.</li>
        <li>
          Apply for the transfer of ownership and upload the evidence, within{' '}
          {settlement.transfer_window_days} days.
        </li>
        <li>Confirm the handover. The seller’s proceeds are released after both sides confirm.</li>
      </ol>
      <p>
        Transfer fees, token tax and transport are yours to arrange and are not part of our total.{' '}
        <TextLink href={routes.helpFees}>Work out the cost of a bid</TextLink>.
      </p>
    </GuidePage>
  );
}
