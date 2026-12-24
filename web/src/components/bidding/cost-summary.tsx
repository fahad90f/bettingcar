import type { ReactNode } from 'react';
import { Money } from '@/components/ui/money';
import type { Schema } from '@/lib/api/types';
import { cn } from '@/lib/cn';
import { ExcludedCosts } from './excluded-costs';

type CostFigures = Pick<
  Schema<'BuyerCostBreakdown'>,
  'amount' | 'buyer_fee' | 'taxes' | 'total' | 'lines' | 'excluded_costs'
>;

export interface CostSummaryProps {
  /** A `BuyerCostBreakdown` or a `BidQuote`: figures from the server's fee calculator. */
  costs: CostFigures;
  /** What the first line is called: "Your bid", "Bid". The calculator calls it "Winning bid". */
  bidLabel: string;
  /** What the total is called. Default "Total if you win". */
  totalLabel?: string;
  /** `comfortable` for the review dialog, `compact` for the panel. */
  density?: 'compact' | 'comfortable';
  /** Set the bid itself larger than the lines that follow from it, for the review. */
  emphasiseBid?: boolean;
  /**
   * Set the figures back, in the secondary text colour, while they are being replaced
   * by newer ones. They stay fully legible: opacity would take them below AA contrast.
   */
  superseded?: boolean;
  /** Show the costs that are outside the total. Default true. */
  showExcluded?: boolean;
  className?: string;
}

/** One line of a calculation: what it is on the left, the figure on the right edge. */
export function CostRow({
  label,
  detail,
  inlineDetail = false,
  children,
  strong = false,
  muted = false,
  className,
}: {
  label: ReactNode;
  detail?: string | null;
  /** Keep the detail on the label's line where there is room, to save height. */
  inlineDetail?: boolean;
  children: ReactNode;
  strong?: boolean;
  /** Secondary colour for every part of the row. */
  muted?: boolean;
  className?: string;
}) {
  const ink = muted ? 'text-graphite' : 'text-ink';
  return (
    <div className={cn('flex items-baseline justify-between gap-4', className)}>
      <dt className={cn('min-w-0', strong ? cn('font-semibold', ink) : 'text-graphite')}>
        {label}
        {detail && inlineDetail && ' '}
        {detail && (
          <span className={cn('text-small text-graphite', inlineDetail ? 'inline-block' : 'block')}>
            {detail}
          </span>
        )}
      </dt>
      <dd className={cn('shrink-0 text-right', ink, strong && 'font-semibold')}>{children}</dd>
    </div>
  );
}

/**
 * What a bid costs: the bid, the buyer fee, every known tax and the total, then the
 * costs that are not part of it, named as such. Every figure is the server's; nothing
 * is added up here.
 */
export function CostSummary({
  costs,
  bidLabel,
  totalLabel = 'Total if you win',
  density = 'compact',
  emphasiseBid = false,
  superseded = false,
  showExcluded = true,
  className,
}: CostSummaryProps) {
  const taxLines = costs.lines.filter((line) => line.code.startsWith('tax:'));
  const otherLines = costs.lines.filter(
    (line) => line.code !== 'hammer' && line.code !== 'buyer_fee' && !line.code.startsWith('tax:'),
  );
  const feeLine = costs.lines.find((line) => line.code === 'buyer_fee');
  const compact = density === 'compact';

  return (
    <div className={className}>
      <dl className={cn('flex flex-col text-body', compact ? 'gap-1' : 'gap-2.5')}>
        {emphasiseBid ? (
          <CostRow muted={superseded} label={bidLabel} strong className="pb-1">
            <Money value={costs.amount} className="text-title-3" />
          </CostRow>
        ) : (
          <CostRow muted={superseded} label={bidLabel}>
            <Money value={costs.amount} />
          </CostRow>
        )}
        <CostRow
          muted={superseded}
          label={feeLine?.label ?? 'Buyer fee'}
          detail={feeLine?.detail}
          inlineDetail={compact}
        >
          <Money value={costs.buyer_fee} />
        </CostRow>
        {otherLines.map((line) => (
          <CostRow
            muted={superseded}
            key={line.code}
            label={line.label}
            detail={line.detail}
            inlineDetail={compact}
          >
            <Money value={line.amount} />
          </CostRow>
        ))}
        {taxLines.length > 0 ? (
          taxLines.map((line) => (
            <CostRow
              muted={superseded}
              key={line.code}
              label={line.label}
              detail={line.detail}
              inlineDetail={compact}
            >
              <Money value={line.amount} />
            </CostRow>
          ))
        ) : (
          <CostRow muted={superseded} label="Known taxes">
            <Money value={costs.taxes} />
          </CostRow>
        )}
        <CostRow
          muted={superseded}
          label={totalLabel}
          strong
          className={cn('border-t border-control', compact ? 'mt-1.5 pt-2.5' : 'mt-1 pt-3')}
        >
          <Money value={costs.total} />
        </CostRow>
      </dl>

      {showExcluded && (
        <ExcludedCosts costs={costs.excluded_costs} className={compact ? 'mt-4' : 'mt-5'} />
      )}
    </div>
  );
}
