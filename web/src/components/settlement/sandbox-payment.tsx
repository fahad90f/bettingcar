'use client';

import { useState } from 'react';
import { FormProblem } from '@/components/auth/form-problem';
import { useSubmission } from '@/components/auth/use-submission';
import { Button } from '@/components/ui/button';
import { Fieldset } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { Radio, RadioGroup } from '@/components/ui/choice';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';

type Outcome = Schema<'DevSandboxOutcome'>;

const outcomeWords: Record<Outcome, { label: string; description: string }> = {
  succeed: { label: 'The payment succeeds', description: 'Confirmed within a few seconds.' },
  fail: { label: 'The payment is declined', description: 'Nothing is charged; it can be retried.' },
  delay: {
    label: 'The confirmation is delayed',
    description: 'It arrives half a minute after you are back on the sale.',
  },
  succeed_duplicate_event: {
    label: 'It succeeds and the provider says so twice',
    description: 'The second message must change nothing.',
  },
  succeed_events_out_of_order: {
    label: 'It succeeds and the messages arrive in the wrong order',
    description: 'The older message must not undo the newer one.',
  },
};

/** Stands in for the provider's own page: chooses what the pretend provider reports. */
export function SandboxPayment({
  token,
  outcomes,
  returnPath,
}: {
  token: string;
  outcomes: readonly Outcome[];
  returnPath: string;
}) {
  const form = useSubmission();
  const [outcome, setOutcome] = useState<Outcome>(outcomes[0] ?? 'succeed');
  const [leaving, setLeaving] = useState(false);
  async function decide() {
    const result = await form.run(() =>
      unwrap(
        api.POST('/v1/dev/sandbox-payments/{token}/outcome', {
          params: { path: { token } },
          body: { outcome, ...(outcome === 'delay' ? { delay_seconds: 30 } : {}) },
        }),
      ),
    );
    if (!result) return;
    setLeaving(true);
    window.location.assign(returnPath);
  }
  return (
    <Form onSubmit={decide} className="flex flex-col gap-6">
      <FormProblem message={form.message} />
      <Fieldset legend="What should the provider report?">
        <RadioGroup value={outcome} onValueChange={(value) => setOutcome(value as Outcome)}>
          {outcomes.map((value) => (
            <Radio key={value} value={value} description={outcomeWords[value].description}>
              {outcomeWords[value].label}
            </Radio>
          ))}
        </RadioGroup>
      </Fieldset>
      <div>
        <Button
          type="submit"
          size="lg"
          loading={form.busy || leaving}
          loadingLabel="Returning to the sale"
        >
          Finish and return
        </Button>
      </div>
    </Form>
  );
}
