import { adminAccess } from '@/components/admin/access';
import { approvalPermissions } from '@/components/admin/approval.logic';
import { approvalActionLabels } from '@/components/admin/labels';
import { ALL, choice, pageNumber, type SearchParams } from '@/components/admin/list-query.logic';
import { ListToolbar } from '@/components/admin/list-toolbar';
import { RecordList } from '@/components/admin/record-list';
import { RecordStatus } from '@/components/admin/record-status';
import { Since } from '@/components/admin/since';
import { statusOptions } from '@/components/admin/status';
import { AreaHeading } from '@/components/layout/area-heading';
import type { DataTableColumn } from '@/components/ui/data-table';
import { DateTime } from '@/components/ui/date-time';
import { TextLink } from '@/components/ui/link';
import { serverApi, unwrap } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { formatLot } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { can } from '@/lib/permissions';
import { adminRecordPath, routes } from '@/lib/routes';
import { requireStaff } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Approvals',
  path: routes.adminApprovals,
  noindex: true,
});

type Approval = Schema<'AdminApproval'>;

const statuses = ['pending', 'approved', 'rejected', 'withdrawn', 'expired', ALL] as const;

function subject({ auction, payout_destination: destination }: Approval): string {
  if (auction) return `${formatLot(auction.lot_number)}, ${auction.title}`;
  if (destination) return `Bank account of ${destination.seller.display_name}`;
  return 'The record is gone';
}

const columns = (viewer: string): readonly DataTableColumn<Approval>[] => [
  {
    id: 'request',
    header: 'Request',
    lead: true,
    cell: (approval) => (
      <span className="inline-flex min-w-0 flex-col">
        <TextLink href={adminRecordPath('approval', approval.id)}>
          {approvalActionLabels[approval.action]}
        </TextLink>
        <span className="text-small text-graphite">{subject(approval)}</span>
      </span>
    ),
  },
  {
    id: 'requested_by',
    header: 'Asked for by',
    cell: ({ requested_by: by }) => (by.id === viewer ? 'You' : by.display_name),
  },
  {
    id: 'status',
    header: 'Status',
    cell: (approval) => (
      <span className="inline-flex flex-col max-md:items-end">
        <RecordStatus kind="approval" value={approval.status} />
        {approval.can_decide && <span className="text-small text-graphite">You can decide it</span>}
      </span>
    ),
  },
  {
    id: 'requested',
    header: 'Asked',
    cell: (approval) => <Since value={approval.requested_at} />,
  },
  {
    id: 'expires',
    header: 'Expires',
    cell: (approval) =>
      approval.status === 'pending' ? (
        <DateTime value={approval.expires_at} hideWeekday />
      ) : (
        <span className="text-graphite">Closed</span>
      ),
  },
];

export default async function ApprovalsPage({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  const session = await requireStaff(...adminAccess.approvals);
  const query = await searchParams;
  const actions = (Object.keys(approvalPermissions) as Approval['action'][]).filter((action) =>
    can(session, approvalPermissions[action].request, approvalPermissions[action].approve),
  );
  const status = choice(query, 'status', statuses, 'pending');
  const action = choice(query, 'action', actions, ALL);

  const api = await serverApi();
  const list = await unwrap(
    api.GET('/v1/admin/approvals', {
      params: {
        query: {
          status: status === ALL ? undefined : status,
          action: action === ALL ? undefined : action,
          page: pageNumber(query),
        },
      },
    }),
  );

  return (
    <>
      <AreaHeading
        title="Approvals"
        lead="Two things nobody may do alone: cancel a live lot, and change where a seller is paid. One person asks, a different one approves, and approving carries it out."
      />
      <ListToolbar
        filters={[
          {
            name: 'status',
            label: 'Status',
            fallback: 'pending',
            options: [...statusOptions('approval'), { value: ALL, label: 'Every status' }],
          },
          ...(actions.length > 1
            ? [
                {
                  name: 'action',
                  label: 'Request',
                  fallback: ALL,
                  options: [
                    { value: ALL, label: 'Every request' },
                    ...actions.map((value) => ({ value, label: approvalActionLabels[value] })),
                  ],
                },
              ]
            : []),
        ]}
      />
      <RecordList
        caption="Two-person requests"
        noun="request"
        order="Newest first"
        columns={columns(session.user.id)}
        list={list}
        rowKey={(approval) => approval.id}
        pathname={routes.adminApprovals}
        searchParams={query}
        empty={{
          title: status === 'pending' ? 'No request is waiting' : 'No request matches',
          text: 'A request that nobody decides within 24 hours expires.',
        }}
      />
    </>
  );
}
