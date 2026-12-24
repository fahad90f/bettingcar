import { BuyerCostCalculator, SellerProceedsCalculator } from '@/components/help/fee-calculator';
import { GuidePage } from '@/components/help/guide-page';
import { Notice } from '@/components/ui/notice';
import { feeSchedules, market } from '@/config/market';
import { moneyFromMinor } from '@/lib/amount';
import { formatBasisPoints, formatMoney } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { routes } from '@/lib/routes';

const lead = 'The same rules that issue the final statement work out these figures.';
const EXAMPLE_AMOUNT = '8475000';

export const metadata = pageMetadata({
  title: 'Fees and calculator',
  description: 'What a winning bid costs in total, and what a sale leaves the seller.',
  path: routes.helpFees,
});

const price = (minor: number) => formatMoney(moneyFromMinor(minor, market.currency));

export default function FeesPage() {
  const fees = feeSchedules[0]!;
  const { seller_commission: commission } = fees;
  return (
    <GuidePage
      path={routes.helpFees}
      title="Fees and calculator"
      lead={lead}
      after={
        <div className="mt-10 grid gap-gutter xl:grid-cols-2">
          <BuyerCostCalculator initialAmount={EXAMPLE_AMOUNT} />
          <SellerProceedsCalculator initialAmount={EXAMPLE_AMOUNT} />
        </div>
      }
    >
      {fees.is_sample && (
        <Notice title="Sample rates" className="not-prose mb-8">
          These rates exist for the demonstration. They are not a commercial offer.
        </Notice>
      )}
      <h2>For buyers</h2>
      <ul>
        <li>
          <strong>Buyer fee:</strong> {formatBasisPoints(fees.buyer_fee.rate_bps)} of the winning
          bid.
        </li>
        <li>
          <strong>Not included:</strong>{' '}
          {fees.excluded_costs.map((cost) => cost.toLowerCase()).join('; ')}.
        </li>
      </ul>
      <h2>For sellers</h2>
      <ul>
        <li>
          <strong>Commission:</strong> {formatBasisPoints(commission.rate_bps)} of the sale price
          {commission.min_minor > 0 && `, at least ${price(commission.min_minor)}`}
          {commission.max_minor !== null && ` and at most ${price(commission.max_minor)}`}.
        </li>
        {fees.seller_fixed_fees.map((fee) => (
          <li key={fee.code}>
            <strong>{fee.label}:</strong> {price(fee.amount_minor)}.
          </li>
        ))}
        <li>
          <strong>If the car does not sell:</strong> no commission and no fee.
        </li>
      </ul>
      <p>
        The fee schedule of a lot is fixed when it is published. A later change of rates does not
        affect it.
      </p>
      <h2>Work out an amount</h2>
    </GuidePage>
  );
}
