'use client';

import { useRouter } from 'next/navigation';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { Input } from '@/components/ui/input';
import { TextLink } from '@/components/ui/link';
import { Text } from '@/components/ui/typography';
import { api, resetCsrfToken, unwrap } from '@/lib/api/client';
import { legalPath, routes, signInPath, withNextPath } from '@/lib/routes';
import { FormProblem } from './form-problem';
import { useSubmission } from './use-submission';

export const PASSWORD_HINT = 'At least 12 characters. A few unrelated words work well.';

/** Creates an account and goes on to verifying the email address and mobile number. */
export function SignUpForm({ next }: { next: string }) {
  const router = useRouter();
  const form = useSubmission();

  async function submit(data: FormData) {
    const display_name = String(data.get('display_name') ?? '').trim();
    const email = String(data.get('email') ?? '').trim();
    const password = String(data.get('password') ?? '');
    const fields: Record<string, string> = {};
    if (!display_name) fields.display_name = 'Enter your name.';
    if (!email.includes('@')) fields.email = 'Enter your email address.';
    if (password.length < 12) fields.password = 'Use at least 12 characters.';
    if (Object.keys(fields).length > 0) {
      form.reject(fields);
      return;
    }
    const result = await form.run(() =>
      unwrap(api.POST('/v1/auth/sign-up', { body: { display_name, email, password, next } })),
    );
    if (!result) return;
    resetCsrfToken();
    router.replace(withNextPath(routes.verifyContact, next));
    router.refresh();
  }

  return (
    <Form onSubmit={submit} className="flex flex-col gap-5">
      <FormProblem message={form.message} />
      <Field
        label="Your name"
        hint="Shown to you and our staff. Other bidders see only an alias."
        error={form.fields.display_name}
      >
        <Input name="display_name" autoComplete="name" maxLength={80} />
      </Field>
      <Field label="Email address" error={form.fields.email}>
        <Input name="email" type="email" autoComplete="email" maxLength={254} />
      </Field>
      <Field label="Password" hint={PASSWORD_HINT} error={form.fields.password}>
        <Input name="password" type="password" autoComplete="new-password" maxLength={128} />
      </Field>
      <Button type="submit" size="lg" loading={form.busy} loadingLabel="Creating your account">
        Create account
      </Button>
      <Text size="small" tone="muted">
        How we use your details:{' '}
        <TextLink href={legalPath('privacy_notice')}>Privacy Notice</TextLink>. You accept the Buyer
        Terms or Seller Terms later, when you bid or submit a car.
      </Text>
      <Text className="border-t border-mineral pt-5">
        Already registered? <TextLink href={signInPath(next)}>Sign in</TextLink>
      </Text>
    </Form>
  );
}
