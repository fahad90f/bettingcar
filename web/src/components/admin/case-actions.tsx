'use client';

import { useState } from 'react';
import { Radio, RadioGroup } from '@/components/ui/choice';
import { Field, Fieldset } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { market } from '@/config/market';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { serverNow } from '@/lib/clock';
import { formatDateTime, fromMarketInput } from '@/lib/format';
import { nextStatuses, type CaseOutcome } from './case-outcomes.logic';
import { StaffAction } from './staff-action';

type CaseStatus = Schema<'AdminCaseStatusInput'>['status'];

export interface Assignee {
  id: string;
  name: string;
}

const NOBODY = 'nobody';

/**
 * Makes somebody responsible for a case. Only a person who may see the list of staff can
 * choose a colleague; everybody else takes a case or gives it back.
 */
export function AssignCase({
  caseId,
  self,
  assignedTo,
  colleagues,
}: {
  caseId: string;
  self: Assignee;
  assignedTo: string | null;
  /** The staff who can work this type of case, if the person may see them. */
  colleagues: readonly Assignee[] | null;
}) {
  const [choice, setChoice] = useState('');
  const assign = (assignee: string | null) => (reason: string) =>
    unwrap(
      api.POST('/v1/admin/cases/{id}/assign', {
        params: { path: { id: caseId } },
        body: { assignee_id: assignee, reason },
      }),
    );

  return (
    <div className="flex flex-wrap gap-2">
      {assignedTo !== self.id && (
        <StaffAction
          label="Take the case"
          size="sm"
          variant={assignedTo === null ? 'primary' : 'secondary'}
          title="Take this case?"
          description={
            assignedTo === null
              ? 'You become responsible for it. Colleagues still see it and can write in it.'
              : 'You become responsible for it in place of your colleague, who still sees it.'
          }
          confirm="Take the case"
          done="The case is yours"
          send={assign(self.id)}
        />
      )}
      {colleagues && (
        <StaffAction
          label="Assign"
          size="sm"
          title="Who is responsible for this case?"
          description="Only colleagues whose roles let them work this type of case are listed."
          confirm="Assign"
          done="Case assigned"
          onOpen={() => setChoice(assignedTo ?? '')}
          check={() => ({ assignee_id: choice ? undefined : 'Choose who is responsible.' })}
          send={(reason) => assign(choice === NOBODY ? null : choice)(reason)}
        >
          {(errors) => (
            <Fieldset legend="Responsible" error={errors.assignee_id}>
              <RadioGroup value={choice} onValueChange={setChoice}>
                {colleagues.map((colleague) => (
                  <Radio key={colleague.id} value={colleague.id}>
                    {colleague.name}
                    {colleague.id === self.id && ' (you)'}
                  </Radio>
                ))}
                <Radio value={NOBODY}>Nobody: back to the queue</Radio>
              </RadioGroup>
            </Fieldset>
          )}
        </StaffAction>
      )}
      {!colleagues && assignedTo === self.id && (
        <StaffAction
          label="Give it back"
          size="sm"
          title="Return this case to the queue?"
          description="Nobody is responsible for it until a colleague takes it."
          confirm="Return to the queue"
          done="Case returned to the queue"
          send={assign(null)}
        />
      )}
    </div>
  );
}

const statusWords: Record<CaseStatus, { label: string; description: string }> = {
  open: { label: 'Open', description: 'Nobody is working on it yet.' },
  in_review: { label: 'In review', description: 'Somebody is working on it.' },
  awaiting_approval: {
    label: 'Waiting for an approval',
    description:
      'The outcome depends on a second person, for example on the requested cancellation of a live lot.',
  },
};

export function ChangeCaseStatus({
  caseId,
  status,
}: {
  caseId: string;
  status: Schema<'CaseStatus'>;
}) {
  const choices = nextStatuses(status);
  const [choice, setChoice] = useState('');
  return (
    <StaffAction
      label="Change the status"
      size="sm"
      title="Change the status"
      description="The status tells colleagues where the work stands. It decides nothing, and the people involved do not see it."
      confirm="Save the status"
      done="Status changed"
      onOpen={() => setChoice('')}
      check={() => ({ status: choice ? undefined : 'Choose a status.' })}
      send={(reason) =>
        unwrap(
          api.POST('/v1/admin/cases/{id}/status', {
            params: { path: { id: caseId } },
            body: { status: choice as CaseStatus, reason },
          }),
        )
      }
    >
      {(errors) => (
        <Fieldset legend="New status" error={errors.status}>
          <RadioGroup value={choice} onValueChange={setChoice}>
            {choices.map((next) => (
              <Radio key={next} value={next} description={statusWords[next].description}>
                {statusWords[next].label}
              </Radio>
            ))}
          </RadioGroup>
        </Fieldset>
      )}
    </StaffAction>
  );
}

/** Closes a case with one of the outcomes of its type. */
export function ResolveCase({
  caseId,
  outcomes,
  readers,
}: {
  caseId: string;
  /** Those the person may choose. */
  outcomes: readonly CaseOutcome[];
  /** Who reads the reason, when it is shown to more than the staff. */
  readers?: string;
}) {
  const [code, setCode] = useState('');
  const [due, setDue] = useState('');
  const outcome = outcomes.find((candidate) => candidate.code === code);

  const dueProblem = () => {
    if (!outcome?.deadline) return undefined;
    const at = fromMarketInput(due);
    if (!at) return 'Enter the new deadline.';
    return Date.parse(at) <= serverNow() ? 'The new deadline must be in the future.' : undefined;
  };

  return (
    <StaffAction
      label="Decide the case"
      variant="primary"
      dialogSize="lg"
      title="Decide this case"
      description="Choose what the case comes to. The decision and what it does take effect together, and a closed case does not reopen."
      irreversible
      reasonHint={readers}
      confirm="Close the case with this outcome"
      done="Case decided"
      onOpen={() => {
        setCode('');
        setDue('');
      }}
      check={() => ({
        resolution_code: outcome ? undefined : 'Choose an outcome.',
        payment_due_at: dueProblem(),
      })}
      send={(reason) => {
        if (!outcome) throw new Error('No outcome was chosen');
        return unwrap(
          api.POST('/v1/admin/cases/{id}/resolve', {
            params: { path: { id: caseId } },
            body: {
              resolution_code: outcome.code,
              reason,
              ...(outcome.deadline && { payment_due_at: fromMarketInput(due) ?? undefined }),
            },
          }),
        );
      }}
    >
      {(errors) => (
        <>
          <Fieldset legend="Outcome" error={errors.resolution_code}>
            <RadioGroup value={code} onValueChange={setCode}>
              {outcomes.map((option) => (
                <Radio
                  key={option.code}
                  value={option.code}
                  description={
                    <>
                      {option.does} <span className="text-ink">{option.doesNot}</span>
                    </>
                  }
                >
                  {option.label}
                </Radio>
              ))}
            </RadioGroup>
          </Fieldset>
          {outcome?.deadline && (
            <Field
              label="New payment deadline"
              hint={
                fromMarketInput(due)
                  ? formatDateTime(fromMarketInput(due) ?? '')
                  : `${market.country} time (${market.time_zone_label}), wherever you are.`
              }
              error={errors.payment_due_at}
              className="sm:max-w-xs"
            >
              <Input
                type="datetime-local"
                value={due}
                onChange={(event) => setDue(event.target.value)}
              />
            </Field>
          )}
        </>
      )}
    </StaffAction>
  );
}

export function DismissCase({ caseId, releases }: { caseId: string; releases: string }) {
  return (
    <StaffAction
      label="Dismiss"
      title="Close this case without an outcome?"
      description={releases}
      irreversible
      confirm="Dismiss the case"
      done="Case dismissed"
      send={(reason) =>
        unwrap(
          api.POST('/v1/admin/cases/{id}/resolve', {
            params: { path: { id: caseId } },
            body: { dismiss: true, reason },
          }),
        )
      }
    />
  );
}
