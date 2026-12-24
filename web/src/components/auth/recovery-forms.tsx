'use client';

import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { Input } from '@/components/ui/input';
import { TextLink } from '@/components/ui/link';
import { Notice } from '@/components/ui/notice';
import { Text } from '@/components/ui/typography';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { routes } from '@/lib/routes';
import { DeliveryNote } from './delivery-note';
import { FormProblem } from './form-problem';
import { SecondStep, useSignedIn } from './sign-in-form';
import { PASSWORD_HINT } from './sign-up-form';
import { useSubmission } from './use-submission';

/** Asks for a recovery link. The answer is the same whether or not the account exists. */
export function StartRecoveryForm() {
  const form = useSubmission();
  const [sent, setSent] = useState<{ to: string; result: Schema<'MessageDispatch'> } | null>(null);

  async function submit(data: FormData) {
    const email = String(data.get('email') ?? '').trim();
    if (!email.includes('@')) {
      form.reject({ email: 'Enter your email address.' });
      return;
    }
    const result = await form.run(() =>
      unwrap(api.POST('/v1/auth/recovery/start', { body: { email } })),
    );
    if (result) setSent({ to: email, result });
  }

  if (sent) {
    return (
      <div className="flex flex-col gap-5">
        {sent.result.delivery === 'unavailable' ? (
          <Notice tone="attention" title="Email is not available">
            This site cannot send email at the moment, so no link was sent. Try again later.
          </Notice>
        ) : (
          <Notice tone="success" title="Check your email" live="polite">
            If {sent.to} has an account, we sent it a link for choosing a new password. The link
            works once.
          </Notice>
        )}
        <DeliveryNote delivery={sent.result.delivery} to={sent.to} />
        <Text>
          <TextLink href={routes.signIn}>Back to sign in</TextLink>
        </Text>
      </div>
    );
  }
  return (
    <Form onSubmit={submit} className="flex flex-col gap-5">
      <FormProblem message={form.message} />
      <Field label="Email address" error={form.fields.email}>
        <Input name="email" type="email" autoComplete="email" maxLength={254} />
      </Field>
      <Button type="submit" size="lg" loading={form.busy} loadingLabel="Sending the link">
        Send recovery link
      </Button>
    </Form>
  );
}

/** Sets a new password with the token from the link, then signs in. */
export function CompleteRecoveryForm({ token }: { token: string }) {
  const form = useSubmission();
  const signedIn = useSignedIn(routes.account);
  const [methods, setMethods] = useState<Schema<'AuthResult'>['mfa_methods'] | null>(null);

  async function submit(data: FormData) {
    const new_password = String(data.get('new_password') ?? '');
    if (new_password.length < 12) {
      form.reject({ new_password: 'Use at least 12 characters.' });
      return;
    }
    const result = await form.run(() =>
      unwrap(api.POST('/v1/auth/recovery/complete', { body: { token, new_password } })),
    );
    if (!result) return;
    if (result.status === 'mfa_required') setMethods(result.mfa_methods);
    else signedIn();
  }

  if (methods) {
    return (
      <div className="flex flex-col gap-6">
        <Notice tone="success" title="Password changed">
          Your account has a second step. Complete it to sign in.
        </Notice>
        <SecondStep
          methods={methods}
          onDone={signedIn}
          onRestart={() => window.location.assign(routes.signIn)}
        />
      </div>
    );
  }
  return (
    <Form onSubmit={submit} className="flex flex-col gap-5">
      <FormProblem message={form.message} />
      <Field label="New password" hint={PASSWORD_HINT} error={form.fields.new_password}>
        <Input name="new_password" type="password" autoComplete="new-password" maxLength={128} />
      </Field>
      <Button type="submit" size="lg" loading={form.busy} loadingLabel="Saving your password">
        Save password and sign in
      </Button>
      <Text size="small" tone="muted">
        Every other session of your account is signed out.
      </Text>
    </Form>
  );
}
