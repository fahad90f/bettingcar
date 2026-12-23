import { cn } from '@/lib/cn';

export interface ExcludedCostsProps {
  /** `excluded_costs` of an estimate or a quote: the fee schedule's own words. */
  costs: readonly string[];
  className?: string;
}

/** The costs a buyer should expect outside the total, named as not included in it. */
export function ExcludedCosts({ costs, className }: ExcludedCostsProps) {
  if (costs.length === 0) return null;
  return (
    <div className={cn('text-small text-graphite', className)}>
      <p className="font-medium text-ink">Not included in this total</p>
      <ul className="mt-1.5 flex list-disc flex-col gap-1 pl-5 marker:text-control">
        {costs.map((cost) => (
          <li key={cost}>{cost}</li>
        ))}
      </ul>
    </div>
  );
}
