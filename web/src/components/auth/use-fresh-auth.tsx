'use client';

import { KeyRound } from 'lucide-react';
import { useRef, useState, type ReactNode } from 'react';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogBody,
  DialogClose,
  DialogContent,
  DialogFooter,
} from '@/components/ui/dialog';
import { Field } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { Icon } from '@/components/ui/icon';
import { Input } from '@/components/ui/input';
import { api, isApiError, resetCsrfToken, unwrap } from '@/lib/api/client';
import { FormProblem } from './form-problem';
import { PasskeyCancelled, reauthenticateWithPasskey } from './passkey';
import { usePasskeySupport } from './sign-in-form';
import { useSubmission } from './use-submission';

/** The person closed the dialog instead of proving who they are. Nothing was changed. */
export class FreshAuthCancelled extends Error {}

/**
 * Runs actions the API allows only shortly after the person has proved who they are: a
 * payout account, a second factor, a payout release. The action is tried first; when
 * the API asks for a fresh verification the dialog opens, and the action runs again
 * once it succeeds. Render `dialog` anywhere in the component.
 *
 *   const { dialog, withFreshAuth } = useFreshAuth();
 *   await withFreshAuth(() => unwrap(api.POST('/v1/seller/payout-destination', { body })));
 *
 * Rejects with FreshAuthCancelled when the dialog is closed without verifying.
 */
export function useFreshAuth(): {
  dialog: ReactNode;
  withFreshAuth: <T>(action: () => Promise<T>) => Promise<T>;
} {
  const [open, setOpen] = useState(false);
  const waiting = useRef<{ resolve: () => void; reject: (reason: Error) => void } | null>(null);

  async function withFreshAuth<T>(action: () => Promise<T>): Promise<T> {
    try {
      return await action();
    } catch (error) {
      if (!isApiError(error, 'reauth_required')) throw error;
    }
    await new Promise<void>((resolve, reject) => {
      waiting.current = { resolve, reject };
      setOpen(true);
    });
    return action();
  }

  const settle = (verified: boolean) => {
    setOpen(false);
    if (verified) waiting.current?.resolve();
    else waiting.current?.reject(new FreshAuthCancelled());
    waiting.current = null;
  };

  return {
    withFreshAuth,
    dialog: (
      <Dialog open={open} onOpenChange={(next) => !next && settle(false)}>
        <DialogContent
          title="Confirm it is you"
          description="This change affects your account’s security or money, so we check again."
          size="sm"
        >
          {open && <FreshAuthForm onVerified={() => settle(true)} />}
        </DialogContent>
      </Dialog>
    ),
  };
}

/**
 * Asks for the password or a passkey, inside a dialog whose title and description say
 * why. "Cancel" closes that dialog.
 */
export function FreshAuthForm({ onVerified }: { onVerified: () => void }) {
  const form = useSubmission();
  const passkeys = usePasskeySupport();
  const [needsCode, setNeedsCode] = useState(false);

  async function submit(data: FormData) {
    const password = String(data.get('password') ?? '');
    const code = String(data.get('code') ?? '').replace(/\s/g, '');
    if (!password || (needsCode && !code)) {
      form.reject({
        ...(password ? {} : { password: 'Enter your password.' }),
        ...(needsCode && !code ? { code: 'Enter the code from your app.' } : {}),
      });
      return;
    }
    const result = await form.run(
      () => unwrap(api.POST('/v1/auth/reauth', { body: { password, ...(code ? { code } : {}) } })),
      (error) => {
        if (error.code !== 'code_required') return undefined;
        setNeedsCode(true);
        return 'Your account has an authenticator app. Enter its current code as well.';
      },
    );
    if (result) {
      resetCsrfToken();
      onVerified();
    }
  }

  return (
    <Form onSubmit={submit}>
      <DialogBody className="flex flex-col gap-5">
        <FormProblem message={form.message} />
        <Field label="Password" error={form.fields.password}>
          <Input name="password" type="password" autoComplete="current-password" maxLength={128} />
        </Field>
        {needsCode && (
          <Field label="Authenticator code" error={form.fields.code}>
            <Input
              name="code"
              inputMode="numeric"
              autoComplete="one-time-code"
              maxLength={9}
              className="tabular"
            />
          </Field>
        )}
        {passkeys && (
          <Button
            variant="secondary"
            iconStart={<Icon icon={KeyRound} />}
            disabled={form.busy}
            onClick={async () => {
              const result = await form.run(async () => {
                try {
                  return await reauthenticateWithPasskey();
                } catch (error) {
                  if (error instanceof PasskeyCancelled) return undefined;
                  throw error;
                }
              });
              if (result) {
                resetCsrfToken();
                onVerified();
              }
            }}
          >
            Use a passkey instead
          </Button>
        )}
      </DialogBody>
      <DialogFooter>
        <DialogClose asChild>
          <Button variant="secondary">Cancel</Button>
        </DialogClose>
        <Button type="submit" loading={form.busy} loadingLabel="Checking">
          Confirm
        </Button>
      </DialogFooter>
    </Form>
  );
}
