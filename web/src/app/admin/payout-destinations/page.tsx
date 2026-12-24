import { adminAccess } from '@/components/admin/access';
import { AccountTitle } from '@/components/admin/account-title';
import { ALL, choice, pageNumber, type SearchParams } from '@/components/admin/list-query.logic';
import { ListToolbar } from '@/components/admin/list-toolbar';
import { PersonRef } from '@/components/admin/person-ref';
import { RecordList } from '@/components/admin/record-list';
import { RecordStatus } from '@/components/admin/record-status';
import { RequestPayoutApproval } from '@/components/admin/request-payout-approval';
import { Since } from '@/components/admin/since';
import { statusOptions } from '@/components/admin/status';
import { AreaHeading } from '@/components/layout/area-heading';
import type { DataTableColumn } from '@/components/ui/data-table';
import { TextLink } from '@/components/ui/link';
import { serverApi, unwrap } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { pageMetadata } from '@/lib/metadata';
import { can } from '@/lib/permissions';
import { adminRecordPath, routes } from '@/lib/routes';
import { requireStaff } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Payout destinations',
  path: routes.adminPayoutDestinations,
  noindex: true,
});

type Destination = Schema<'AdminPayoutDestination'>;

const statuses = [
  'pending_approval',
  'active',
  'superseded',
  'rejected',
  'withdrawn',
  ALL,
] as const;

const columns = (viewer: {
  id: string;
  mayRequest: boolean;
}): readonly DataTableColumn<Destination>[] => [
  {
    id: 'seller',
    header: 'Seller',
    lead: true,
    cell: (destination) => <PersonRef user={destination.seller} />,
  },
  {
    id: 'title',
    header: 'Name on the account',
    cell: (destination) => <AccountTitle destination={destination} />,
  },
  {
    id: 'account',
    header: 'Account',
    cell: (destination) => (
      <span className="inline-flex flex-col">
        <span>
          {destination.bank_name}, ending in {destination.iban_last4}
        </span>
        {destination.replaces && (
          <span className="text-small text-graphite">
            Replaces {destination.replaces.bank_name}, ending in {destination.replaces.iban_last4}
          </span>
        )}
      </span>
    ),
  },
  {
    id: 'submitted',
    header: 'Submitted',
    cell: (destination) => <Since value={destination.requested_at} />,
  },
  {
    id: 'status',
    header: 'Status',
    cell: (destination) => <RecordStatus kind="payout_destination" value={destination.status} />,
  },
  {
    id: 'next',
    header: 'Next step',
    cell: (destination) => <NextStep destination={destination} {...viewer} />,
  },
];

function NextStep({
  destination,
  id,
  mayRequest,
}: {
  destination: Destination;
  id: string;
  mayRequest: boolean;
}) {
  const { approval } = destination;
  if (approval && (approval.status === 'pending' || destination.status !== 'pending_approval')) {
    return (
      <TextLink href={adminRecordPath('approval', approval.id)}>
        {approval.status === 'pending' ? 'Open the request' : 'See the approval'}
      </TextLink>
    );
  }
  if (destination.status !== 'pending_approval') return <span className="text-graphite">None</span>;
  if (destination.seller.id === id) {
    return (
      <span className="text-small text-graphite">
        This is your own account, so a colleague has to ask.
      </span>
    );
  }
  if (!mayRequest) {
    return (
      <span className="text-small text-graphite">Finance checks it and asks for approval.</span>
    );
  }
  return (
    <RequestPayoutApproval
      destinationId={destination.id}
      seller={destination.seller.display_name}
    />
  );
}

export default async function PayoutDestinationsPage({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  const session = await requireStaff(...adminAccess.payoutDestinations);
  const query = await searchParams;
  const status = choice(query, 'status', statuses, 'pending_approval');
  const api = await serverApi();
  const list = await unwrap(
    api.GET('/v1/admin/payout-destinations', {
      params: {
        query: { status: status === ALL ? undefined : status, page: pageNumber(query) },
      },
    }),
  );
  return (
    <>
      <AreaHeading
        title="Payout destinations"
        lead="The bank accounts sellers want to be paid to. Finance compares the name and asks for approval, and a different person approves. Until then the account is not used."
      />
      <ListToolbar
        filters={[
          {
            name: 'status',
            label: 'Show',
            fallback: 'pending_approval',
            options: [
              ...statusOptions('payout_destination'),
              { value: ALL, label: 'Every account' },
            ],
          },
        ]}
      />
      <RecordList
        caption="Payout destinations"
        noun="account"
        order="Newest first"
        columns={columns({
          id: session.user.id,
          mayRequest: can(session, 'payout_destinations.request_change'),
        })}
        list={list}
        rowKey={(destination) => destination.id}
        pathname={routes.adminPayoutDestinations}
        searchParams={query}
        empty={{
          title: status === 'pending_approval' ? 'No account is waiting' : 'No account matches',
          text: 'An account appears here when a seller adds one or replaces the one in use.',
        }}
      />
    </>
  );
}
