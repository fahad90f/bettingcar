'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { DeliveryNote } from '@/components/auth/delivery-note';
import { FormProblem } from '@/components/auth/form-problem';
import { FreshAuthCancelled, useFreshAuth } from '@/components/auth/use-fresh-auth';
import { useSubmission } from '@/components/auth/use-submission';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { Input } from '@/components/ui/input';
import { Notice } from '@/components/ui/notice';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';

/** Name and city. The legal name is what approvals and invoices use. */
export function DetailsForm({ account }: { account: Schema<'Account'> }) {
  const router = useRouter();
  const form = useSubmission();
  const [saved, setSaved] = useState(false);

  async function save(data: FormData) {
    const text = (name: string) => String(data.get(name) ?? '').trim();
    if (!text('display_name')) {
      form.reject({ display_name: 'Enter your name.' });
      return;
    }
    setSaved(false);
    const result = await form.run(() =>
      unwrap(
        api.PATCH('/v1/me', {
          body: {
            display_name: text('display_name'),
            legal_name: text('legal_name') || null,
            city: text('city') || null,
          },
        }),
      ),
    );
    if (result) {
      setSaved(true);
      router.refresh();
    }
  }

  return (
    <Form onSubmit={save} className="flex max-w-md flex-col gap-5">
      <FormProblem message={form.message} />
      <Field
        label="Name"
        hint="Shown to you and our staff. Bidders see only an alias."
        error={form.fields.display_name}
      >
        <Input
          name="display_name"
          autoComplete="name"
          maxLength={80}
          defaultValue={account.display_name}
        />
      </Field>
      <Field label="Legal name" optional error={form.fields.legal_name}>
        <Input name="legal_name" maxLength={160} defaultValue={account.legal_name ?? ''} />
      </Field>
      <Field label="City" optional error={form.fields.city}>
        <Input
          name="city"
          autoComplete="address-level2"
          maxLength={80}
          defaultValue={account.city ?? ''}
        />
      </Field>
      <div className="flex items-center gap-4">
        <Button type="submit" loading={form.busy} loadingLabel="Saving">
          Save
        </Button>
        <span role="status" className="text-small text-graphite">
          {saved && 'Saved'}
        </span>
      </div>
    </Form>
  );
}

/** Asks for a new address; nothing changes until its owner opens the link. */
export function EmailForm({ current, pending }: { current: string; pending: string | null }) {
  const form = useSubmission();
  const { dialog, withFreshAuth } = useFreshAuth();
  const [sent, setSent] = useState<{ to: string; result: Schema<'MessageDispatch'> } | null>(null);

  async function change(data: FormData) {
    const new_email = String(data.get('new_email') ?? '').trim();
    if (!new_email.includes('@')) {
      form.reject({ new_email: 'Enter the new address.' });
      return;
    }
    const result = await form.run(async () => {
      try {
        return await withFreshAuth(() =>
          unwrap(api.POST('/v1/me/email-change', { body: { new_email } })),
        );
      } catch (error) {
        if (error instanceof FreshAuthCancelled) return undefined;
        throw error;
      }
    });
    if (result) setSent({ to: new_email, result });
  }

  const waitingFor = sent?.to ?? pending;
  return (
    <div className="flex max-w-md flex-col gap-5">
      <p className="break-all">{current}</p>
      {sent?.result.delivery === 'unavailable' ? (
        <Notice tone="attention" title="Email is not available">
          This site cannot send email at the moment, so the address cannot be changed.
        </Notice>
      ) : (
        waitingFor && (
          <Notice title="Waiting for confirmation" live="polite">
            We sent a link to {waitingFor}. Your address changes when it is opened.
          </Notice>
        )
      )}
      {sent && <DeliveryNote delivery={sent.result.delivery} to={sent.to} />}
      <Form onSubmit={change} className="flex flex-col gap-5">
        <FormProblem message={form.message} />
        <Field label="New email address" error={form.fields.new_email}>
          <Input name="new_email" type="email" autoComplete="email" maxLength={254} />
        </Field>
        <div>
          <Button type="submit" variant="secondary" loading={form.busy} loadingLabel="Sending">
            Change address
          </Button>
        </div>
      </Form>
      {dialog}
    </div>
  );
}
