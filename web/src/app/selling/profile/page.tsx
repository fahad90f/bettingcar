import { AreaHeading } from '@/components/layout/area-heading';
import { getSellerProfile } from '@/components/selling/seller-data';
import { SellerForm } from '@/components/selling/seller-form';
import { DateTime } from '@/components/ui/date-time';
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { LinkButton } from '@/components/ui/link';
import { Notice } from '@/components/ui/notice';
import { StatusLabel, type StatusTone } from '@/components/ui/status-label';
import type { Schema } from '@/lib/api/types';
import { pageMetadata } from '@/lib/metadata';
import { routes, safeNextPath, withNextPath } from '@/lib/routes';
import { requireUser } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Seller profile',
  path: routes.sellingProfile,
  noindex: true,
});

const statuses: Record<Schema<'SellerStatus'>, { tone: StatusTone; label: string }> = {
  draft: { tone: 'inactive', label: 'Not sent yet' },
  pending: { tone: 'neutral', label: 'Being reviewed' },
  verified: { tone: 'positive', label: 'Approved' },
  rejected: { tone: 'attention', label: 'Not approved' },
  suspended: { tone: 'critical', label: 'Suspended' },
};

export default async function SellerProfilePage({
  searchParams,
}: {
  searchParams: Promise<{ next?: string }>;
}) {
  const session = await requireUser();
  const next = safeNextPath((await searchParams).next, '');
  const profile = await getSellerProfile();
  const status = statuses[profile.status];
  const verified = session.email_verified && session.phone_verified;
  const sent = profile.status === 'pending' || profile.status === 'verified';
  return (
    <>
      <AreaHeading
        title="Seller profile"
        lead="Staff check once who is selling. Buyers see only whether you are a private person or a dealer."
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
                href={withNextPath(
                  routes.verifyContact,
                  next ? withNextPath(routes.sellingProfile, next) : routes.sellingProfile,
                )}
              >
                Verify now
              </LinkButton>
            }
          >
            We need a verified email address and mobile number before you send this.
          </Notice>
        )}
        {(profile.status === 'rejected' || profile.status === 'suspended') && (
          <Notice
            tone={profile.status === 'rejected' ? 'attention' : 'error'}
            title={
              profile.status === 'rejected'
                ? 'Staff did not approve your profile'
                : 'Your seller profile is suspended'
            }
          >
            <p>{profile.decision_reason ?? 'Contact us for the reason.'}</p>
            <p className="mt-1">
              {profile.status === 'rejected'
                ? 'Correct the details and send them again.'
                : 'You cannot start or submit a listing while it is.'}
            </p>
          </Notice>
        )}
        {sent && next && (
          <Notice
            tone="success"
            title="Your profile has been sent"
            actions={
              <LinkButton size="sm" href={next}>
                Back to your listing
              </LinkButton>
            }
          >
            That is all we need from you here.
          </Notice>
        )}
        {profile.status === 'pending' && (
          <Notice title="Staff are reviewing your details">
            We tell you by notification and email as soon as they have decided. You can prepare and
            submit a listing in the meantime.
          </Notice>
        )}
      </div>
      {profile.editable ? (
        <SellerForm profile={profile} />
      ) : (
        <DescriptionList className="max-w-2xl">
          <DescriptionItem label="Selling as">
            {profile.seller_type === 'dealer' ? 'A dealer' : 'A private person'}
          </DescriptionItem>
          {profile.seller_type === 'dealer' && (
            <DescriptionItem label="Trading name">{profile.business_name}</DescriptionItem>
          )}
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
          {profile.decided_at && (
            <DescriptionItem label="Decided">
              <DateTime value={profile.decided_at} />
            </DescriptionItem>
          )}
        </DescriptionList>
      )}
    </>
  );
}
