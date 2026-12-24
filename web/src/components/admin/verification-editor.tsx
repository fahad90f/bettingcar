'use client';

import { useState } from 'react';
import { Checkbox } from '@/components/ui/choice';
import { Field } from '@/components/ui/field';
import { Textarea } from '@/components/ui/input';
import type { VerificationLabel } from '@/config/market';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { labelEvidence, type EvidenceFacts } from './listing-checks.logic';
import { StaffAction } from './staff-action';

type Code = Schema<'VerificationCode'>;

/** The one label whose note is its only record, so the API requires it. */
const NEEDS_NOTE: Code = 'registration_checked';

/**
 * Chooses the verification labels a lot will carry. Each is offered with what it says
 * to buyers, what it does not say, and the evidence it rests on.
 */
export function VerificationEditor({
  listingId,
  definitions,
  facts,
  current,
}: {
  listingId: string;
  definitions: readonly VerificationLabel[];
  /** What the evidence is read from. */
  facts: EvidenceFacts;
  current: readonly Pick<Schema<'AdminListingVerification'>, 'code' | 'note'>[];
}) {
  const [chosen, setChosen] = useState<readonly Code[]>([]);
  const [notes, setNotes] = useState<Partial<Record<Code, string>>>({});

  return (
    <StaffAction
      label="Set the labels"
      dialogSize="lg"
      title="Which checks have been completed?"
      description="The lot page shows these labels to buyers, each with the exact meaning below. A label you leave out is removed."
      confirm="Save the labels"
      done="Labels saved"
      onOpen={() => {
        setChosen(current.map(({ code }) => code));
        setNotes(Object.fromEntries(current.map(({ code, note }) => [code, note ?? ''])));
      }}
      check={() => {
        const errors: Record<string, string> = {};
        for (const code of chosen) {
          const evidence = labelEvidence(code, facts, chosen);
          if (!evidence.met) errors[code] = evidence.text;
          else if (code === NEEDS_NOTE && !notes[code]?.trim()) {
            errors[code] = 'Say what was looked up, and where.';
          }
        }
        return errors;
      }}
      send={(reason) =>
        unwrap(
          api.PUT('/v1/admin/listings/{id}/verifications', {
            params: { path: { id: listingId } },
            body: {
              verifications: chosen.map((code) => {
                const note = notes[code]?.trim();
                return { code, ...(note ? { note } : {}) };
              }),
              reason,
            },
          }),
        )
      }
    >
      {(errors) => (
        <ul className="flex flex-col border-t border-mineral">
          {definitions.map((definition) => {
            const code = definition.code as Code;
            const checked = chosen.includes(code);
            const evidence = labelEvidence(code, facts, chosen);
            return (
              <li key={code} className="border-b border-mineral py-4">
                <Checkbox
                  checked={checked}
                  aria-invalid={errors[code] ? true : undefined}
                  onCheckedChange={(next) =>
                    setChosen(
                      next === true
                        ? [...chosen, code]
                        : chosen.filter((selected) => selected !== code),
                    )
                  }
                  description={
                    <>
                      <span className="block">{definition.covers}</span>
                      <span className="block">{definition.does_not_cover}</span>
                      <span className="mt-1 block font-medium text-ink">
                        {evidence.met ? 'Evidence' : 'Evidence missing'}: {evidence.text}
                      </span>
                    </>
                  }
                >
                  <span className="font-semibold">{definition.label}</span>
                </Checkbox>
                {checked && (
                  <Field
                    label={`Note on “${definition.label}”`}
                    optional={code !== NEEDS_NOTE}
                    hint="What was checked and when. Staff only."
                    error={errors[code]}
                    className="mt-3 pl-8"
                  >
                    <Textarea
                      rows={2}
                      maxLength={500}
                      value={notes[code] ?? ''}
                      onChange={(event) => setNotes({ ...notes, [code]: event.target.value })}
                    />
                  </Field>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </StaffAction>
  );
}
