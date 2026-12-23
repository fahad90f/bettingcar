'use client';

import { Button } from '@/components/ui/button';
import { Skeleton } from '@/components/ui/skeleton';
import { formatMoney } from '@/lib/format';
import { CostSummary } from './cost-summary';
import type { BuyerEstimate } from './use-buyer-estimate';

/** Holds the place of the four cost rows while the first estimate is on its way. */
function CostPlaceholder() {
  return (
    <div role="status" className="flex flex-col gap-3 py-1">
      <span className="sr-only">Working out the costs</span>
      <Skeleton className="h-4 w-full" />
      <Skeleton className="h-4 w-full" />
      <Skeleton className="h-4 w-full" />
      <Skeleton className="mt-2 h-5 w-full" />
    </div>
  );
}

export interface LiveCostsProps {
  estimate: BuyerEstimate;
  /** What the first line is called: "Your bid", "Minimum bid". */
  bidLabel: string;
  /** A heading above the figures, where no field introduces them. */
  heading?: string;
  /** List the costs outside the total under the figures. Default true. */
  showExcluded?: boolean;
  className?: string;
}

/**
 * The cost of a bid from the fee calculator, kept honest while it changes: the
 * figures shown are always the last ones the server confirmed, and they name the bid
 * they belong to. While a newer amount is being priced they are set back in colour;
 * when the calculator cannot be reached, that is said in words.
 */
export function LiveCosts({
  estimate,
  bidLabel,
  heading,
  showExcluded = true,
  className,
}: LiveCostsProps) {
  const { breakdown, refreshing, failed, retry } = estimate;
  return (
    <div className={className}>
      {heading && <h3 className="mb-2 text-body font-semibold text-ink">{heading}</h3>}
      {failed && (
        <div className="mb-3 text-small text-ink">
          <p>
            We could not work out the fees just now.
            {breakdown
              ? ` The figures below are for a bid of ${formatMoney(breakdown.amount)}.`
              : ' The review shows every cost before you confirm.'}
          </p>
          <Button variant="quiet" size="sm" className="mt-1 -ml-3" onClick={retry}>
            Try again
          </Button>
        </div>
      )}
      {breakdown ? (
        <>
          <CostSummary
            costs={breakdown}
            bidLabel={bidLabel}
            showExcluded={showExcluded}
            superseded={refreshing}
          />
          {refreshing && (
            <p role="status" className="sr-only">
              Updating the costs
            </p>
          )}
        </>
      ) : (
        !failed && <CostPlaceholder />
      )}
    </div>
  );
}
