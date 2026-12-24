'use client';

import { CalendarDate } from '@/components/lot/calendar-date';
import { SourceLabel } from '@/components/lot/source-label';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Heading } from '@/components/ui/typography';
import { market } from '@/config/market';
import type { Schema } from '@/lib/api/types';
import { formatDistance, formatNumber } from '@/lib/format';
import { useState } from 'react';
import { DocumentFiles } from '../documents';
import { useDraft } from '../draft-context';
import { EntryDate, EntryText } from '../entry-fields';
import { EntryList, useEntryProblem, type EntryContext } from '../entry-list';
import { LongTextField } from '../fields';
import { enteredWhole } from '../listing-fields.logic';

const odometerRule = {
  min: 0,
  max: 2_000_000,
  message: 'Enter the kilometres as a whole number.',
};

/** The odometer at the time. What is not a number stays in the field and is not stored. */
function OdometerField({ row, change, path }: EntryContext<'service_records'>) {
  const stored = row.value.odometer_km ?? null;
  const [typed, setTyped] = useState(stored === null ? '' : formatNumber(stored));
  const { error, ...focus } = useEntryProblem(path('odometer_km'));
  const result = enteredWhole(typed, odometerRule);
  return (
    <Field
      label="Odometer at the time"
      optional
      error={error ?? ('error' in result ? result.error : undefined)}
    >
      <Input
        value={typed}
        inputMode="numeric"
        autoComplete="off"
        maxLength={12}
        trailing={market.distance_unit}
        className="tabular"
        onChange={(event) => {
          setTyped(event.target.value);
          const next = enteredWhole(event.target.value, odometerRule);
          change({ odometer_km: 'value' in next ? (next.value as number | null) : null });
        }}
        {...focus}
      />
    </Field>
  );
}

function RecordFields(entry: EntryContext<'service_records'>) {
  const { row, number, change, path } = entry;
  const { state } = useDraft();
  const { value } = row;
  const evidence = state.media.documents.filter((asset) => asset.id === value.evidence_asset_id);
  return (
    <>
      <EntryText
        path={path('summary')}
        label="What was done?"
        placeholder="Scheduled service with engine oil, oil filter and cabin filter"
        value={value.summary}
        maxLength={500}
        rows={2}
        onChange={(summary) => change({ summary })}
      />
      <div className="grid grid-cols-1 gap-x-gutter gap-y-6 sm:grid-cols-2">
        <EntryDate
          path={path('serviced_on')}
          label="Date"
          optional
          value={value.serviced_on}
          onChange={(serviced_on) => change({ serviced_on })}
        />
        <OdometerField {...entry} />
      </div>
      <EntryText
        path={path('provider')}
        label="Workshop"
        placeholder="Authorised dealer, Lahore"
        optional
        value={value.provider}
        maxLength={120}
        onChange={(provider) => change({ provider })}
      />
      <div role="group" aria-label={`Invoice of service record ${number}`}>
        <p className="text-small font-medium text-ink">
          Invoice or service book page <span className="font-normal text-graphite">(optional)</span>
        </p>
        <p className="mt-1 text-small text-graphite">
          Private. When staff have seen it, the record is marked “Document seen”.
        </p>
        <DocumentFiles
          assets={evidence}
          place={path('evidence_asset_id')}
          subject={`Invoice of service record ${number}`}
          target={{ purpose: 'service_evidence', listing_id: state.listing.id }}
          onUploaded={(asset) => change({ evidence_asset_id: asset.id })}
        />
      </div>
    </>
  );
}

function Line({ record }: { record: Schema<'ServiceRecordInput'> }) {
  return (
    <>
      <span className="font-medium">{record.summary}</span>
      <span className="block text-small text-graphite">
        <CalendarDate value={record.serviced_on ?? null} />
        {typeof record.odometer_km === 'number' && ` · ${formatDistance(record.odometer_km)}`}
        {record.provider && ` · ${record.provider}`}
      </span>
    </>
  );
}

export function ServiceStep() {
  const { state } = useDraft();
  const seen = state.listing.service_records.filter(
    (record) => record.source !== 'seller_statement',
  );
  return (
    <div className="flex flex-col gap-10">
      <LongTextField
        section="history"
        name="service_history_summary"
        label="Service history in short"
        hint="“Serviced by the authorised dealer every 10,000 km.” No contact details."
        optional
        maxLength={2000}
        rows={3}
      />
      {seen.length > 0 && (
        <section aria-labelledby="seen-title">
          <Heading level={2} size="heading" id="seen-title">
            Confirmed by staff
          </Heading>
          <ul className="mt-3 border-t border-mineral">
            {seen.map((record) => (
              <li key={record.id} className="border-b border-mineral py-3">
                <Line record={record} />
                <SourceLabel kind={record.source} className="mt-2" />
              </li>
            ))}
          </ul>
        </section>
      )}
      <EntryList
        name="service_records"
        noun="service record"
        addLabel="Add a service record"
        empty="No service records. Without any, the lot page says that none were provided."
        max={60}
        blank={{
          summary: '',
          serviced_on: null,
          odometer_km: null,
          provider: null,
          evidence_asset_id: null,
        }}
        summary={(value) => <Line record={value} />}
      >
        {(entry) => <RecordFields {...entry} />}
      </EntryList>
    </div>
  );
}
