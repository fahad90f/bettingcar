'use client';

import { KeyRound } from 'lucide-react';
import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { FormProblem } from '@/components/auth/form-problem';
import { PasskeyCancelled, registerPasskey } from '@/components/auth/passkey';
import { usePasskeySupport } from '@/components/auth/sign-in-form';
import { PASSWORD_HINT } from '@/components/auth/sign-up-form';
import { FreshAuthCancelled, useFreshAuth } from '@/components/auth/use-fresh-auth';
import { useSubmission } from '@/components/auth/use-submission';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/choice';
import { DateTime } from '@/components/ui/date-time';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogTrigger,
} from '@/components/ui/dialog';
import { Field } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { Icon } from '@/components/ui/icon';
import { Input } from '@/components/ui/input';
import { Notice } from '@/components/ui/notice';
import { Text } from '@/components/ui/typography';
import { api, resetCsrfToken, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { QrCode } from './qr-code';

/** Runs a sensitive action; closing the verification dialog simply changes nothing. */
function useSensitive() {
  const form = useSubmission();
  const { dialog, withFreshAuth } = useFreshAuth();
  const run = <T,>(action: () => Promise<T>) =>
    form.run(async () => {
      try {
        return await withFreshAuth(action);
      } catch (error) {
        if (error instanceof FreshAuthCancelled || error instanceof PasskeyCancelled) {
          return undefined;
        }
        throw error;
      }
    });
  return { form, dialog, run };
}

export function PasswordForm({ hasPassword }: { hasPassword: boolean }) {
  const router = useRouter();
  const form = useSubmission();
  const [others, setOthers] = useState(true);
  const [saved, setSaved] = useState(false);
  const [attempt, setAttempt] = useState(0);

  if (!hasPassword) {
    return (
      <Text tone="muted">
        Your account has no password. Sign out and use “Forgotten your password?” to set one.
      </Text>
    );
  }

  async function change(data: FormData) {
    const current_password = String(data.get('current_password') ?? '');
    const new_password = String(data.get('new_password') ?? '');
    if (!current_password || new_password.length < 12) {
      form.reject({
        ...(current_password ? {} : { current_password: 'Enter your current password.' }),
        ...(new_password.length >= 12 ? {} : { new_password: 'Use at least 12 characters.' }),
      });
      return;
    }
    setSaved(false);
    const result = await form.run(() =>
      unwrap(
        api.POST('/v1/me/password', {
          body: { current_password, new_password, revoke_other_sessions: others },
        }),
      ),
    );
    if (result) {
      resetCsrfToken();
      setSaved(true);
      setAttempt((value) => value + 1);
      router.refresh();
    }
  }

  return (
    <Form key={attempt} onSubmit={change} className="flex max-w-md flex-col gap-5">
      <FormProblem message={form.message} />
      {saved && (
        <Notice tone="success" live="polite">
          Password changed.{others && ' Your other sessions were signed out.'}
        </Notice>
      )}
      <Field label="Current password" error={form.fields.current_password}>
        <Input
          name="current_password"
          type="password"
          autoComplete="current-password"
          maxLength={128}
        />
      </Field>
      <Field label="New password" hint={PASSWORD_HINT} error={form.fields.new_password}>
        <Input name="new_password" type="password" autoComplete="new-password" maxLength={128} />
      </Field>
      <Checkbox checked={others} onCheckedChange={(on) => setOthers(on === true)}>
        Sign out everywhere else
      </Checkbox>
      <div>
        <Button type="submit" loading={form.busy} loadingLabel="Changing your password">
          Change password
        </Button>
      </div>
    </Form>
  );
}

export function PasskeyList({ passkeys }: { passkeys: readonly Schema<'Passkey'>[] }) {
  const router = useRouter();
  const supported = usePasskeySupport();
  const { form, dialog, run } = useSensitive();

  async function add(data: FormData) {
    const name = String(data.get('name') ?? '').trim() || 'Passkey';
    const result = await run(() => registerPasskey(name));
    if (result) {
      resetCsrfToken();
      router.refresh();
    }
  }

  return (
    <div className="flex flex-col gap-6">
      <FormProblem message={form.message} />
      {passkeys.length > 0 && (
        <ul className="border-t border-mineral">
          {passkeys.map((passkey) => (
            <li
              key={passkey.id}
              className="flex flex-wrap items-center justify-between gap-4 border-b border-mineral py-4"
            >
              <div>
                <p className="font-medium">{passkey.name}</p>
                <p className="text-small text-graphite">
                  Added <DateTime value={passkey.created_at} format="date" hideWeekday />
                  {passkey.last_used_at && (
                    <>
                      , last used <DateTime value={passkey.last_used_at} hideWeekday />
                    </>
                  )}
                </p>
              </div>
              <Button
                variant="quiet"
                size="sm"
                disabled={form.busy}
                aria-label={`Remove ${passkey.name}`}
                onClick={async () => {
                  const result = await run(() =>
                    unwrap(
                      api.DELETE('/v1/me/passkeys/{id}', { params: { path: { id: passkey.id } } }),
                    ),
                  );
                  if (result) router.refresh();
                }}
              >
                Remove
              </Button>
            </li>
          ))}
        </ul>
      )}
      {supported ? (
        <Form onSubmit={add} className="flex max-w-md flex-col gap-4">
          <Field
            label="Name for a new passkey"
            hint="For example “My phone”."
            error={form.fields.name}
          >
            <Input name="name" maxLength={60} />
          </Field>
          <div>
            <Button
              type="submit"
              variant="secondary"
              iconStart={<Icon icon={KeyRound} />}
              loading={form.busy}
              loadingLabel="Waiting for your device"
            >
              Add a passkey
            </Button>
          </div>
        </Form>
      ) : (
        <Text tone="muted">This browser cannot use passkeys.</Text>
      )}
      {dialog}
    </div>
  );
}

/** The authenticator app: set up with a QR code or the typed key, proved with a code. */
export function AuthenticatorPanel({
  enabled,
  codesLeft,
}: {
  enabled: boolean;
  codesLeft: number;
}) {
  const router = useRouter();
  const { form, dialog, run } = useSensitive();
  const [enrollment, setEnrollment] = useState<Schema<'TotpEnrollment'> | null>(null);
  const [codes, setCodes] = useState<readonly string[] | null>(null);

  if (codes) {
    return (
      <div className="flex max-w-md flex-col gap-5">
        <Notice tone="success" title="Authenticator app added" live="polite">
          Save these recovery codes now. Each signs you in once if you lose your phone. They are not
          shown again.
        </Notice>
        <ul className="grid grid-cols-2 gap-x-6 gap-y-2 rounded-md border border-mineral bg-surface p-4 font-medium tabular">
          {codes.map((code) => (
            <li key={code}>{code}</li>
          ))}
        </ul>
        <div>
          <Button
            onClick={() => {
              setCodes(null);
              setEnrollment(null);
              router.refresh();
            }}
          >
            I have saved them
          </Button>
        </div>
      </div>
    );
  }

  if (enabled) {
    return (
      <div className="flex flex-col items-start gap-4">
        <FormProblem message={form.message} />
        <Text>
          Codes from your app are asked for when you sign in with your password.{' '}
          <span className="tabular">{codesLeft}</span> recovery{' '}
          {codesLeft === 1 ? 'code is' : 'codes are'} left.
        </Text>
        <AlertDialog>
          <AlertDialogTrigger asChild>
            <Button variant="secondary" loading={form.busy}>
              Remove the authenticator app
            </Button>
          </AlertDialogTrigger>
          <AlertDialogContent
            title="Remove the authenticator app?"
            description="Your password alone will sign you in again, and your recovery codes stop working."
          >
            <AlertDialogCancel asChild>
              <Button variant="secondary">Keep it</Button>
            </AlertDialogCancel>
            <AlertDialogAction asChild>
              <Button
                variant="danger"
                onClick={async () => {
                  const result = await run(() => unwrap(api.DELETE('/v1/me/totp')));
                  if (result) router.refresh();
                }}
              >
                Remove it
              </Button>
            </AlertDialogAction>
          </AlertDialogContent>
        </AlertDialog>
        {dialog}
      </div>
    );
  }

  if (!enrollment) {
    return (
      <div className="flex flex-col items-start gap-4">
        <FormProblem message={form.message} />
        <Text className="max-w-lg">
          An authenticator app shows a new six-digit code every thirty seconds. With one, a stolen
          password is not enough to sign in.
        </Text>
        <Button
          variant="secondary"
          loading={form.busy}
          loadingLabel="Preparing"
          onClick={async () => {
            const result = await run(() => unwrap(api.POST('/v1/me/totp/enroll')));
            if (result) setEnrollment(result);
          }}
        >
          Set up an authenticator app
        </Button>
        {dialog}
      </div>
    );
  }

  async function confirm(data: FormData) {
    const code = String(data.get('code') ?? '').replace(/\D/g, '');
    if (code.length !== 6) {
      form.reject({ code: 'Enter the six-digit code.' });
      return;
    }
    const result = await run(() => unwrap(api.POST('/v1/me/totp/confirm', { body: { code } })));
    if (result) {
      resetCsrfToken();
      setCodes(result.recovery_codes);
    }
  }

  return (
    <div className="flex max-w-lg flex-col gap-6">
      <div className="flex flex-col gap-4 sm:flex-row sm:gap-6">
        <QrCode value={enrollment.otpauth_uri} label="QR code for your authenticator app" />
        <div>
          <Text>Scan this with your authenticator app, or type this key into it:</Text>
          <p className="mt-2 font-medium break-all tabular">
            {enrollment.secret.replace(/(.{4})(?=.)/g, '$1 ')}
          </p>
        </div>
      </div>
      <Form onSubmit={confirm} className="flex flex-col gap-4">
        <FormProblem message={form.message} />
        <Field label="Code from the app" error={form.fields.code} className="max-w-48">
          <Input
            name="code"
            inputMode="numeric"
            autoComplete="one-time-code"
            maxLength={7}
            className="tabular"
          />
        </Field>
        <div className="flex gap-3">
          <Button type="submit" loading={form.busy} loadingLabel="Checking">
            Turn it on
          </Button>
          <Button variant="secondary" onClick={() => setEnrollment(null)}>
            Cancel
          </Button>
        </div>
      </Form>
      {dialog}
    </div>
  );
}

const methods: Record<Schema<'SessionAuthMethod'>, string> = {
  password: 'Password',
  passkey: 'Passkey',
  recovery: 'Recovery link',
  demo: 'Demo sign-in',
};

export function SessionList({ sessions }: { sessions: readonly Schema<'AccountSession'>[] }) {
  const router = useRouter();
  const form = useSubmission();
  const others = sessions.filter((session) => !session.current);
  return (
    <div className="flex flex-col gap-5">
      <FormProblem message={form.message} />
      <ul className="border-t border-mineral">
        {sessions.map((session) => (
          <li
            key={session.id}
            className="flex flex-wrap items-center justify-between gap-4 border-b border-mineral py-4"
          >
            <div className="min-w-0">
              <p className="font-medium">
                {session.device}
                {session.current && ' (this one)'}
              </p>
              <p className="text-small text-graphite">
                {methods[session.auth_method]}
                {session.mfa_verified && ' with a second step'} · last active{' '}
                <DateTime value={session.last_seen_at} hideWeekday />
                {session.ip_address && ` · ${session.ip_address}`}
              </p>
            </div>
            {!session.current && (
              <Button
                variant="quiet"
                size="sm"
                disabled={form.busy}
                aria-label={`Sign out ${session.device}`}
                onClick={async () => {
                  const result = await form.run(() =>
                    unwrap(
                      api.DELETE('/v1/me/sessions/{id}', { params: { path: { id: session.id } } }),
                    ),
                  );
                  if (result) router.refresh();
                }}
              >
                Sign out
              </Button>
            )}
          </li>
        ))}
      </ul>
      {others.length > 1 && (
        <div>
          <Button
            variant="secondary"
            loading={form.busy}
            onClick={async () => {
              const result = await form.run(() =>
                unwrap(api.POST('/v1/me/sessions/revoke-others')),
              );
              if (result) router.refresh();
            }}
          >
            Sign out everywhere else
          </Button>
        </div>
      )}
    </div>
  );
}
