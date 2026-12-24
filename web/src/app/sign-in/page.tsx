import { redirect } from 'next/navigation';
import { AuthPage } from '@/components/auth/auth-page';
import { SignInForm } from '@/components/auth/sign-in-form';
import { TextLink } from '@/components/ui/link';
import { Notice } from '@/components/ui/notice';
import { isLocalEnv } from '@/lib/env';
import { pageMetadata } from '@/lib/metadata';
import { routes, safeNextPath, withNextPath } from '@/lib/routes';
import { getSession } from '@/lib/session';

export const metadata = pageMetadata({ title: 'Sign in', path: routes.signIn, noindex: true });

export default async function SignInPage({
  searchParams,
}: {
  searchParams: Promise<{ next?: string }>;
}) {
  const next = safeNextPath((await searchParams).next, routes.account);
  const session = await getSession();
  if (session.state === 'signed_in') redirect(next);
  return (
    <AuthPage
      title="Sign in"
      lead={next.startsWith('/lots/') ? 'You return to the lot afterwards.' : undefined}
    >
      <SignInForm next={next} />
      {isLocalEnv() && (
        <Notice title="Demonstration" className="mt-8">
          Try the product as an invented buyer, seller or member of staff:{' '}
          <TextLink href={withNextPath(routes.devAccounts, next)}>demo accounts</TextLink>.
        </Notice>
      )}
    </AuthPage>
  );
}
