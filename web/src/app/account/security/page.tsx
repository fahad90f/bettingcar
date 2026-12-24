import {
  AuthenticatorPanel,
  PasskeyList,
  PasswordForm,
  SessionList,
} from '@/components/account/security-panels';
import { AreaHeading } from '@/components/layout/area-heading';
import { Notice } from '@/components/ui/notice';
import { StatusLabel } from '@/components/ui/status-label';
import { Heading } from '@/components/ui/typography';
import { serverApi, unwrap } from '@/lib/api/server';
import { pageMetadata } from '@/lib/metadata';
import { routes } from '@/lib/routes';
import { requireUser } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Security',
  path: routes.accountSecurity,
  noindex: true,
});

export default async function SecurityPage() {
  const session = await requireUser();
  const api = await serverApi();
  const [account, passkeys, sessions] = await Promise.all([
    unwrap(api.GET('/v1/me')),
    unwrap(api.GET('/v1/me/passkeys')),
    unwrap(api.GET('/v1/me/sessions')),
  ]);
  const { security } = account;
  return (
    <>
      <AreaHeading title="Security" lead="How you sign in, and where you are signed in." />
      {session.mfa.required && !session.mfa.verified && (
        <Notice tone="attention" title="Staff need a second step" className="mb-10">
          {session.mfa.enrolled
            ? 'Sign in again with your authenticator app or passkey to open the staff area.'
            : 'Add an authenticator app or a passkey, then sign in with it. The staff area opens after that.'}
        </Notice>
      )}
      <div className="flex flex-col gap-12">
        <section aria-labelledby="passkeys">
          <Heading level={2} size="title-3" id="passkeys" className="mb-2">
            Passkeys
          </Heading>
          <p className="mb-5 max-w-lg text-graphite">
            Sign in with your fingerprint, face or device PIN. A passkey cannot be guessed or typed
            into the wrong site.
          </p>
          <PasskeyList passkeys={passkeys.items} />
        </section>
        <section aria-labelledby="authenticator" className="border-t border-mineral pt-8">
          <div className="mb-4 flex max-w-lg flex-wrap items-baseline justify-between gap-3">
            <Heading level={2} size="title-3" id="authenticator">
              Authenticator app
            </Heading>
            <StatusLabel tone={security.totp_enabled ? 'positive' : 'inactive'}>
              {security.totp_enabled ? 'On' : 'Off'}
            </StatusLabel>
          </div>
          <AuthenticatorPanel
            enabled={security.totp_enabled}
            codesLeft={security.recovery_codes_remaining}
          />
        </section>
        <section aria-labelledby="password" className="border-t border-mineral pt-8">
          <Heading level={2} size="title-3" id="password" className="mb-4">
            Password
          </Heading>
          <PasswordForm hasPassword={security.has_password} />
        </section>
        <section aria-labelledby="sessions" className="border-t border-mineral pt-8">
          <Heading level={2} size="title-3" id="sessions" className="mb-4">
            Where you are signed in
          </Heading>
          <SessionList sessions={sessions.items} />
        </section>
      </div>
    </>
  );
}
