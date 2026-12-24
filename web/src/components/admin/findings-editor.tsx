'use client';

import { useState } from 'react';
import { NO_PHOTOGRAPH, severityLabels } from '@/components/lot/labels';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Input, Textarea } from '@/components/ui/input';
import { Select, SelectItem } from '@/components/ui/select';
import { Text } from '@/components/ui/typography';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { MarkerPicker } from './marker-picker';
import { StaffAction } from './staff-action';

type Severity = Schema<'FindingSeverity'>;

interface Draft {
  key: number;
  area: string;
  finding: string;
  severity: Severity;
  description: string;
  closeup: string;
  context: string;
  marker: Schema<'FindingMarker'> | null;
}

const NONE = 'none';

const toDraft = (finding: Schema<'AdminConditionFinding'>, key: number): Draft => ({
  key,
  area: finding.area,
  finding: finding.finding,
  severity: finding.severity,
  description: finding.description ?? '',
  closeup: finding.closeup_asset_id ?? NONE,
  context: finding.context_asset_id ?? NONE,
  marker: finding.marker,
});

const emptyDraft = (key: number): Draft => ({
  key,
  area: '',
  finding: '',
  severity: 'minor',
  description: '',
  closeup: NONE,
  context: NONE,
  marker: null,
});

/**
 * Edits the findings of the independent inspection. The seller's own statements are not
 * part of it: nobody at the auction house can change what a seller declared.
 */
export function FindingsEditor({
  listingId,
  findings,
  photographs,
  hasIndependentInspection,
}: {
  listingId: string;
  /** The entries whose source is the independent inspection. */
  findings: readonly Schema<'AdminConditionFinding'>[];
  photographs: readonly { id: string; name: string; image: Schema<'MediaImage'> | null }[];
  hasIndependentInspection: boolean;
}) {
  const [drafts, setDrafts] = useState<readonly Draft[]>([]);
  const set = (key: number, changes: Partial<Draft>) =>
    setDrafts(drafts.map((draft) => (draft.key === key ? { ...draft, ...changes } : draft)));

  if (!hasIndependentInspection) {
    return (
      <Text size="small" tone="muted">
        Inspection findings can be entered once an independent inspection is on record.
      </Text>
    );
  }

  return (
    <StaffAction
      label="Edit the inspection findings"
      dialogSize="lg"
      title="Findings of the independent inspection"
      description="Buyers are told that these come from the inspector. They are numbered after the seller’s own statements, in this order."
      confirm="Save the findings"
      done="Findings saved"
      onOpen={() => setDrafts(findings.length > 0 ? findings.map(toDraft) : [emptyDraft(0)])}
      check={() => {
        const errors: Record<string, string> = {};
        drafts.forEach((draft, index) => {
          if (!draft.area.trim()) errors[`findings.${index}.area`] = 'Say where on the car it is.';
          if (!draft.finding.trim()) errors[`findings.${index}.finding`] = 'Say what was found.';
        });
        return errors;
      }}
      send={(reason) =>
        unwrap(
          api.PUT('/v1/admin/listings/{id}/findings', {
            params: { path: { id: listingId } },
            body: {
              findings: drafts.map((draft) => ({
                area: draft.area.trim(),
                finding: draft.finding.trim(),
                severity: draft.severity,
                ...(draft.description.trim() ? { description: draft.description.trim() } : {}),
                ...(draft.closeup === NONE ? {} : { closeup_asset_id: draft.closeup }),
                ...(draft.context === NONE ? {} : { context_asset_id: draft.context }),
                ...(draft.context !== NONE && draft.marker ? { marker: draft.marker } : {}),
              })),
              reason,
            },
          }),
        )
      }
    >
      {(errors) => (
        <>
          {drafts.length === 0 && (
            <Text tone="muted">
              The list is empty. Saving it like this removes every inspection finding.
            </Text>
          )}
          <ol className="flex flex-col gap-6">
            {drafts.map((draft, index) => {
              const context = photographs.find(({ id }) => id === draft.context)?.image ?? null;
              return (
                <li key={draft.key} className="border-t border-mineral pt-4">
                  <fieldset className="flex flex-col gap-4">
                    <legend className="float-left mb-3 text-small font-semibold">
                      Finding {index + 1}
                    </legend>
                    <div className="clear-both grid gap-4 sm:grid-cols-3">
                      <Field label="Area" error={errors[`findings.${index}.area`]}>
                        <Input
                          maxLength={120}
                          placeholder="Left rear door"
                          value={draft.area}
                          onChange={(event) => set(draft.key, { area: event.target.value })}
                        />
                      </Field>
                      <Field label="Finding" error={errors[`findings.${index}.finding`]}>
                        <Input
                          maxLength={120}
                          placeholder="Paint scratch"
                          value={draft.finding}
                          onChange={(event) => set(draft.key, { finding: event.target.value })}
                        />
                      </Field>
                      <Field label="Severity" error={errors[`findings.${index}.severity`]}>
                        <Select
                          value={draft.severity}
                          onValueChange={(value) => set(draft.key, { severity: value as Severity })}
                        >
                          {(Object.keys(severityLabels) as Severity[]).map((severity) => (
                            <SelectItem key={severity} value={severity}>
                              {severityLabels[severity]}
                            </SelectItem>
                          ))}
                        </Select>
                      </Field>
                    </div>
                    <Field
                      label="Description"
                      optional
                      error={errors[`findings.${index}.description`]}
                    >
                      <Textarea
                        rows={2}
                        maxLength={1000}
                        value={draft.description}
                        onChange={(event) => set(draft.key, { description: event.target.value })}
                      />
                    </Field>
                    <div className="grid gap-4 sm:grid-cols-2">
                      <Field
                        label="Close-up"
                        hint={
                          draft.closeup === NONE ? `Published as “${NO_PHOTOGRAPH}”.` : undefined
                        }
                        error={errors[`findings.${index}.closeup_asset_id`]}
                      >
                        <PhotographSelect
                          value={draft.closeup}
                          photographs={photographs}
                          onChange={(closeup) => set(draft.key, { closeup })}
                        />
                      </Field>
                      <Field
                        label="Wider view"
                        error={errors[`findings.${index}.context_asset_id`]}
                      >
                        <PhotographSelect
                          value={draft.context}
                          photographs={photographs}
                          onChange={(next) => set(draft.key, { context: next, marker: null })}
                        />
                      </Field>
                    </div>
                    {context && (
                      <MarkerPicker
                        image={context}
                        marker={draft.marker}
                        onChange={(marker) => set(draft.key, { marker })}
                      />
                    )}
                    <div>
                      <Button
                        variant="quiet"
                        size="sm"
                        aria-label={`Remove finding ${index + 1}`}
                        onClick={() => setDrafts(drafts.filter(({ key }) => key !== draft.key))}
                      >
                        Remove
                      </Button>
                    </div>
                  </fieldset>
                </li>
              );
            })}
          </ol>
          <div>
            <Button
              variant="secondary"
              size="sm"
              onClick={() =>
                setDrafts([
                  ...drafts,
                  emptyDraft(Math.max(-1, ...drafts.map(({ key }) => key)) + 1),
                ])
              }
            >
              Add a finding
            </Button>
          </div>
        </>
      )}
    </StaffAction>
  );
}

function PhotographSelect({
  value,
  photographs,
  onChange,
}: {
  value: string;
  photographs: readonly { id: string; name: string }[];
  onChange: (id: string) => void;
}) {
  return (
    <Select value={value} onValueChange={onChange}>
      <SelectItem value={NONE}>None</SelectItem>
      {photographs.map((photograph) => (
        <SelectItem key={photograph.id} value={photograph.id}>
          {photograph.name}
        </SelectItem>
      ))}
    </Select>
  );
}
