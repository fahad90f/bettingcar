import { AuthPage } from '@/components/auth/auth-page';
import { ConfirmEmail } from '@/components/auth/verify-forms';
import { LinkButton } from '@/components/ui/link';
import { Notice } from '@/components/ui/notice';
import { pageMetadata } from '@/lib/metadata';
import { routes } from '@/lib/routes';
import { getSession } from '@/lib/session';

export const metadata = {
  ...pageMetadata({ title: 'Confirm your email address', path: routes.verifyEmail, noindex: true }),
  // The address of this page holds a single-use token.
  referrer: 'no-referrer' as const,
};

export default async function VerifyEmailPage({
  searchParams,
}: {
  searchParams: Promise<{ token?: string }>;
}) {
  const { token } = await searchParams;
  const session = await getSession();
  return (
    <AuthPage
      title="Confirm your email address"
      lead={token ? 'One click, and this address is yours on your account.' : undefined}
    >
      {token ? (
        <ConfirmEmail token={token} signedIn={session.state === 'signed_in'} />
      ) : (
        <Notice
          tone="attention"
          title="This link is incomplete"
          actions={<LinkButton href={routes.verifyContact}>Send a new link</LinkButton>}
        >
          Open the link from your email again, or ask for a new one.
        </Notice>
      )}
    </AuthPage>
  );
}
