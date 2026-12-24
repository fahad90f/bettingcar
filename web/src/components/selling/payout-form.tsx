'use client';

import { useRouter } from 'next/navigation';
import { FormProblem } from '@/components/auth/form-problem';
import { FreshAuthCancelled, useFreshAuth } from '@/components/auth/use-fresh-auth';
import { useSubmission } from '@/components/auth/use-submission';
import { announce } from '@/components/ui/announcer';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { Input } from '@/components/ui/input';
import { api, unwrap } from '@/lib/api/client';

const REQUIRED = {
  bank_name: 'Enter the name of the bank.',
  account_title: 'Enter the name the account is held in.',
  iban: 'Enter the IBAN of the account.',
} as const;

/** Requests the account that proceeds are sent to. It counts only once staff approved it. */
export function PayoutForm({ replacing }: { replacing: boolean }) {
  const router = useRouter();
  const form = useSubmission();
  const { dialog, withFreshAuth } = useFreshAuth();

  async function request(data: FormData) {
    const text = (name: string) => String(data.get(name) ?? '').trim();
    const missing = Object.entries(REQUIRED).filter(([name]) => !text(name));
    if (missing.length > 0) {
      form.reject(Object.fromEntries(missing));
      return;
    }
    const body = {
      bank_name: text('bank_name'),
      account_title: text('account_title'),
      iban: text('iban'),
    };
    try {
      const requested = await form.run(() =>
        withFreshAuth(() => unwrap(api.POST('/v1/seller/payout-destination', { body }))),
      );
      if (!requested) return;
      announce('The account was requested. Staff have to approve it.');
      router.refresh();
    } catch (error) {
      // Nothing was sent; what was typed is still there.
      if (!(error instanceof FreshAuthCancelled)) throw error;
    }
  }

  return (
    <>
      <Form onSubmit={request} className="flex max-w-lg flex-col gap-6">
        <FormProblem message={form.message} />
        <Field label="Bank" error={form.fields.bank_name}>
          <Input name="bank_name" autoComplete="off" maxLength={120} />
        </Field>
        <Field
          label="Account held in the name of"
          hint="It has to be the seller’s own account, in the name on the seller profile."
          error={form.fields.account_title}
        >
          <Input name="account_title" autoComplete="off" maxLength={120} />
        </Field>
        <Field
          label="IBAN"
          hint="Encrypted when we receive it. Afterwards even you see only its last four characters, so check it now."
          error={form.fields.iban}
        >
          <Input
            name="iban"
            autoComplete="off"
            autoCapitalize="characters"
            spellCheck={false}
            maxLength={42}
          />
        </Field>
        <div>
          <Button type="submit" loading={form.busy} loadingLabel="Sending">
            {replacing ? 'Request the change' : 'Request this account'}
          </Button>
        </div>
      </Form>
      {dialog}
    </>
  );
}
