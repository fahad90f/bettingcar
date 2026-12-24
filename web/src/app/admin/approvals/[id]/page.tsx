import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import { cache } from 'react';
import { adminAccess } from '@/components/admin/access';
import { AccountTitle } from '@/components/admin/account-title';
import { DecideApproval, WithdrawApproval } from '@/components/admin/approval-actions';
import { approvalEffects, approvalSituation } from '@/components/admin/approval.logic';
import { approvalActionLabels } from '@/components/admin/labels';
import { isRecordId } from '@/components/admin/list-query.logic';
import { LotRef } from '@/components/admin/lot-ref';
import { PersonRef } from '@/components/admin/person-ref';
import { readRecord } from '@/components/admin/read';
import { AsideGroup, RecordLayout } from '@/components/admin/record-layout';
import { RecordSection } from '@/components/admin/record-section';
import { RecordStatus } from '@/components/admin/record-status';
import { Statement } from '@/components/admin/statement';
import { AreaHeading } from '@/components/layout/area-heading';
import { DateTime } from '@/components/ui/date-time';
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { Notice } from '@/components/ui/notice';
import { Text } from '@/components/ui/typography';
import { serverApi } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { formatLot } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { requestTime } from '@/lib/request-time';
import { adminRecordPath, routes } from '@/lib/routes';
import { requireStaff } from '@/lib/session';

type Approval = Schema<'AdminApproval'>;

interface ApprovalPageProps {
  params: Promise<{ id: string }>;
}

const getApproval = cache(async (id: string) => {
  if (!isRecordId(id)) notFound();
  const api = await serverApi();
  return readRecord(api.GET('/v1/admin/approvals/{id}', { params: { path: { id } } }));
});

function titleOf({ action, auction, payout_destination: destination }: Approval): string {
  if (auction) return `${approvalActionLabels[action]}: ${formatLot(auction.lot_number)}`;
  if (destination) return `${approvalActionLabels[action]}: ${destination.seller.display_name}`;
  return approvalActionLabels[action];
}

export async function generateMetadata({ params }: ApprovalPageProps): Promise<Metadata> {
  await requireStaff(...adminAccess.approvals);
  const { id } = await params;
  return pageMetadata({
    title: titleOf(await getApproval(id)),
    path: adminRecordPath('approval', id),
    noindex: true,
  });
}

export default async function ApprovalPage({ params }: ApprovalPageProps) {
  const session = await requireStaff(...adminAccess.approvals);
  const approval = await getApproval((await params).id);
  const { auction, payout_destination: destination } = approval;
  const pending = approval.status === 'pending';
  const situation = approvalSituation(
    approval,
    { id: session.user.id, permissions: session.permissions },
    requestTime(),
  );
  const mine = approval.requested_by.id === session.user.id;

  return (
    <>
      <AreaHeading
        breadcrumbs={[
          { label: 'Approvals', href: routes.adminApprovals },
          { label: approvalActionLabels[approval.action] },
        ]}
        title={titleOf(approval)}
        lead={<RecordStatus kind="approval" value={approval.status} />}
      />
      <RecordLayout
        aside={
          pending ? (
            <AsideGroup title="Your decision">
              {situation.canDecide ? (
                <>
                  <Text size="small">
                    You are the second person. Approving carries the action out at once.
                  </Text>
                  <DecideApproval approvalId={approval.id} action={approval.action} />
                  <Text size="small" tone="muted">
                    Approving needs a fresh verification.
                  </Text>
                </>
              ) : (
                <Text size="small">{situation.explanation}</Text>
              )}
              {situation.canWithdraw && (
                <WithdrawApproval approvalId={approval.id} action={approval.action} />
              )}
            </AsideGroup>
          ) : (
            <AsideGroup title="Outcome">
              <Text size="small">{outcomeWords[approval.status]}</Text>
            </AsideGroup>
          )
        }
      >
        <RecordSection title="The request">
          <Statement
            label={mine ? 'Your reason' : `The reason of ${approval.requested_by.display_name}`}
          >
            {approval.reason}
          </Statement>
          <DescriptionList className="mt-5">
            <DescriptionItem label="First person">
              {approval.requested_by.display_name}
              {mine && ' (you)'}, <DateTime value={approval.requested_at} />
            </DescriptionItem>
            <DescriptionItem label="Second person">
              {approval.decided_by && approval.decided_at ? (
                <>
                  {approval.decided_by.display_name}, <DateTime value={approval.decided_at} />
                </>
              ) : pending ? (
                'Nobody yet'
              ) : (
                'Nobody decided'
              )}
            </DescriptionItem>
            {pending && (
              <DescriptionItem label="Expires">
                <DateTime value={approval.expires_at} />
              </DescriptionItem>
            )}
            {approval.decision_reason && (
              <DescriptionItem
                label={
                  approval.status === 'withdrawn'
                    ? 'Why it was withdrawn'
                    : 'Reason of the decision'
                }
              >
                {approval.decision_reason}
              </DescriptionItem>
            )}
            {approval.executed_at && (
              <DescriptionItem label="Carried out">
                <DateTime value={approval.executed_at} />
              </DescriptionItem>
            )}
          </DescriptionList>
        </RecordSection>

        {pending && (
          <RecordSection title="What each answer does">
            <DescriptionList>
              <DescriptionItem label="Approve">
                {approvalEffects[approval.action].approve}
              </DescriptionItem>
              <DescriptionItem label="Reject">
                {approvalEffects[approval.action].reject}
              </DescriptionItem>
              <DescriptionItem label="No answer in time">
                The request expires and nothing changes.
              </DescriptionItem>
            </DescriptionList>
          </RecordSection>
        )}

        {auction && (
          <RecordSection title="The lot">
            <DescriptionList>
              <DescriptionItem label="Lot">
                <LotRef auction={auction} />
              </DescriptionItem>
              <DescriptionItem label="Status now">
                <RecordStatus kind="auction" value={auction.status} />
              </DescriptionItem>
            </DescriptionList>
          </RecordSection>
        )}

        {destination && (
          <RecordSection
            title="The bank account"
            lead="Only the last four characters of an account number are ever shown."
          >
            <DescriptionList>
              <DescriptionItem label="Seller">
                <PersonRef user={destination.seller} />
              </DescriptionItem>
              <DescriptionItem label="Legal name on the profile">
                {destination.seller_legal_name ?? 'Not given'}
              </DescriptionItem>
              <DescriptionItem label="Business name on the profile">
                {destination.seller_business_name ?? 'None'}
              </DescriptionItem>
              <DescriptionItem label="Name on the account">
                <AccountTitle destination={destination} />
              </DescriptionItem>
              <DescriptionItem label="Account">
                {destination.bank_name}, ending in {destination.iban_last4}
              </DescriptionItem>
              <DescriptionItem label="Replaces">
                {destination.replaces
                  ? `${destination.replaces.bank_name}, ending in ${destination.replaces.iban_last4}, held by ${destination.replaces.account_title}`
                  : 'Nothing: it is this seller’s first account'}
              </DescriptionItem>
            </DescriptionList>
            {pending && destination.replaces && (
              <Notice
                tone="attention"
                title="Confirm a change of account with the seller"
                className="mt-5"
              >
                Call a telephone number we already had, not one from the request. Somebody else may
                have asked for the change.
              </Notice>
            )}
          </RecordSection>
        )}
      </RecordLayout>
    </>
  );
}

const outcomeWords: Record<Approval['status'], string> = {
  pending: 'It waits for the second person.',
  approved: 'Two people agreed, and the action was carried out.',
  rejected: 'The second person refused. Nothing was changed.',
  withdrawn: 'The person who asked took the request back. Nothing was changed.',
  expired: 'Nobody decided in time. Nothing was changed.',
};
