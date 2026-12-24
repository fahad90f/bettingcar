import { adminAccess } from '@/components/admin/access';
import { flagRuleTitle } from '@/components/admin/flag-evidence.logic';
import { ALL, choice, pageNumber, type SearchParams } from '@/components/admin/list-query.logic';
import { ListToolbar } from '@/components/admin/list-toolbar';
import { LotRef } from '@/components/admin/lot-ref';
import { RecordList } from '@/components/admin/record-list';
import { RecordStatus } from '@/components/admin/record-status';
import { Since } from '@/components/admin/since';
import { statusOptions } from '@/components/admin/status';
import { AreaHeading } from '@/components/layout/area-heading';
import type { DataTableColumn } from '@/components/ui/data-table';
import { TextLink } from '@/components/ui/link';
import { serverApi, unwrap } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { pageMetadata } from '@/lib/metadata';
import { adminRecordPath, routes } from '@/lib/routes';
import { requireStaff } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Suspicious bidding',
  path: routes.adminFlags,
  noindex: true,
});

const statuses = ['open', 'reviewed', ALL] as const;

const columns: readonly DataTableColumn<Schema<'AdminBiddingFlag'>>[] = [
  {
    id: 'rule',
    header: 'What was noticed',
    lead: true,
    cell: (flag) => (
      <TextLink href={adminRecordPath('flag', flag.id)}>{flagRuleTitle(flag.rule_code)}</TextLink>
    ),
  },
  { id: 'lot', header: 'Lot', cell: (flag) => <LotRef auction={flag.auction} /> },
  {
    id: 'accounts',
    header: 'Accounts',
    cell: (flag) => (
      <span className="inline-flex flex-col">
        {flag.subjects.map(({ user, alias }) => (
          <span key={user.id}>
            {user.display_name}
            {alias && <span className="text-small text-graphite">, {alias}</span>}
          </span>
        ))}
      </span>
    ),
  },
  {
    id: 'status',
    header: 'Status',
    cell: (flag) => <RecordStatus kind="flag" value={flag.status} />,
  },
  { id: 'raised', header: 'Raised', cell: (flag) => <Since value={flag.created_at} /> },
];

export default async function FlagsPage({ searchParams }: { searchParams: Promise<SearchParams> }) {
  await requireStaff(...adminAccess.flags);
  const query = await searchParams;
  const status = choice(query, 'status', statuses, 'open');
  const api = await serverApi();
  const list = await unwrap(
    api.GET('/v1/admin/bidding-flags', {
      params: {
        query: { status: status === ALL ? undefined : status, page: pageNumber(query) },
      },
    }),
  );
  return (
    <>
      <AreaHeading
        title="Suspicious bidding"
        lead="A flag is a prompt to look, not a finding. Nothing happens to a bid, a lot or an account because of one. The review is decided in its case."
      />
      <ListToolbar
        filters={[
          {
            name: 'status',
            label: 'Show',
            fallback: 'open',
            options: [...statusOptions('flag'), { value: ALL, label: 'Every flag' }],
          },
        ]}
      />
      <RecordList
        caption="Suspicious-bidding flags"
        noun="flag"
        order="Newest first"
        columns={columns}
        list={list}
        rowKey={(flag) => flag.id}
        pathname={routes.adminFlags}
        searchParams={query}
        empty={{
          title: status === 'open' ? 'No flag is waiting' : 'No flag matches',
          text: 'Every accepted bid is checked. A flag appears here when a pattern looks coordinated.',
        }}
      />
    </>
  );
}
