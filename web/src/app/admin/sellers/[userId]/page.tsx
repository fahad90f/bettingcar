import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import { cache } from 'react';
import { adminAccess } from '@/components/admin/access';
import { ConcernList } from '@/components/admin/concern-list';
import { IdentityDocument, LastDecision, SameIdentity } from '@/components/admin/identity-facts';
import { isRecordId } from '@/components/admin/list-query.logic';
import { teamRoleLabels } from '@/components/admin/labels';
import { PersonRef } from '@/components/admin/person-ref';
import { identityConcerns, sellerDecisions } from '@/components/admin/profile-decision.logic';
import { readRecord } from '@/components/admin/read';
import { AsideGroup, RecordLayout } from '@/components/admin/record-layout';
import { RecordSection } from '@/components/admin/record-section';
import { RecordStatus } from '@/components/admin/record-status';
import { SellerDecision } from '@/components/admin/seller-decision';
import { AreaHeading } from '@/components/layout/area-heading';
import { sellerTypeLabels } from '@/components/lot/labels';
import { DataTable } from '@/components/ui/data-table';
import { DateTime } from '@/components/ui/date-time';
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { TextLink } from '@/components/ui/link';
import { Text } from '@/components/ui/typography';
import { serverApi } from '@/lib/api/server';
import { pageMetadata } from '@/lib/metadata';
import { can } from '@/lib/permissions';
import { adminRecordPath, routes, withQuery } from '@/lib/routes';
import { requireStaff } from '@/lib/session';

interface SellerPageProps {
  params: Promise<{ userId: string }>;
}

const getSeller = cache(async (userId: string) => {
  if (!isRecordId(userId)) notFound();
  const api = await serverApi();
  return readRecord(
    api.GET('/v1/admin/seller-profiles/{user_id}', { params: { path: { user_id: userId } } }),
  );
});

export async function generateMetadata({ params }: SellerPageProps): Promise<Metadata> {
  await requireStaff(...adminAccess.sellers);
  const { userId } = await params;
  const seller = await getSeller(userId);
  return pageMetadata({
    title: `Seller: ${seller.user.display_name}`,
    path: adminRecordPath('seller', userId),
    noindex: true,
  });
}

export default async function SellerPage({ params }: SellerPageProps) {
  const session = await requireStaff(...adminAccess.sellers);
  const seller = await getSeller((await params).userId);
  const own = seller.user.id === session.user.id;
  const onTeam = seller.team.some((member) => member.user.id === session.user.id);
  const waiting = seller.status === 'pending';

  return (
    <>
      <AreaHeading
        breadcrumbs={[
          { label: 'Sellers', href: routes.adminSellers },
          { label: seller.user.display_name },
        ]}
        title={seller.business_name ?? seller.legal_name ?? seller.user.display_name}
        lead={<RecordStatus kind="seller" value={seller.status} />}
      />
      <RecordLayout
        aside={
          <>
            <AsideGroup title={waiting ? 'Decide' : 'Decision'}>
              {waiting && (
                <ConcernList
                  concerns={identityConcerns(seller)}
                  clear="Nothing in the record speaks against this seller. Compare the document with the name and the last four characters of the identity number."
                />
              )}
              {own || onTeam ? (
                <Text size="small" tone="muted">
                  {own ? 'This is your own profile.' : 'You are on this seller’s team.'} Somebody
                  else has to decide.
                </Text>
              ) : sellerDecisions(seller.status).length > 0 ? (
                <SellerDecision userId={seller.user.id} status={seller.status} />
              ) : (
                <Text size="small" tone="muted">
                  {seller.status === 'rejected'
                    ? 'The seller can correct the profile and submit it again. There is nothing to decide until then.'
                    : 'This profile has not been submitted, so there is nothing to decide.'}
                </Text>
              )}
            </AsideGroup>
            <AsideGroup title="So far">
              <div className="w-full">
                <LastDecision profile={seller} />
              </div>
            </AsideGroup>
          </>
        }
      >
        <RecordSection title="Identity">
          <DescriptionList>
            <DescriptionItem label="Legal name">{seller.legal_name}</DescriptionItem>
            <DescriptionItem
              label="Identity number"
              note="Only the last four characters are ever shown."
            >
              {seller.national_id_last4 && (
                <span className="tabular">ends in {seller.national_id_last4}</span>
              )}
            </DescriptionItem>
            <DescriptionItem label="Identity document">
              <IdentityDocument document={seller.identity_document} />
            </DescriptionItem>
            <DescriptionItem label="Same identity number on">
              <SameIdentity accounts={seller.same_identity_accounts} />
            </DescriptionItem>
          </DescriptionList>
        </RecordSection>

        <RecordSection title="Seller">
          <DescriptionList>
            <DescriptionItem label="Type">{sellerTypeLabels[seller.seller_type]}</DescriptionItem>
            {seller.seller_type === 'dealer' && (
              <DescriptionItem label="Trading name">{seller.business_name}</DescriptionItem>
            )}
            <DescriptionItem label="Address">{seller.address_line}</DescriptionItem>
            <DescriptionItem label="City">{seller.city}</DescriptionItem>
            {can(session, ...adminAccess.listings) && (
              <DescriptionItem label="Listings">
                <TextLink
                  href={withQuery(routes.adminListings, { status: 'all', q: seller.user.email })}
                >
                  All listings of this seller
                </TextLink>
              </DescriptionItem>
            )}
          </DescriptionList>
        </RecordSection>

        <RecordSection title="Account">
          <DescriptionList>
            <DescriptionItem label="Account">
              <PersonRef user={seller.user} />
            </DescriptionItem>
            <DescriptionItem label="Account status">
              <RecordStatus kind="account" value={seller.account_status} />
            </DescriptionItem>
            <DescriptionItem label="Email address">
              {seller.email_verified ? 'Verified' : 'Not verified'}
            </DescriptionItem>
            <DescriptionItem label="Mobile number">
              {seller.phone_verified ? 'Verified' : 'Not verified'}
            </DescriptionItem>
            <DescriptionItem label="Profile created">
              <DateTime value={seller.created_at} />
            </DescriptionItem>
          </DescriptionList>
        </RecordSection>

        <RecordSection
          title="Team"
          lead="People who act for this seller. None of them can ever bid on the seller’s lots."
        >
          <DataTable
            caption="Team members"
            hideCaption
            columns={[
              {
                id: 'member',
                header: 'Member',
                lead: true,
                cell: (member) => <PersonRef user={member.user} />,
              },
              { id: 'role', header: 'Role', cell: (member) => teamRoleLabels[member.role] },
              {
                id: 'added',
                header: 'Added',
                cell: (member) => <DateTime value={member.added_at} hideWeekday />,
              },
            ]}
            rows={seller.team}
            rowKey={(member) => member.user.id}
            empty={<Text tone="muted">Nobody acts for this seller.</Text>}
          />
        </RecordSection>
      </RecordLayout>
    </>
  );
}
