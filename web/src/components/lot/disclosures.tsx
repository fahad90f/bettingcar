import { Text } from '@/components/ui/typography';
import type { Schema } from '@/lib/api/types';
import { CalendarDate } from './calendar-date';
import { disclosureKindLabels } from './labels';
import { LotSection } from './lot-section';
import { SourceLabel } from './source-label';

type Disclosure = Schema<'Disclosure'>;

/* Said when the list is empty. None of them claims that nothing ever happened. */
const emptyStatements: Record<Schema<'DeclarationStatus'>, string> = {
  none_declared:
    'The seller declared no accident and no repair. That is the seller’s statement, not a finding that nothing has happened to the car.',
  declared:
    'The seller declared an accident but gave no details, and nothing else has been disclosed.',
  unknown:
    'Nothing has been disclosed. The seller could not say whether the car has been in an accident.',
};

export interface DisclosuresProps {
  disclosures: readonly Disclosure[];
  /** What the seller declared about accidents, which words the empty list. */
  accidentHistory: Schema<'DeclarationStatus'>;
  id?: string;
  headingLevel?: 2 | 3;
  className?: string;
}

/**
 * Accidents, repairs and anything else in the car's past that a buyer should know
 * about. Every entry says who stated it.
 */
export function Disclosures({
  disclosures,
  accidentHistory,
  id = 'disclosures',
  headingLevel = 3,
  className,
}: DisclosuresProps) {
  return (
    <LotSection
      id={id}
      title="Accident and repair disclosures"
      level={headingLevel}
      className={className}
    >
      {disclosures.length === 0 ? (
        <Text tone="muted" className="max-w-2xl">
          {emptyStatements[accidentHistory]}
        </Text>
      ) : (
        <ul className="border-t border-mineral">
          {disclosures.map((disclosure) => (
            <li
              key={`${disclosure.kind}:${disclosure.source}:${disclosure.description}`}
              className="border-b border-mineral py-4"
            >
              <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
                <p className="text-body font-medium text-ink">
                  {disclosureKindLabels[disclosure.kind]}
                  <span className="font-normal text-graphite">
                    {' · '}
                    {disclosure.occurred_on ? (
                      <CalendarDate value={disclosure.occurred_on} className="tabular" />
                    ) : (
                      'Date unknown'
                    )}
                  </span>
                </p>
                <SourceLabel kind={disclosure.source} />
              </div>
              <Text className="mt-2 max-w-2xl whitespace-pre-line">{disclosure.description}</Text>
            </li>
          ))}
        </ul>
      )}
    </LotSection>
  );
}
