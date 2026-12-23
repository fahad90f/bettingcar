import { Badge } from '@/components/ui/badge';
import { Heading, Text } from '@/components/ui/typography';
import type { Schema } from '@/lib/api/types';
import { UNKNOWN } from '@/lib/format';
import { sellerTypeLabels } from './labels';
import { LotSection } from './lot-section';
import { SourceLabel } from './source-label';

export interface SellerStatementProps {
  seller: Schema<'LotSeller'>;
  id?: string;
  headingLevel?: 2 | 3;
  className?: string;
}

/**
 * What the seller says about the car, headed as the seller's own words and set as a
 * quotation, followed by the faults the seller knows of. The seller is never named.
 */
export function SellerStatement({
  seller,
  id = 'seller',
  headingLevel = 2,
  className,
}: SellerStatementProps) {
  const faultsLevel = headingLevel === 2 ? 3 : 4;
  return (
    <LotSection
      id={id}
      title="Seller’s statement"
      level={headingLevel}
      aside={<SourceLabel kind="seller_statement" />}
      lead="Written by the seller and published as received. Nobody has checked it."
      className={className}
    >
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <p className="eyebrow text-graphite">In the seller&rsquo;s own words</p>
        <Badge>{sellerTypeLabels[seller.seller_type]}</Badge>
      </div>
      {seller.statement ? (
        <blockquote className="mt-4 max-w-2xl border-l-2 border-control pl-5 text-lead whitespace-pre-line text-ink">
          {seller.statement}
        </blockquote>
      ) : (
        <Text tone="muted" className="mt-4">
          The seller did not write a description of the car.
        </Text>
      )}

      <Heading level={faultsLevel} size="heading" className="mt-8">
        Known faults, as the seller describes them
      </Heading>
      {seller.known_faults_summary ? (
        <Text className="mt-2 max-w-2xl whitespace-pre-line">{seller.known_faults_summary}</Text>
      ) : (
        <Text tone="muted" className="mt-2 max-w-2xl">
          {UNKNOWN}. The seller did not say whether the car has any faults.
        </Text>
      )}
      <Text size="small" tone="muted" className="mt-3 max-w-2xl">
        The Condition index lists every recorded finding and says which were seen by an inspector.
      </Text>
    </LotSection>
  );
}
