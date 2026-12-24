import { BidderForm } from '@/components/account/bidder-form';
import { AreaHeading } from '@/components/layout/area-heading';
import { DateTime } from '@/components/ui/date-time';
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { LinkButton } from '@/components/ui/link';
import { Money } from '@/components/ui/money';
import { Notice } from '@/components/ui/notice';
import { StatusLabel, type StatusTone } from '@/components/ui/status-label';
import { serverApi, unwrap } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { pageMetadata } from '@/lib/metadata';
import { routes, safeNextPath, withNextPath } from '@/lib/routes';
import { requireUser } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Bidder approval',
  path: routes.accountBidderApproval,
  noindex: true,
});

const statuses: Record<Schema<'BidderStatus'>, { tone: StatusTone; label: string }> = {
  draft: { tone: 'inactive', label: 'Not sent yet' },
  pending: { tone: 'attention', label: 'Being reviewed' },
  approved: { tone: 'positive', label: 'Approved' },
  rejected: { tone: 'critical', label: 'Not approved' },
  suspended: { tone: 'critical', label: 'Suspended' },
};

export default async function BidderApprovalPage({
  searchParams,
}: {
  searchParams: Promise<{ next?: string }>;
}) {
  const session = await requireUser();
  const next = safeNextPath((await searchParams).next, '');
  if (session.is_staff) {
    return (
      <>
        <AreaHeading title="Bidder approval" />
        <Notice title="Staff accounts cannot bid">
          Members of staff may not bid on this site, on any lot.
        </Notice>
      </>
    );
  }
  const api = await serverApi();
  const profile = await unwrap(api.GET('/v1/me/bidder-profile'));
  const status = statuses[profile.status];
  const verified = session.email_verified && session.phone_verified;
  return (
    <>
      <AreaHeading
        title="Bidder approval"
        lead="Staff approve every bidder once. Afterwards you can bid on any lot."
        actions={<StatusLabel tone={status.tone}>{status.label}</StatusLabel>}
      />
      <div className="mb-8 flex max-w-2xl flex-col gap-4 empty:hidden">
        {!verified && profile.editable && (
          <Notice
            tone="attention"
            title="Verify your contact details first"
            actions={
              <LinkButton
                size="sm"
                href={withNextPath(routes.verifyContact, routes.accountBidderApproval)}
              >
                Verify now
              </LinkButton>
            }
          >
            We need a verified email address and mobile number before you send this.
          </Notice>
        )}
        {(profile.status === 'rejected' || profile.status === 'suspended') && (
          <Notice tone="error" title={profile.status === 'rejected' ? 'Not approved' : 'Suspended'}>
            {profile.decision_reason ?? 'Contact us for the reason.'}
            {profile.status === 'rejected' && ' You can correct the details and send them again.'}
          </Notice>
        )}
        {profile.status === 'pending' && (
          <Notice title="Staff are reviewing your details">
            We tell you by notification and email as soon as they have decided.
          </Notice>
        )}
        {profile.status === 'approved' && next && (
          <Notice
            tone="success"
            title="You can bid"
            actions={
              <LinkButton size="sm" href={next}>
                Back to the lot
              </LinkButton>
            }
          />
        )}
      </div>
      {profile.editable ? (
        <BidderForm profile={profile} />
      ) : (
        <DescriptionList className="max-w-2xl">
          <DescriptionItem label="Legal name">{profile.legal_name}</DescriptionItem>
          <DescriptionItem label="Address">{profile.address_line}</DescriptionItem>
          <DescriptionItem label="City">{profile.city}</DescriptionItem>
          <DescriptionItem label="Identity number">
            {profile.national_id_last4 && `Ending in ${profile.national_id_last4}`}
          </DescriptionItem>
          {profile.submitted_at && (
            <DescriptionItem label="Sent">
              <DateTime value={profile.submitted_at} />
            </DescriptionItem>
          )}
          {profile.bid_limit && (
            <DescriptionItem label="Bid limit">
              <Money value={profile.bid_limit} />
            </DescriptionItem>
          )}
        </DescriptionList>
      )}
    </>
  );
}
