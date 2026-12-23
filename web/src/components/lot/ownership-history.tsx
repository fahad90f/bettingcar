import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import type { Schema } from '@/lib/api/types';
import { formatCount, UNKNOWN } from '@/lib/format';
import { authorityToSellLabels } from './labels';
import { LotSection } from './lot-section';
import { SourceLabel } from './source-label';

type DeclarationStatus = Schema<'DeclarationStatus'>;

interface Declaration {
  value: string;
  note: string;
}

/*
 * "None declared" is what the seller said. It is never worded as a finding that
 * nothing happened.
 */
const accidentDeclarations: Record<DeclarationStatus, Declaration> = {
  none_declared: {
    value: 'None declared',
    note: 'This is what the seller declared. It is not a finding that the car has never been in an accident.',
  },
  declared: {
    value: 'Declared',
    note: 'The accident and repair disclosures say what the seller declared.',
  },
  unknown: { value: UNKNOWN, note: 'The seller could not say.' },
};

const lienDeclarations: Record<DeclarationStatus, Declaration> = {
  none_declared: {
    value: 'None declared',
    note: 'This is what the seller declared. It has not been checked with a lender or an excise office.',
  },
  declared: {
    value: 'Declared',
    note: 'The accident and repair disclosures say what the seller declared.',
  },
  unknown: { value: UNKNOWN, note: 'The seller could not say.' },
};

export interface OwnershipHistoryProps {
  history: Schema<'VehicleHistory'>;
  /** The checks completed for this lot. */
  verificationLabels?: readonly Pick<Schema<'VerificationLabel'>, 'code'>[];
  id?: string;
  headingLevel?: 2 | 3;
  className?: string;
}

/** Who is selling the car, how many owners it has had and what the seller declared about its past. */
export function OwnershipHistory({
  history,
  verificationLabels = [],
  id = 'ownership',
  headingLevel = 3,
  className,
}: OwnershipHistoryProps) {
  const documentSeen = verificationLabels.some((label) => label.code === 'ownership_document_seen');
  const accident = accidentDeclarations[history.accident_history];
  const lien = lienDeclarations[history.lien_status];

  return (
    <LotSection
      id={id}
      title="Ownership"
      level={headingLevel}
      aside={<SourceLabel kind="seller_statement" />}
      className={className}
    >
      <DescriptionList>
        <DescriptionItem
          label="Sold by"
          note={
            documentSeen ? (
              <SourceLabel kind="staff">Ownership document seen</SourceLabel>
            ) : undefined
          }
        >
          {authorityToSellLabels[history.authority_to_sell]}
        </DescriptionItem>
        <DescriptionItem
          label="Owners"
          note={history.owners_count === null ? undefined : 'Counting the current owner.'}
        >
          {history.owners_count === null ? null : formatCount(history.owners_count, 'owner')}
        </DescriptionItem>
        <DescriptionItem label="Seller's notes">
          {history.ownership_notes && (
            <span className="whitespace-pre-line">{history.ownership_notes}</span>
          )}
        </DescriptionItem>
        <DescriptionItem label="Accident history" note={accident.note}>
          {accident.value}
        </DescriptionItem>
        <DescriptionItem label="Finance or lien" note={lien.note}>
          {lien.value}
        </DescriptionItem>
      </DescriptionList>
    </LotSection>
  );
}
