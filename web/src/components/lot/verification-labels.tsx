import { Accordion, AccordionItem } from '@/components/ui/accordion';
import { DateTime } from '@/components/ui/date-time';
import { TextLink } from '@/components/ui/link';
import { StatusLabel } from '@/components/ui/status-label';
import type { Schema } from '@/lib/api/types';
import { routes } from '@/lib/routes';
import { LotSection } from './lot-section';
import { SourceLabel } from './source-label';

type VerificationLabel = Schema<'VerificationLabel'>;
type LabelDefinition = Schema<'VerificationLabelDefinition'>;

interface Entry extends LabelDefinition {
  /** When the check was completed for this lot; null when it was not done. */
  verified_at: string | null;
}

/** Every label there is: the ones this lot carries first, then the ones it does not. */
function entries(
  labels: readonly VerificationLabel[],
  definitions: readonly LabelDefinition[],
): Entry[] {
  const done = new Map(labels.map((label) => [label.code, label]));
  const known = new Set(definitions.map((definition) => definition.code));
  // A lot's own label carries the wording it was published with, which wins.
  const all: Entry[] = definitions.map((definition) => {
    const label = done.get(definition.code);
    return label ? { ...label } : { ...definition, verified_at: null };
  });
  for (const label of labels) {
    if (!known.has(label.code)) all.push({ ...label });
  }
  return [
    ...all.filter((entry) => entry.verified_at),
    ...all.filter((entry) => !entry.verified_at),
  ];
}

export interface VerificationLabelsProps {
  /** The checks completed for this lot (`LotDetail.verification_labels`). */
  labels: readonly VerificationLabel[];
  /** Every label a lot can carry (`verification_labels` of GET /v1/meta). */
  definitions: readonly LabelDefinition[];
  id?: string;
  headingLevel?: 2 | 3;
  className?: string;
}

/**
 * The checks staff completed for this lot and, just as plainly, the ones they did
 * not. Each label opens to say exactly what it covers and what it must not be read as
 * confirming.
 */
export function VerificationLabels({
  labels,
  definitions,
  id = 'verification',
  headingLevel = 2,
  className,
}: VerificationLabelsProps) {
  const all = entries(labels, definitions);
  const completed = all.filter((entry) => entry.verified_at).length;

  return (
    <LotSection
      id={id}
      title="Verification"
      level={headingLevel}
      aside={<SourceLabel kind="staff" />}
      lead={
        <>
          {completed === 0
            ? 'No check has been completed for this lot. '
            : `${completed} of ${all.length} checks ${completed === 1 ? 'was' : 'were'} completed for this lot. `}
          A label means only what its explanation says, and a check that is not marked as done was
          not done. <TextLink href={routes.helpVerificationLabels}>How verification works</TextLink>
        </>
      }
      className={className}
    >
      <Accordion type="multiple">
        {all.map((entry) => (
          <AccordionItem
            key={entry.code}
            value={entry.code}
            headingLevel={headingLevel === 2 ? 3 : 4}
            title={
              <span className="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-4 gap-y-1">
                <span className="min-w-0">{entry.label}</span>
                {entry.verified_at ? (
                  <span className="flex flex-wrap items-baseline gap-x-2 font-normal">
                    <StatusLabel tone="positive">Checked</StatusLabel>
                    <DateTime
                      value={entry.verified_at}
                      format="date"
                      hideWeekday
                      className="text-small text-graphite"
                    />
                  </span>
                ) : (
                  <StatusLabel tone="inactive" className="font-normal text-graphite">
                    Not done for this lot
                  </StatusLabel>
                )}
              </span>
            }
          >
            <dl className="flex max-w-2xl flex-col gap-3">
              <div>
                <dt className="text-small font-semibold text-ink">What it covers</dt>
                <dd className="mt-0.5">{entry.covers}</dd>
              </div>
              <div>
                <dt className="text-small font-semibold text-ink">What it does not cover</dt>
                <dd className="mt-0.5">{entry.does_not_cover}</dd>
              </div>
              {!entry.verified_at && (
                <div>
                  <dt className="text-small font-semibold text-ink">For this lot</dt>
                  <dd className="mt-0.5">
                    This check was not done, so nothing it would cover has been confirmed.
                  </dd>
                </div>
              )}
            </dl>
          </AccordionItem>
        ))}
      </Accordion>
    </LotSection>
  );
}
