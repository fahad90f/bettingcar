import type { ReactNode } from 'react';
import { AreaHeading } from '@/components/layout/area-heading';
import { PayoutForm } from '@/components/selling/payout-form';
import { getSellerProfile } from '@/components/selling/seller-data';
import { DateTime } from '@/components/ui/date-time';
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { LinkButton } from '@/components/ui/link';
import { Notice } from '@/components/ui/notice';
import { StatusLabel, type StatusTone } from '@/components/ui/status-label';
import { Heading, Text } from '@/components/ui/typography';
import { serverApi, unwrap } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { pageMetadata } from '@/lib/metadata';
import { routes, withNextPath } from '@/lib/routes';
import { requireUser } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Payout account',
  path: routes.sellingPayout,
  noindex: true,
});

function Destination({
  id,
  title,
  tone,
  state,
  destination,
  children,
}: {
  id: string;
  title: string;
  tone: StatusTone;
  state: string;
  destination: Schema<'PayoutDestination'>;
  children?: ReactNode;
}) {
  return (
    <section aria-labelledby={id} className="max-w-2xl">
      <div className="mb-3 flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
        <Heading level={2} size="title-3" id={id}>
          {title}
        </Heading>
        <StatusLabel tone={tone}>{state}</StatusLabel>
      </div>
      {children}
      <DescriptionList>
        <DescriptionItem label="Bank">{destination.bank_name}</DescriptionItem>
        <DescriptionItem label="In the name of">{destination.account_title}</DescriptionItem>
        <DescriptionItem label="IBAN">Ending in {destination.iban_last4}</DescriptionItem>
        <DescriptionItem label="Requested">
          <DateTime value={destination.requested_at} />
        </DescriptionItem>
        {destination.activated_at && (
          <DescriptionItem label="In use since">
            <DateTime value={destination.activated_at} />
          </DescriptionItem>
        )}
      </DescriptionList>
    </section>
  );
}

function RequestSection({
  session,
  profile,
  payout,
}: {
  session: { email_verified: boolean };
  profile: Schema<'SellerProfile'>;
  payout: Schema<'SellerPayoutDestination'>;
}) {
  // One request at a time: the details of a waiting one cannot be edited either.
  if (payout.pending) return null;
  const title = payout.active ? 'Change the account' : 'Request an account';
  let content: ReactNode;
  if (profile.status === 'suspended') {
    content = (
      <Notice tone="error" title="Your seller profile is suspended">
        You cannot change the account while it is.
      </Notice>
    );
  } else if (profile.status === 'draft') {
    content = (
      <Notice
        tone="attention"
        title="Send your seller profile first"
        actions={
          <LinkButton size="sm" href={withNextPath(routes.sellingProfile, routes.sellingPayout)}>
            Go to your profile
          </LinkButton>
        }
      >
        Staff compare the name on the account with the seller’s.
      </Notice>
    );
  } else if (!session.email_verified) {
    content = (
      <Notice
        tone="attention"
        title="Verify your email address first"
        actions={
          <LinkButton size="sm" href={withNextPath(routes.verifyContact, routes.sellingPayout)}>
            Verify now
          </LinkButton>
        }
      />
    );
  } else {
    content = <PayoutForm replacing={payout.active !== null} />;
  }
  return (
    <section aria-labelledby="request-title" className="max-w-2xl">
      <Heading level={2} size="title-3" id="request-title">
        {title}
      </Heading>
      <Text tone="muted" className="mt-1 mb-5">
        {payout.active
          ? 'The account above stays in use until staff have approved the new one.'
          : 'Proceeds can be paid out only once staff have approved an account.'}
      </Text>
      {content}
    </section>
  );
}

export default async function PayoutPage() {
  const session = await requireUser();
  const api = await serverApi();
  const [profile, payout] = await Promise.all([
    getSellerProfile(),
    unwrap(api.GET('/v1/seller/payout-destination')),
  ]);
  const { active, pending, last_rejected: rejected } = payout;
  return (
    <>
      <AreaHeading
        title="Payout account"
        lead="The bank account the proceeds of your sales are sent to."
      />
      <div className="flex flex-col gap-12">
        {active && (
          <Destination
            id="active-title"
            title="Account in use"
            tone="positive"
            state="Approved"
            destination={active}
          />
        )}
        {pending && (
          <Destination
            id="pending-title"
            title="Requested account"
            tone="neutral"
            state="Waiting for approval"
            destination={pending}
          >
            <Text tone="muted" className="mb-4">
              Nothing is sent to it before two members of staff have approved it. The details cannot
              be edited: if something is wrong, wait for the decision and request the account again.
            </Text>
          </Destination>
        )}
        {rejected && !pending && (
          <Destination
            id="rejected-title"
            title="Last request"
            tone="attention"
            state="Not approved"
            destination={rejected}
          >
            {rejected.rejection_reason && (
              <Text className="mb-4 whitespace-pre-line">{rejected.rejection_reason}</Text>
            )}
          </Destination>
        )}
        <RequestSection session={session} profile={profile} payout={payout} />
        <section aria-labelledby="approval-title" className="max-w-2xl">
          <Heading level={2} size="title-3" id="approval-title">
            Why this takes two people
          </Heading>
          <Text tone="muted" className="mt-2">
            Changing where the money goes is what a thief with your password would try first. So you
            prove who you are again, one member of staff checks the account and asks for approval,
            and a second one, never the same person, gives it. We tell you what they decided. If you
            get such a message without having asked for a change, contact us at once.
          </Text>
        </section>
      </div>
    </>
  );
}
