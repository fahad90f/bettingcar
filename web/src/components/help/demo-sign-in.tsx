'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { Notice } from '@/components/ui/notice';
import { api, isApiError, resetCsrfToken, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { routes } from '@/lib/routes';

/** Signs in as a seeded demo account. The API offers this in local demo mode only. */
export function DemoSignIn({
  accounts,
  next,
}: {
  accounts: readonly Schema<'DevDemoAccount'>[];
  next?: string;
}) {
  const router = useRouter();
  const [busy, setBusy] = useState<string | null>(null);
  const [failure, setFailure] = useState<string | null>(null);

  async function signIn(account: Schema<'DevDemoAccount'>) {
    setBusy(account.email);
    setFailure(null);
    try {
      await unwrap(api.POST('/v1/dev/demo-login', { body: { email: account.email } }));
      resetCsrfToken();
      const home =
        account.staff_roles.length > 0
          ? routes.admin
          : account.seller_status
            ? routes.selling
            : routes.auctions;
      router.push(next ?? home);
      router.refresh();
    } catch (error) {
      setBusy(null);
      setFailure((isApiError(error) && error.detail) || 'The sign-in did not work.');
    }
  }

  return (
    <>
      {failure && (
        <Notice tone="error" live="assertive" className="mb-4">
          {failure}
        </Notice>
      )}
      <ul className="border-t border-mineral">
        {accounts.map((account) => (
          <li
            key={account.email}
            className="flex flex-wrap items-center justify-between gap-4 border-b border-mineral py-4"
          >
            <div className="min-w-0">
              <p className="font-semibold">{account.display_name}</p>
              <p className="text-small text-graphite">{account.summary}</p>
              <p className="text-small break-all text-graphite">{account.email}</p>
            </div>
            <Button
              variant="secondary"
              loading={busy === account.email}
              disabled={busy !== null}
              onClick={() => signIn(account)}
              aria-label={`Sign in as ${account.display_name}`}
            >
              Sign in
            </Button>
          </li>
        ))}
      </ul>
    </>
  );
}
