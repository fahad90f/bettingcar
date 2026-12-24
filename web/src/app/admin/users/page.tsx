import { adminAccess } from '@/components/admin/access';
import { roleNames } from '@/components/admin/account.logic';
import { Email } from '@/components/admin/email';
import { pageNumber, searchText, type SearchParams } from '@/components/admin/list-query.logic';
import { ListToolbar } from '@/components/admin/list-toolbar';
import { RecordList } from '@/components/admin/record-list';
import { RecordStatus } from '@/components/admin/record-status';
import { AreaHeading } from '@/components/layout/area-heading';
import type { DataTableColumn } from '@/components/ui/data-table';
import { DateTime } from '@/components/ui/date-time';
import { TextLink } from '@/components/ui/link';
import { serverApi, unwrap } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { pageMetadata } from '@/lib/metadata';
import { adminRecordPath, routes } from '@/lib/routes';
import { requireStaff } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Accounts',
  path: routes.adminUsers,
  noindex: true,
});

const none = <span className="text-graphite">No profile</span>;

const columns: readonly DataTableColumn<Schema<'AdminUserSummary'>>[] = [
  {
    id: 'account',
    header: 'Account',
    lead: true,
    cell: (user) => (
      <span className="inline-flex min-w-0 flex-col">
        <TextLink href={adminRecordPath('user', user.id)} className="self-start">
          {user.display_name}
        </TextLink>
        <Email address={user.email} />
      </span>
    ),
  },
  {
    id: 'status',
    header: 'Account status',
    cell: (user) => <RecordStatus kind="account" value={user.status} />,
  },
  {
    id: 'bidder',
    header: 'As a bidder',
    cell: (user) =>
      user.bidder_status ? <RecordStatus kind="bidder" value={user.bidder_status} /> : none,
  },
  {
    id: 'seller',
    header: 'As a seller',
    cell: (user) =>
      user.seller_status ? <RecordStatus kind="seller" value={user.seller_status} /> : none,
  },
  {
    id: 'staff',
    header: 'Staff roles',
    cell: (user) =>
      user.staff_roles.length > 0 ? (
        roleNames(user.staff_roles)
      ) : (
        <span className="text-graphite">None</span>
      ),
  },
  {
    id: 'created',
    header: 'Opened',
    cell: (user) => <DateTime value={user.created_at} hideWeekday />,
  },
  {
    id: 'login',
    header: 'Last sign-in',
    cell: (user) =>
      user.last_login_at ? (
        <DateTime value={user.last_login_at} hideWeekday />
      ) : (
        <span className="text-graphite">Never</span>
      ),
  },
];

export default async function UsersPage({ searchParams }: { searchParams: Promise<SearchParams> }) {
  await requireStaff(...adminAccess.users);
  const query = await searchParams;
  const api = await serverApi();
  const list = await unwrap(
    api.GET('/v1/admin/users', {
      params: { query: { q: searchText(query), page: pageNumber(query) } },
    }),
  );
  return (
    <>
      <AreaHeading
        title="Accounts"
        lead="Every account: buyers, sellers and staff. Opening one is recorded."
      />
      <ListToolbar search={{ label: 'Search', placeholder: 'Name, email or telephone number' }} />
      <RecordList
        caption="Accounts"
        noun="account"
        order="Newest first"
        columns={columns}
        list={list}
        rowKey={(user) => user.id}
        pathname={routes.adminUsers}
        searchParams={query}
        empty={{ title: 'No account matches', text: 'Try part of a name, or another spelling.' }}
      />
    </>
  );
}
