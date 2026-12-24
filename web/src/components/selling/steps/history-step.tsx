'use client';

import { CalendarDate } from '@/components/lot/calendar-date';
import { disclosureKindLabels } from '@/components/lot/labels';
import { SourceLabel } from '@/components/lot/source-label';
import { Field } from '@/components/ui/field';
import { Select, SelectItem } from '@/components/ui/select';
import { Heading, Text } from '@/components/ui/typography';
import type { Schema } from '@/lib/api/types';
import { useDraft, useField } from '../draft-context';
import { EntryDate, EntryText } from '../entry-fields';
import { EntryList } from '../entry-list';
import { LongTextField, RadioField } from '../fields';

type Kind = Schema<'DisclosureKind'>;

function KindField({ value, onChange }: { value: Kind; onChange: (kind: Kind) => void }) {
  return (
    <Field label="What is it?" className="max-w-xs">
      <Select value={value} onValueChange={(kind) => onChange(kind as Kind)}>
        {Object.entries(disclosureKindLabels).map(([kind, label]) => (
          <SelectItem key={kind} value={kind}>
            {label}
          </SelectItem>
        ))}
      </Select>
    </Field>
  );
}

const declarations = (none: string, declared: string) => [
  { value: 'none_declared', label: none },
  { value: 'declared', label: declared, description: 'Describe it under Disclosures below.' },
  { value: 'unknown', label: 'I do not know' },
];

export function HistoryStep() {
  const { state } = useDraft();
  const accidents = useField('history', 'accident_history').text;
  const lien = useField('history', 'lien_status').text;
  const kinds = new Set<Kind>([
    ...state.rows.disclosures.map((row) => row.value.kind),
    ...state.listing.disclosures.map((disclosure) => disclosure.kind),
  ]);
  // The first disclosure offered is the one that is still owed.
  const owed: Kind | null =
    accidents === 'declared' && !kinds.has('accident')
      ? 'accident'
      : lien === 'declared' && !kinds.has('lien')
        ? 'lien'
        : null;
  const recorded = state.listing.disclosures.filter((entry) => entry.source !== 'seller_statement');
  return (
    <div className="flex flex-col gap-8">
      <RadioField
        section="history"
        name="accident_history"
        label="Has the car been in an accident?"
        options={declarations('Not that I know of', 'Yes')}
      />
      <RadioField
        section="history"
        name="lien_status"
        label="Does a bank or anyone else have a claim on it?"
        hint="Such as a car loan that is not paid off."
        options={declarations('No', 'Yes')}
      />
      <LongTextField
        section="history"
        name="seller_description"
        label="Your description"
        hint="How you used the car, how it was kept and why you are selling. No contact details."
        optional
        maxLength={4000}
        rows={7}
      />
      <section aria-labelledby="disclosures-title">
        <Heading level={2} size="title-3" id="disclosures-title">
          Disclosures
        </Heading>
        <Text tone="muted" className="mt-1 mb-4">
          Accidents, repairs, repaints, flood damage, modifications, liens and import history. Each
          is published as your statement.
        </Text>
        {owed && (
          <Text className="mb-4 font-medium">
            You answered yes above. Add {owed === 'accident' ? 'the accident' : 'the lien'} here.
          </Text>
        )}
        <EntryList
          name="disclosures"
          noun="disclosure"
          addLabel={
            owed ? `Describe the ${disclosureKindLabels[owed].toLowerCase()}` : 'Add a disclosure'
          }
          empty="Nothing disclosed."
          max={40}
          blank={{ kind: owed ?? 'repair', description: '', occurred_on: null }}
          summary={(value) => (
            <>
              <span className="font-medium">{disclosureKindLabels[value.kind]}</span>
              <span className="block text-small text-graphite">{value.description}</span>
            </>
          )}
        >
          {({ row, change, path }) => (
            <>
              <KindField value={row.value.kind} onChange={(kind) => change({ kind })} />
              <EntryText
                path={path('description')}
                label="What happened, and what was done about it?"
                value={row.value.description}
                maxLength={1000}
                rows={3}
                onChange={(description) => change({ description })}
              />
              <EntryDate
                path={path('occurred_on')}
                label="Date"
                hint="Leave it empty if you do not know."
                optional
                value={row.value.occurred_on}
                onChange={(occurred_on) => change({ occurred_on })}
                className="max-w-xs"
              />
            </>
          )}
        </EntryList>
        {recorded.length > 0 && (
          <div className="mt-8">
            <Heading level={3} size="subheading">
              Recorded by staff
            </Heading>
            <ul className="mt-2 border-t border-mineral">
              {recorded.map((entry) => (
                <li key={entry.id} className="border-b border-mineral py-3">
                  <p className="flex flex-wrap items-center gap-x-3 gap-y-1 font-medium">
                    {disclosureKindLabels[entry.kind]}
                    <SourceLabel kind={entry.source} />
                  </p>
                  <p className="mt-1 text-small text-graphite">
                    {entry.description}
                    {entry.occurred_on && (
                      <>
                        {' '}
                        · <CalendarDate value={entry.occurred_on} />
                      </>
                    )}
                  </p>
                </li>
              ))}
            </ul>
          </div>
        )}
      </section>
    </div>
  );
}
