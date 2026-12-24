'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { Input, type InputProps } from '@/components/ui/input';
import { LinkButton } from '@/components/ui/link';
import { Notice } from '@/components/ui/notice';
import { Text } from '@/components/ui/typography';
import { market } from '@/config/market';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { routes, safeNextPath, withNextPath } from '@/lib/routes';
import { DeliveryNote } from './delivery-note';
import { FormProblem } from './form-problem';
import { useFocusOnMount } from './use-focus-on-mount';
import { useSubmission } from './use-submission';

/**
 * Confirms the address behind a link. It waits for a click: a mail scanner that opens
 * every link must not use the token up before its owner does.
 */
export function ConfirmEmail({ token, signedIn }: { token: string; signedIn: boolean }) {
  const router = useRouter();
  const form = useSubmission();
  const [done, setDone] = useState<Schema<'EmailVerification'> | null>(null);

  if (done) {
    const next = safeNextPath(done.next, routes.account);
    return (
      <div className="flex flex-col gap-5">
        <Notice tone="success" title="Email address confirmed" live="polite">
          {done.purpose === 'email_change'
            ? `Your account now uses ${done.email}.`
            : `${done.email} is confirmed.`}
        </Notice>
        <div>
          <LinkButton
            href={
              signedIn
                ? withNextPath(routes.verifyContact, next)
                : withNextPath(routes.signIn, next)
            }
          >
            {signedIn ? 'Continue' : 'Sign in to continue'}
          </LinkButton>
        </div>
      </div>
    );
  }
  return (
    <div className="flex flex-col gap-5">
      <FormProblem message={form.message} />
      <Button
        size="lg"
        loading={form.busy}
        loadingLabel="Confirming"
        onClick={async () => {
          const result = await form.run(() =>
            unwrap(api.POST('/v1/auth/email/verify', { body: { token } })),
          );
          if (result) {
            setDone(result);
            router.refresh();
          }
        }}
      >
        Confirm this address
      </Button>
    </div>
  );
}

/** Sends the confirmation link again. */
export function ResendEmail({ email }: { email: string }) {
  const form = useSubmission();
  const [sent, setSent] = useState<Schema<'MessageDispatch'> | null>(null);
  return (
    <div className="flex flex-col items-start gap-3">
      <FormProblem message={form.message} />
      {sent && sent.delivery !== 'unavailable' && (
        <Notice tone="success" live="polite">
          A new link is on its way to {email}. The previous one no longer works.
        </Notice>
      )}
      {sent?.delivery === 'unavailable' && (
        <Notice tone="attention" live="polite">
          This site cannot send email at the moment. Try again later.
        </Notice>
      )}
      <Button
        variant="secondary"
        loading={form.busy}
        loadingLabel="Sending"
        onClick={async () => {
          const result = await form.run(() => unwrap(api.POST('/v1/auth/email/resend')));
          if (result) setSent(result);
        }}
      >
        Send the link again
      </Button>
      {sent && <DeliveryNote delivery={sent.delivery} to={email} />}
    </div>
  );
}

/** Takes the focus when it replaces the number that was just sent. Props come from `<Field>`. */
function CodeInput(props: Omit<InputProps, 'ref'>) {
  const ref = useFocusOnMount<HTMLInputElement>();
  return (
    <Input
      {...props}
      ref={ref}
      name="code"
      inputMode="numeric"
      autoComplete="one-time-code"
      maxLength={7}
      className="tabular"
    />
  );
}

/** Asks for a mobile number, sends a code to it and checks the code. */
export function VerifyPhone({ phone: initial = '' }: { phone?: string }) {
  const router = useRouter();
  const form = useSubmission();
  const [phone, setPhone] = useState(initial);
  const [sent, setSent] = useState<Schema<'MessageDispatch'> | null>(null);

  async function start() {
    const result = await form.run(
      () => unwrap(api.POST('/v1/auth/phone/start', { body: { phone: phone.trim() } })),
      (error) =>
        error.code === 'reauth_required'
          ? 'To replace a verified number, confirm your password on the security page first.'
          : undefined,
    );
    if (result) setSent(result);
  }

  async function check(data: FormData) {
    const code = String(data.get('code') ?? '').replace(/\D/g, '');
    if (code.length !== 6) {
      form.reject({ code: 'Enter the six-digit code.' });
      return;
    }
    const result = await form.run(() =>
      unwrap(api.POST('/v1/auth/phone/verify', { body: { code } })),
    );
    if (result) router.refresh();
  }

  if (sent && sent.delivery !== 'unavailable') {
    return (
      <Form onSubmit={check} className="flex flex-col gap-4">
        <FormProblem message={form.message} />
        <Field
          label="Code"
          hint={`We sent a six-digit code to ${phone}.`}
          error={form.fields.code}
          className="max-w-48"
        >
          <CodeInput />
        </Field>
        <div className="flex flex-wrap gap-3">
          <Button type="submit" loading={form.busy} loadingLabel="Checking the code">
            Verify number
          </Button>
          <Button variant="quiet" onClick={() => setSent(null)}>
            Change number or send again
          </Button>
        </div>
        <DeliveryNote delivery={sent.delivery} to={phone} />
      </Form>
    );
  }
  return (
    <Form onSubmit={start} className="flex flex-col gap-4">
      <FormProblem message={form.message} />
      {sent?.delivery === 'unavailable' && (
        <Notice tone="attention" title="Text messages are not available">
          This site cannot send codes at the moment, so the number cannot be verified yet.
        </Notice>
      )}
      <Field
        label="Mobile number"
        hint={`With the country code, for example ${market.phone_country_code} 300 1234567.`}
        error={form.fields.phone}
      >
        <Input
          type="tel"
          autoComplete="tel"
          value={phone}
          maxLength={24}
          onChange={(event) => setPhone(event.target.value)}
        />
      </Field>
      <div>
        <Button type="submit" loading={form.busy} loadingLabel="Sending the code">
          Send code
        </Button>
      </div>
      <Text size="small" tone="muted">
        We use it for this check and for urgent messages about a sale. It is never shown to other
        members.
      </Text>
    </Form>
  );
}
