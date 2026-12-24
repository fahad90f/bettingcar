import { GuidePage } from '@/components/help/guide-page';
import { TextLink } from '@/components/ui/link';
import { bidding, market } from '@/config/market';
import { formatMoney } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { legalPath, routes } from '@/lib/routes';

const lead = 'When a lot sells, what “reserve not met” means, and why a closing time can move.';

export const metadata = pageMetadata({
  title: 'Reserves and extensions',
  description: lead,
  path: routes.helpReserves,
});

const price = (amount: string) => formatMoney({ amount, currency: market.currency });

export default function ReservesPage() {
  const seconds = bidding.extension_window_seconds;
  return (
    <GuidePage path={routes.helpReserves} title="Reserves and extensions" lead={lead}>
      <h2>Reserves</h2>
      <p>
        A reserve is the lowest price at which the seller has agreed to sell. The amount is
        confidential. The lot page shows one of three things:
      </p>
      <ul>
        <li>
          <strong>No reserve.</strong> The highest valid bid wins, whatever it is.
        </li>
        <li>
          <strong>Reserve not met.</strong> If the auction ended now, the car would not be sold.
        </li>
        <li>
          <strong>Reserve met.</strong> The highest bidder at the close buys the car.
        </li>
      </ul>
      <h3>Example</h3>
      <p>
        A car has a reserve that has not been met at {price('7950000')}. If the auction closes
        there, the lot is not sold, nobody is charged, and the results page shows {price('7950000')}{' '}
        as the final offer, not as a sale price.
      </p>
      <h2>Extensions</h2>
      <p>
        A bid accepted with {seconds} seconds or less to go moves the close to{' '}
        {bidding.extension_seconds} seconds after that bid. This can happen again and again, so the
        auction ends only when nobody wants to bid higher.
      </p>
      <h3>Example</h3>
      <ul>
        <li>The auction is due to close at 18:00:00.</li>
        <li>A bid at 17:59:45 moves the close to 18:01:45.</li>
        <li>Another at 18:01:30 moves it to 18:03:30.</li>
        <li>A bid that arrives at exactly 18:03:30 is too late.</li>
      </ul>
      <p>
        Our server’s clock decides, not the countdown on your screen. A refused bid never moves the
        close. When the countdown reaches zero the page says “Confirming result” until the server
        has recorded the outcome.
      </p>
      <h2>The next minimum</h2>
      <p>
        The first bid must be at least the opening bid. After that, each bid must be at least the
        current bid plus the increment. With a current bid of {price('8450000')} and an increment of{' '}
        {price('25000')}, the next minimum is {price('8475000')}. If two people send the same amount
        at the same moment, one is accepted: the one our database recorded first.
      </p>
      <p>
        The full rules are in the{' '}
        <TextLink href={legalPath('auction_rules')}>Auction Rules</TextLink>.
      </p>
    </GuidePage>
  );
}
