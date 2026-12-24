'use client';

import { browserSupportsWebAuthn } from '@simplewebauthn/browser';
import { KeyRound } from 'lucide-react';
import { useRouter } from 'next/navigation';
import { useState, useSyncExternalStore } from 'react';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { Icon } from '@/components/ui/icon';
import { Input } from '@/components/ui/input';
import { TextLink } from '@/components/ui/link';
import { Text } from '@/components/ui/typography';
import { api, resetCsrfToken, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { routes, withNextPath } from '@/lib/routes';
import { FormProblem } from './form-problem';
import { PasskeyCancelled, signInWithPasskey } from './passkey';
import { useFocusOnMount } from './use-focus-on-mount';
import { useSubmission } from './use-submission';

type AuthResult = Schema<'AuthResult'>;

const never = () => () => undefined;

/** Passkeys are offered only where the browser can use them. */
export function usePasskeySupport(): boolean {
  return useSyncExternalStore(never, browserSupportsWebAuthn, () => false);
}

/** Leaves for the page the person came from, with the new session in effect everywhere. */
export function useSignedIn(next: string) {
  const router = useRouter();
  return () => {
    resetCsrfToken();
    router.replace(next);
    router.refresh();
  };
}

/** Email and password or a passkey, then a second step for accounts that have one. */
export function SignInForm({ next }: { next: string }) {
  const [methods, setMethods] = useState<AuthResult['mfa_methods'] | null>(null);
  const signedIn = useSignedIn(next);
  const finish = (result: AuthResult) => {
    if (result.status === 'mfa_required') setMethods(result.mfa_methods);
    else signedIn();
  };
  return methods ? (
    <SecondStep methods={methods} onDone={signedIn} onRestart={() => setMethods(null)} />
  ) : (
    <FirstStep next={next} onResult={finish} />
  );
}

function FirstStep({ next, onResult }: { next: string; onResult: (result: AuthResult) => void }) {
  const form = useSubmission();
  const passkeys = usePasskeySupport();

  async function submit(data: FormData) {
    const email = String(data.get('email') ?? '').trim();
    const password = String(data.get('password') ?? '');
    if (!email || !password) {
      form.reject({
        ...(email ? {} : { email: 'Enter your email address.' }),
        ...(password ? {} : { password: 'Enter your password.' }),
      });
      return;
    }
    const result = await form.run(() =>
      unwrap(api.POST('/v1/auth/sign-in', { body: { email, password } })),
    );
    if (result) onResult(result);
  }

  return (
    <div className="flex flex-col gap-6">
      <Form onSubmit={submit} className="flex flex-col gap-5">
        <FormProblem message={form.message} />
        <Field label="Email address" error={form.fields.email}>
          <Input name="email" type="email" autoComplete="username webauthn" maxLength={254} />
        </Field>
        <Field label="Password" error={form.fields.password}>
          <Input name="password" type="password" autoComplete="current-password" maxLength={128} />
        </Field>
        <Button type="submit" size="lg" loading={form.busy} loadingLabel="Signing in">
          Sign in
        </Button>
        <Text size="small">
          <TextLink href={routes.recover}>Forgotten your password?</TextLink>
        </Text>
      </Form>
      {passkeys && (
        <div className="border-t border-mineral pt-6">
          <PasskeyButton onResult={onResult} form={form} />
        </div>
      )}
      <Text className="border-t border-mineral pt-6">
        New here? <TextLink href={withNextPath(routes.signUp, next)}>Create an account</TextLink>
      </Text>
    </div>
  );
}

function PasskeyButton({
  form,
  onResult,
}: {
  form: ReturnType<typeof useSubmission>;
  onResult: (result: AuthResult) => void;
}) {
  return (
    <Button
      variant="secondary"
      size="lg"
      fullWidth
      disabled={form.busy}
      iconStart={<Icon icon={KeyRound} />}
      onClick={async () => {
        const result = await form.run(async () => {
          try {
            return await signInWithPasskey();
          } catch (error) {
            if (error instanceof PasskeyCancelled) return undefined;
            throw error;
          }
        });
        if (result) onResult(result);
      }}
    >
      Sign in with a passkey
    </Button>
  );
}

/** The authenticator code, a recovery code or a passkey, after the right password. */
export function SecondStep({
  methods,
  onDone,
  onRestart,
}: {
  methods: AuthResult['mfa_methods'];
  onDone: () => void;
  onRestart: () => void;
}) {
  const [recovery, setRecovery] = useState(!methods.includes('totp'));
  const form = useSubmission();
  const passkeys = usePasskeySupport() && methods.includes('passkey');
  const firstField = useFocusOnMount<HTMLInputElement>();

  async function submit(data: FormData) {
    const code = String(data.get('code') ?? '').replace(/\s/g, '');
    if (!code) {
      form.reject({ code: 'Enter the code.' });
      return;
    }
    const result = await form.run(
      () =>
        unwrap(
          recovery
            ? api.POST('/v1/auth/mfa/recovery-code', { body: { code } })
            : api.POST('/v1/auth/mfa/totp', { body: { code } }),
        ),
      (error) =>
        error.code === 'unauthenticated'
          ? 'This sign-in took too long. Start again with your password.'
          : undefined,
    );
    if (result) onDone();
  }

  return (
    <div className="flex flex-col gap-6">
      <Form key={String(recovery)} onSubmit={submit} className="flex flex-col gap-5">
        <Text>
          {recovery
            ? 'Enter one of the recovery codes you saved. Each works once.'
            : 'Enter the six-digit code from your authenticator app.'}
        </Text>
        <FormProblem message={form.message} />
        <Field label={recovery ? 'Recovery code' : 'Code'} error={form.fields.code}>
          <Input
            name="code"
            ref={firstField}
            autoComplete="one-time-code"
            inputMode={recovery ? 'text' : 'numeric'}
            maxLength={recovery ? 32 : 9}
            className="tabular"
          />
        </Field>
        <Button type="submit" size="lg" loading={form.busy} loadingLabel="Checking the code">
          Continue
        </Button>
      </Form>
      <div className="flex flex-col items-start gap-3 border-t border-mineral pt-6">
        {passkeys && (
          <PasskeyButton form={form} onResult={(result) => result.status === 'ok' && onDone()} />
        )}
        {methods.includes('recovery_code') && methods.includes('totp') && (
          <Button variant="quiet" onClick={() => setRecovery(!recovery)}>
            {recovery ? 'Use the authenticator app' : 'Use a recovery code'}
          </Button>
        )}
        <Button variant="quiet" onClick={onRestart}>
          Start again
        </Button>
      </div>
    </div>
  );
}
