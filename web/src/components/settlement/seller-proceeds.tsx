import { CostRow } from '@/components/bidding/cost-summary';
import { Money } from '@/components/ui/money';
import type { Schema } from '@/lib/api/types';

/**
 * The itemised proceeds of a sale, as the seller statement lists them. The same layout
 * as the buyer's costs, so that the two sides of a sale can be compared line by line.
 */
export function SellerProceeds({
  proceeds,
  totalLabel = 'You receive',
}: {
  proceeds: Schema<'SellerProceedsBreakdown'>;
  /** How the last line reads when somebody other than the seller looks at it. */
  totalLabel?: string;
}) {
  return (
    <dl className="flex flex-col gap-2.5 text-body">
      {proceeds.lines.map((line) => (
        <CostRow key={line.code} label={line.label} detail={line.detail}>
          <span className="tabular">
            {line.direction === 'subtract' && '− '}
            <Money value={line.amount} />
          </span>
        </CostRow>
      ))}
      <CostRow label={totalLabel} strong className="mt-1 border-t border-control pt-3">
        <Money value={proceeds.net_proceeds} />
      </CostRow>
    </dl>
  );
}
