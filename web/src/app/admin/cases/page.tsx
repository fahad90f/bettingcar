import { adminAccess, caseAccess } from '@/components/admin/access';
import { caseTypeLabels } from '@/components/admin/labels';
import {
  ALL,
  choice,
  pageNumber,
  param,
  type SearchParams,
} from '@/components/admin/list-query.logic';
import { ListToolbar } from '@/components/admin/list-toolbar';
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
import { can } from '@/lib/permissions';
import { adminRecordPath, routes } from '@/lib/routes';
import { requireStaff } from '@/lib/session';

export const metadata = pageMetadata({ title: 'Cases', path: routes.adminCases, noindex: true });

type CaseType = Schema<'AdminCaseType'>;

/** Cases that still need work, as the overview counts them. */
const ACTIVE = 'active';
const statuses = [
  ACTIVE,
  'open',
  'in_review',
  'awaiting_approval',
  'resolved',
  'dismissed',
  ALL,
] as const;
const holders = [ALL, 'mine', 'unassigned'] as const;

const columns: readonly DataTableColumn<Schema<'AdminCaseSummary'>>[] = [
  {
    id: 'case',
    header: 'Case',
    lead: true,
    cell: (record) => (
      <span className="inline-flex min-w-0 flex-col">
        <TextLink href={adminRecordPath('case', record.id)}>{record.title}</TextLink>
        <span className="text-small text-graphite tabular">
          No. {record.case_number}. {caseTypeLabels[record.type]}
        </span>
      </span>
    ),
  },
  {
    id: 'priority',
    header: 'Priority',
    cell: (record) => <RecordStatus kind="priority" value={record.priority} />,
  },
  {
    id: 'status',
    header: 'Status',
    cell: (record) => <RecordStatus kind="case" value={record.status} />,
  },
  {
    id: 'responsible',
    header: 'Responsible',
    cell: (record) =>
      record.assigned_to?.display_name ?? <span className="text-graphite">Nobody yet</span>,
  },
  { id: 'opened', header: 'Opened', cell: (record) => <Since value={record.created_at} /> },
];

export default async function CasesPage({ searchParams }: { searchParams: Promise<SearchParams> }) {
  const session = await requireStaff(...adminAccess.cases);
  const query = await searchParams;
  const types = (Object.keys(caseAccess) as CaseType[]).filter((type) =>
    can(session, caseAccess[type]),
  );
  const type = choice(query, 'type', types, ALL);
  const status = choice(query, 'status', statuses, ACTIVE);
  const holder = choice(query, 'assigned', holders, ALL);

  const api = await serverApi();
  const list = await unwrap(
    api.GET('/v1/admin/cases', {
      params: {
        query: {
          type: type === ALL ? undefined : type,
          status: status === ALL || status === ACTIVE ? undefined : status,
          active: status === ACTIVE || undefined,
          assigned_to: holder === 'mine' ? session.user.id : undefined,
          unassigned: holder === 'unassigned' || undefined,
          q: param(query, 'q'),
          page: pageNumber(query),
        },
      },
    }),
  );

  return (
    <>
      <AreaHeading
        title="Cases"
        lead="Everything that needs somebody to look into it and decide. A decision on a case never moves money, a bid or a deadline."
      />
      <ListToolbar
        filters={[
          {
            name: 'type',
            label: 'Type',
            fallback: ALL,
            options: [
              { value: ALL, label: types.length > 1 ? 'Every type you work' : 'Every type' },
              ...types.map((value) => ({ value, label: caseTypeLabels[value] })),
            ],
          },
          {
            name: 'status',
            label: 'Status',
            fallback: ACTIVE,
            options: [
              { value: ACTIVE, label: 'Not closed yet' },
              ...statusOptions('case'),
              { value: ALL, label: 'Every status' },
            ],
          },
          {
            name: 'assigned',
            label: 'Responsible',
            fallback: ALL,
            options: [
              { value: ALL, label: 'Anybody' },
              { value: 'mine', label: 'You' },
              { value: 'unassigned', label: 'Nobody yet' },
            ],
          },
        ]}
        search={{ label: 'Search', placeholder: 'Case number or words in the title' }}
      />
      <RecordList
        caption="Cases"
        noun="case"
        order="The most urgent first, then the oldest"
        columns={columns}
        list={list}
        rowKey={(record) => record.id}
        pathname={routes.adminCases}
        searchParams={query}
        empty={{
          title: status === ACTIVE ? 'No case needs work' : 'No case matches',
          text:
            status === ACTIVE
              ? 'Closed cases are under “Resolved” and “Dismissed”.'
              : 'Try another status or type.',
        }}
      />
    </>
  );
}
