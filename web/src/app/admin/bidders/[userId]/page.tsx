import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import { cache } from 'react';
import { adminAccess } from '@/components/admin/access';
import { BidderDecision } from '@/components/admin/bidder-decision';
import { ConcernList } from '@/components/admin/concern-list';
import { IdentityDocument, LastDecision, SameIdentity } from '@/components/admin/identity-facts';
import { isRecordId } from '@/components/admin/list-query.logic';
import { PersonRef } from '@/components/admin/person-ref';
import { bidderDecisions, identityConcerns } from '@/components/admin/profile-decision.logic';
import { readRecord } from '@/components/admin/read';
import { AsideGroup, RecordLayout } from '@/components/admin/record-layout';
import { RecordSection } from '@/components/admin/record-section';
import { RecordStatus } from '@/components/admin/record-status';
import { AreaHeading } from '@/components/layout/area-heading';
import { DateTime } from '@/components/ui/date-time';
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { Money } from '@/components/ui/money';
import { Text } from '@/components/ui/typography';
import { serverApi } from '@/lib/api/server';
import { pageMetadata } from '@/lib/metadata';
import { adminRecordPath, routes } from '@/lib/routes';
import { requireStaff } from '@/lib/session';

interface BidderPageProps {
  params: Promise<{ userId: string }>;
}

const getBidder = cache(async (userId: string) => {
  if (!isRecordId(userId)) notFound();
  const api = await serverApi();
  return readRecord(
    api.GET('/v1/admin/bidder-profiles/{user_id}', { params: { path: { user_id: userId } } }),
  );
});

export async function generateMetadata({ params }: BidderPageProps): Promise<Metadata> {
  await requireStaff(...adminAccess.bidders);
  const { userId } = await params;
  const bidder = await getBidder(userId);
  return pageMetadata({
    title: `Bidder: ${bidder.user.display_name}`,
    path: adminRecordPath('bidder', userId),
    noindex: true,
  });
}

export default async function BidderPage({ params }: BidderPageProps) {
  const session = await requireStaff(...adminAccess.bidders);
  const bidder = await getBidder((await params).userId);
  const waiting = bidder.status === 'pending';

  return (
    <>
      <AreaHeading
        breadcrumbs={[
          { label: 'Bidders', href: routes.adminBidders },
          { label: bidder.user.display_name },
        ]}
        title={bidder.legal_name ?? bidder.user.display_name}
        lead={<RecordStatus kind="bidder" value={bidder.status} />}
      />
      <RecordLayout
        aside={
          <>
            <AsideGroup title={waiting ? 'Decide' : 'Decision'}>
              {waiting && (
                <ConcernList
                  concerns={identityConcerns(bidder, bidder.is_staff_account)}
                  clear="Nothing in the record speaks against this application. Compare the document with the name and the last four characters of the identity number."
                />
              )}
              {bidder.user.id === session.user.id ? (
                <Text size="small" tone="muted">
                  This is your own profile. Nobody decides their own.
                </Text>
              ) : bidderDecisions(bidder.status).length > 0 ? (
                <BidderDecision
                  userId={bidder.user.id}
                  status={bidder.status}
                  bidLimit={bidder.bid_limit}
                />
              ) : (
                <Text size="small" tone="muted">
                  {bidder.status === 'rejected'
                    ? 'The applicant can correct the profile and submit it again. There is nothing to decide until then.'
                    : 'This profile has not been submitted, so there is nothing to decide.'}
                </Text>
              )}
            </AsideGroup>
            <AsideGroup title="So far">
              <div className="w-full">
                <LastDecision profile={bidder} />
              </div>
            </AsideGroup>
          </>
        }
      >
        <RecordSection title="Identity">
          <DescriptionList>
            <DescriptionItem label="Legal name">{bidder.legal_name}</DescriptionItem>
            <DescriptionItem
              label="Identity number"
              note="Only the last four characters are ever shown."
            >
              {bidder.national_id_last4 && (
                <span className="tabular">ends in {bidder.national_id_last4}</span>
              )}
            </DescriptionItem>
            <DescriptionItem label="Identity document">
              <IdentityDocument document={bidder.identity_document} />
            </DescriptionItem>
            <DescriptionItem
              label="Same identity number on"
              note="A person may hold only one account."
            >
              <SameIdentity accounts={bidder.same_identity_accounts} />
            </DescriptionItem>
            <DescriptionItem label="Address">{bidder.address_line}</DescriptionItem>
            <DescriptionItem label="City">{bidder.city}</DescriptionItem>
          </DescriptionList>
        </RecordSection>

        <RecordSection
          title="Can this account bid?"
          lead="Bidding needs an approved profile and a verified email address and mobile number."
        >
          <DescriptionList>
            <DescriptionItem label="Account">
              <PersonRef user={bidder.user} />
            </DescriptionItem>
            <DescriptionItem label="Account status">
              <RecordStatus kind="account" value={bidder.account_status} />
            </DescriptionItem>
            <DescriptionItem label="Email address">
              {bidder.email_verified ? 'Verified' : 'Not verified'}
            </DescriptionItem>
            <DescriptionItem label="Mobile number">
              {bidder.phone_verified ? 'Verified' : 'Not verified'}
            </DescriptionItem>
            <DescriptionItem label="Staff account">
              {bidder.is_staff_account ? 'Yes, so it can never bid' : 'No'}
            </DescriptionItem>
            <DescriptionItem label="Bid limit">
              <Money
                value={bidder.bid_limit}
                fallback={bidder.status === 'approved' ? 'No limit' : 'None set'}
              />
            </DescriptionItem>
            <DescriptionItem label="Profile created">
              <DateTime value={bidder.created_at} />
            </DescriptionItem>
          </DescriptionList>
        </RecordSection>
      </RecordLayout>
    </>
  );
}
