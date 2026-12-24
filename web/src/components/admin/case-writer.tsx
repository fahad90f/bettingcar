'use client';

import { useRouter } from 'next/navigation';
import { useState, useTransition } from 'react';
import { FormProblem } from '@/components/auth/form-problem';
import { useSubmission } from '@/components/auth/use-submission';
import { Button } from '@/components/ui/button';
import { Radio, RadioGroup } from '@/components/ui/choice';
import { Field, Fieldset } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { Textarea } from '@/components/ui/input';
import { toast } from '@/components/ui/toast';
import { api, unwrap } from '@/lib/api/client';
import type { CaseAudience } from './case-outcomes.logic';

const BODY_MAX = 4000;

/**
 * Adds to the history of a case. Who will read it is chosen first and repeated on the
 * button, so that a note for colleagues is not sent to a buyer by mistake.
 */
export function CaseWriter({ caseId, audience }: { caseId: string; audience: CaseAudience }) {
  const router = useRouter();
  const form = useSubmission();
  const undecided = audience.readers ? '' : 'note';
  const [visible, setVisible] = useState(undecided);
  const [body, setBody] = useState('');
  const [, startTransition] = useTransition();
  const message = visible === 'message';

  async function submit() {
    const errors = {
      ...(!visible && { visible_to_parties: 'Choose who can read it.' }),
      ...(!body.trim() && { body: 'Write something first.' }),
    };
    if (Object.keys(errors).length > 0) {
      form.reject(errors, 'Nothing was added.');
      return;
    }
    const added = await form.run(() =>
      unwrap(
        api.POST('/v1/admin/cases/{id}/events', {
          params: { path: { id: caseId } },
          body: { body: body.trim(), visible_to_parties: message },
        }),
      ),
    );
    if (added === undefined) return;
    toast({ title: message ? 'Message sent' : 'Note added' });
    setBody('');
    setVisible(undecided);
    startTransition(() => router.refresh());
  }

  return (
    <Form onSubmit={submit} className="flex flex-col gap-5">
      <FormProblem message={form.message} />
      {audience.readers ? (
        <Fieldset legend="Who reads it" error={form.fields.visible_to_parties}>
          <RadioGroup value={visible} onValueChange={setVisible}>
            <Radio value="note" description="An internal note. The people involved never see it.">
              Only the staff
            </Radio>
            <Radio value="message" description={audience.explanation}>
              Also {audience.readers}
            </Radio>
          </RadioGroup>
        </Fieldset>
      ) : (
        <p className="text-small text-graphite">Only the staff read it. {audience.explanation}</p>
      )}
      <Field
        label="Text"
        hint="It becomes part of the record and cannot be edited afterwards."
        error={form.fields.body}
      >
        <Textarea
          rows={4}
          maxLength={BODY_MAX}
          value={body}
          onChange={(event) => setBody(event.target.value)}
        />
      </Field>
      <Button
        type="submit"
        variant="secondary"
        className="self-start"
        loading={form.busy}
        loadingLabel="Adding to the case"
      >
        {message ? `Send to ${audience.readers ?? 'them'}` : 'Add the note'}
      </Button>
    </Form>
  );
}
