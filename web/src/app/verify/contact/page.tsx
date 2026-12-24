import { AuthPage } from '@/components/auth/auth-page';
import { ResendEmail, VerifyPhone } from '@/components/auth/verify-forms';
import { LinkButton } from '@/components/ui/link';
import { StatusLabel } from '@/components/ui/status-label';
import { Heading, Text } from '@/components/ui/typography';
import { pageMetadata } from '@/lib/metadata';
import { routes, safeNextPath, withNextPath } from '@/lib/routes';
import { requireUser } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Verify your contact details',
  path: routes.verifyContact,
  noindex: true,
});

export default async function VerifyContactPage({
  searchParams,
}: {
  searchParams: Promise<{ next?: string }>;
}) {
  const next = safeNextPath((await searchParams).next, routes.account);
  const session = await requireUser();
  const done = session.email_verified && session.phone_verified;
  const approved = session.bidder_status === 'approved' || session.is_staff;
  return (
    <AuthPage
      title="Verify your contact details"
      lead="Bidding and selling need an email address and a mobile number that are really yours."
    >
      <ol className="border-t border-mineral">
        <li className="flex flex-col gap-4 border-b border-mineral py-6">
          <div className="flex flex-wrap items-baseline justify-between gap-3">
            <Heading level={2} size="title-3">
              Email address
            </Heading>
            <StatusLabel tone={session.email_verified ? 'positive' : 'attention'}>
              {session.email_verified ? 'Verified' : 'Waiting for you'}
            </StatusLabel>
          </div>
          <Text className="break-all">{session.user.email}</Text>
          {!session.email_verified && (
            <>
              <Text tone="muted">Open the link we sent to this address.</Text>
              <ResendEmail email={session.user.email} />
            </>
          )}
        </li>
        <li className="flex flex-col gap-4 border-b border-mineral py-6">
          <div className="flex flex-wrap items-baseline justify-between gap-3">
            <Heading level={2} size="title-3">
              Mobile number
            </Heading>
            <StatusLabel tone={session.phone_verified ? 'positive' : 'attention'}>
              {session.phone_verified ? 'Verified' : 'Not verified'}
            </StatusLabel>
          </div>
          {!session.phone_verified && <VerifyPhone />}
        </li>
      </ol>
      <div className="mt-8 flex flex-wrap gap-3">
        {done && !approved ? (
          <>
            <LinkButton href={withNextPath(routes.accountBidderApproval, next)}>
              Continue to bidder approval
            </LinkButton>
            <LinkButton href={next} variant="secondary">
              Later
            </LinkButton>
          </>
        ) : (
          <LinkButton href={next} variant={done ? 'primary' : 'secondary'}>
            {done ? 'Continue' : 'Do this later'}
          </LinkButton>
        )}
      </div>
    </AuthPage>
  );
}
