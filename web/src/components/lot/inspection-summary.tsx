import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { Notice } from '@/components/ui/notice';
import { StatusLabel, type StatusTone } from '@/components/ui/status-label';
import { Heading, Text } from '@/components/ui/typography';
import type { Schema } from '@/lib/api/types';
import { formatCount } from '@/lib/format';
import { CalendarDate } from './calendar-date';
import { checklistResultLabels } from './labels';
import { LotSection } from './lot-section';
import { inspectionSourceKind, SourceLabel } from './source-label';

type Inspection = Schema<'Inspection'>;
type ChecklistItem = Schema<'ChecklistItem'>;
type ChecklistResult = Schema<'ChecklistResult'>;

const resultTones: Record<ChecklistResult, StatusTone> = {
  pass: 'positive',
  advisory: 'attention',
  fail: 'critical',
  not_inspected: 'inactive',
};

const RESULT_ORDER: readonly ChecklistResult[] = ['pass', 'advisory', 'fail', 'not_inspected'];

/** The checklist by section, keeping the order in which the report lists them. */
function bySection(checklist: readonly ChecklistItem[]): [string, ChecklistItem[]][] {
  const sections = new Map<string, ChecklistItem[]>();
  for (const item of checklist) {
    const items = sections.get(item.section) ?? [];
    items.push(item);
    sections.set(item.section, items);
  }
  return [...sections];
}

/** "10 items examined: 6 pass, 3 advisory, 0 fail, 1 not inspected." */
function tally(checklist: readonly ChecklistItem[]): string {
  const counts = RESULT_ORDER.map((result) => {
    const count = checklist.filter((item) => item.result === result).length;
    return `${count} ${checklistResultLabels[result].toLowerCase()}`;
  });
  return `${formatCount(checklist.length, 'item')} on the checklist: ${counts.join(', ')}.`;
}

export interface InspectionSummaryProps {
  /** The most recent inspection on record, or null when the vehicle was not inspected. */
  inspection: Inspection | null;
  id?: string;
  headingLevel?: 2 | 3;
  className?: string;
}

/**
 * The inspection report: who inspected the car and when, their summary, and every
 * line of the checklist with its result in words. When there is no report, or only
 * one the seller supplied, it says so plainly.
 */
export function InspectionSummary({
  inspection,
  id = 'inspection',
  headingLevel = 3,
  className,
}: InspectionSummaryProps) {
  if (!inspection) {
    return (
      <LotSection id={id} title="Inspection" level={headingLevel} className={className}>
        <Notice title="No independent inspection">
          No third-party inspector has examined this car. Everything this page says about its
          condition is the seller&rsquo;s own statement.
        </Notice>
      </LotSection>
    );
  }

  const independent = inspection.source === 'independent';
  const sectionLevel = headingLevel === 2 ? 3 : 4;

  return (
    <LotSection
      id={id}
      title="Inspection"
      level={headingLevel}
      aside={<SourceLabel kind={inspectionSourceKind(inspection.source)} />}
      className={className}
    >
      {!independent && (
        <Notice title="No independent inspection" className="mb-6">
          This report was supplied by the seller. It was not commissioned from a third party, so
          read it as part of the seller&rsquo;s statement.
        </Notice>
      )}

      <DescriptionList columns={2}>
        <DescriptionItem label="Inspected by">{inspection.inspector_org}</DescriptionItem>
        <DescriptionItem label="Inspected on">
          <CalendarDate value={inspection.inspected_on} className="tabular" />
        </DescriptionItem>
        <DescriptionItem
          label="Inspector's grade"
          note={inspection.overall_grade ? 'On the inspector’s own scale.' : undefined}
        >
          {inspection.overall_grade}
        </DescriptionItem>
        <DescriptionItem label="Report">
          {independent ? 'Commissioned from a third party' : 'Supplied by the seller'}
        </DescriptionItem>
      </DescriptionList>

      <Text
        className="mt-6 max-w-2xl whitespace-pre-line"
        tone={inspection.summary ? 'default' : 'muted'}
      >
        {inspection.summary ?? 'The inspector wrote no summary.'}
      </Text>

      {inspection.checklist.length === 0 ? (
        <Text tone="muted" className="mt-6 max-w-2xl">
          The report has no checklist, so it does not say which parts of the car were examined. It
          is not a warranty.
        </Text>
      ) : (
        <>
          <Text size="small" tone="muted" className="mt-6 tabular">
            {tally(inspection.checklist)}
          </Text>
          <div className="mt-4 grid grid-cols-1 gap-x-gutter gap-y-8 md:grid-cols-2">
            {bySection(inspection.checklist).map(([section, items]) => (
              <div key={section}>
                <Heading level={sectionLevel} size="subheading" className="mb-2">
                  {section}
                </Heading>
                <ul className="border-t border-mineral">
                  {items.map((item) => (
                    <li
                      key={`${item.item}:${item.note ?? ''}`}
                      className="border-b border-mineral py-3"
                    >
                      <div className="flex items-baseline justify-between gap-4">
                        <span className="min-w-0 text-body text-ink">{item.item}</span>
                        <StatusLabel tone={resultTones[item.result]}>
                          {checklistResultLabels[item.result]}
                        </StatusLabel>
                      </div>
                      {item.note && <p className="mt-1 text-small text-graphite">{item.note}</p>}
                    </li>
                  ))}
                </ul>
              </div>
            ))}
          </div>
          <Text size="small" tone="muted" className="mt-6 max-w-2xl">
            Only the items listed were examined. The report describes the car on the day of the
            inspection and is not a warranty.
          </Text>
        </>
      )}
    </LotSection>
  );
}
