import { redirect } from 'next/navigation';
import { AuthPage } from '@/components/auth/auth-page';
import { SignUpForm } from '@/components/auth/sign-up-form';
import { pageMetadata } from '@/lib/metadata';
import { routes, safeNextPath } from '@/lib/routes';
import { getSession } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Create an account',
  path: routes.signUp,
  noindex: true,
});

export default async function SignUpPage({
  searchParams,
}: {
  searchParams: Promise<{ next?: string }>;
}) {
  const next = safeNextPath((await searchParams).next, routes.account);
  const session = await getSession();
  if (session.state === 'signed_in') redirect(next);
  return (
    <AuthPage
      title="Create an account"
      lead="One account for buying and selling. To bid, you also verify your contact details and send your bidder details for approval."
    >
      <SignUpForm next={next} />
    </AuthPage>
  );
}
