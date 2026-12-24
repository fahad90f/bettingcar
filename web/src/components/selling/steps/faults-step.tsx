'use client';

import { SourceLabel } from '@/components/lot/source-label';
import { severityLabels } from '@/components/lot/labels';
import { Badge } from '@/components/ui/badge';
import { Radio, RadioGroup } from '@/components/ui/choice';
import { FieldError, Fieldset } from '@/components/ui/field';
import { Heading, Text } from '@/components/ui/typography';
import type { Schema } from '@/lib/api/types';
import { useDraft } from '../draft-context';
import { EntryText } from '../entry-fields';
import { EntryList, useEntryProblem, type EntryContext } from '../entry-list';
import { LongTextField } from '../fields';
import { MarkerEditor } from '../marker-editor';
import { PhotoPicker, photoName, usePhotographs } from '../photo-picker';

const severities: { value: Schema<'FindingSeverity'>; description: string }[] = [
  { value: 'info', description: 'Good to know, nothing to repair: a missing tool kit.' },
  { value: 'minor', description: 'Cosmetic: a scratch, a stone chip.' },
  { value: 'moderate', description: 'Needs attention at some point: a worn tyre, a small leak.' },
  { value: 'major', description: 'Affects safety or use, or is costly to repair.' },
];

function FaultFields({ row, number, change, path }: EntryContext<'findings'>) {
  const { state } = useDraft();
  const photographs = usePhotographs();
  const { value } = row;
  const context = photographs.find((photograph) => photograph.id === value.context_asset_id);
  const listing_id = state.listing.id;
  const markerProblem = useEntryProblem(path('marker')).error;
  return (
    <>
      <div className="grid grid-cols-1 gap-x-gutter gap-y-6 sm:grid-cols-2">
        <EntryText
          path={path('area')}
          label="Where on the car?"
          placeholder="Left rear door"
          value={value.area}
          maxLength={120}
          onChange={(area) => change({ area })}
        />
        <EntryText
          path={path('finding')}
          label="What is it?"
          placeholder="Paint scratch"
          value={value.finding}
          maxLength={120}
          onChange={(finding) => change({ finding })}
        />
      </div>
      <Fieldset legend="How serious is it?">
        <RadioGroup
          value={value.severity}
          aria-label="How serious is it?"
          onValueChange={(severity) => change({ severity: severity as Schema<'FindingSeverity'> })}
        >
          {severities.map((severity) => (
            <Radio key={severity.value} value={severity.value} description={severity.description}>
              {severityLabels[severity.value]}
            </Radio>
          ))}
        </RadioGroup>
      </Fieldset>
      <EntryText
        path={path('description')}
        label="More about it"
        hint="Its size, since when, and whether anything was done about it."
        optional
        value={value.description}
        maxLength={1000}
        rows={3}
        onChange={(description) => change({ description })}
      />
      <PhotoPicker
        path={path('closeup_asset_id')}
        label="Close-up"
        subject={`Close-up of fault ${number}`}
        hint="Sharp and near. Without one, the lot page says that no photograph was provided."
        target={{ purpose: 'listing_photo', category: 'faults', listing_id }}
        assetId={value.closeup_asset_id ?? null}
        choose
        onChange={(closeup_asset_id) => change({ closeup_asset_id })}
      />
      <PhotoPicker
        path={path('context_asset_id')}
        label="Wider photograph"
        subject={`Wider photograph of fault ${number}`}
        hint="Shows where on the car the fault is. You then mark the place on it."
        target={{ purpose: 'listing_photo', category: 'faults', listing_id }}
        assetId={value.context_asset_id ?? null}
        choose
        // A marker belongs to one picture: with another picture it means nothing.
        onChange={(context_asset_id) => change({ context_asset_id, marker: null })}
      />
      {context && (
        <div role="group" aria-label={`Place of fault ${number}`}>
          <p className="mb-2 text-small font-medium text-ink">
            Where is it on “{photoName(context)}”?
          </p>
          <MarkerEditor
            asset={context}
            seq={number}
            marker={value.marker ?? null}
            onChange={(marker) => change({ marker })}
          />
          {markerProblem && <FieldError>{markerProblem}</FieldError>}
        </div>
      )}
    </>
  );
}

export function FaultsStep() {
  const { state } = useDraft();
  const inspected = state.listing.findings.filter((entry) => entry.source !== 'seller_statement');
  return (
    <div className="flex flex-col gap-10">
      <EntryList
        name="findings"
        noun="fault"
        addLabel="Add a fault"
        max={60}
        empty="No faults listed. If the car has none that you know of, leave this empty."
        blank={{
          area: '',
          finding: '',
          severity: 'minor',
          description: null,
          closeup_asset_id: null,
          context_asset_id: null,
          marker: null,
        }}
        summary={(value) => (
          <>
            <span className="font-medium">{value.finding}</span>
            <Badge className="ml-3">{severityLabels[value.severity]}</Badge>
            <span className="block text-small text-graphite">
              {value.area}
              {value.closeup_asset_id ? '' : ' · No close-up'}
            </span>
          </>
        )}
      >
        {(entry) => <FaultFields {...entry} />}
      </EntryList>
      {inspected.length > 0 && (
        <section aria-labelledby="inspected-title">
          <Heading level={2} size="title-3" id="inspected-title">
            From the independent inspection
          </Heading>
          <Text tone="muted" className="mt-1">
            Staff recorded these. They are published with yours and cannot be changed here.
          </Text>
          <ul className="mt-4 border-t border-mineral">
            {inspected.map((entry) => (
              <li key={entry.id} className="border-b border-mineral py-3">
                <p className="flex flex-wrap items-center gap-x-3 gap-y-1 font-medium">
                  {entry.finding}
                  <SourceLabel kind={entry.source} />
                </p>
                <p className="mt-0.5 text-small text-graphite">
                  {entry.area} · {severityLabels[entry.severity]}
                </p>
              </li>
            ))}
          </ul>
        </section>
      )}
      <LongTextField
        section="history"
        name="known_faults_summary"
        label="In one sentence"
        hint="Published above the list: “Stone chips on the front bumper and an incomplete tool kit.” No contact details."
        optional
        maxLength={2000}
        rows={3}
      />
    </div>
  );
}
