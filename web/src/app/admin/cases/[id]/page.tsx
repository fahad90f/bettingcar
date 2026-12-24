import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import { cache } from 'react';
import { adminAccess, caseAccess } from '@/components/admin/access';
import {
  AssignCase,
  ChangeCaseStatus,
  DismissCase,
  ResolveCase,
  type Assignee,
} from '@/components/admin/case-actions';
import {
  accountsUnderReview,
  caseAudience,
  caseOutcomes,
  dismissal,
  isOpenCase,
  reasonReaders,
} from '@/components/admin/case-outcomes.logic';
import { CaseWriter } from '@/components/admin/case-writer';
import { caseTypeLabels } from '@/components/admin/labels';
import { isRecordId } from '@/components/admin/list-query.logic';
import { LotRef } from '@/components/admin/lot-ref';
import { PersonRef } from '@/components/admin/person-ref';
import { readRecord } from '@/components/admin/read';
import { AsideGroup, RecordLayout } from '@/components/admin/record-layout';
import { RecordSection } from '@/components/admin/record-section';
import { RecordStatus } from '@/components/admin/record-status';
import { AreaHeading } from '@/components/layout/area-heading';
import { TextLink } from '@/components/ui/link';
import { Text } from '@/components/ui/typography';
import { serverApi, unwrap } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { pageMetadata } from '@/lib/metadata';
import { can } from '@/lib/permissions';
import { adminRecordPath, routes, withQuery } from '@/lib/routes';
import { requireStaff, type SignedInSession } from '@/lib/session';
import { CaseHistory, Decision, FlagsUnderReview, Opening } from './_sections/case-sections';

type AdminCase = Schema<'AdminCase'>;

interface CasePageProps {
  params: Promise<{ id: string }>;
}

const getCase = cache(async (id: string) => {
  if (!isRecordId(id)) notFound();
  const api = await serverApi();
  return readRecord(api.GET('/v1/admin/cases/{id}', { params: { path: { id } } }));
});

export async function generateMetadata({ params }: CasePageProps): Promise<Metadata> {
  await requireStaff(...adminAccess.cases);
  const { id } = await params;
  const record = await getCase(id);
  return pageMetadata({
    title: `Case ${record.case_number}: ${record.title}`,
    path: adminRecordPath('case', id),
    noindex: true,
  });
}

export default async function CasePage({ params }: CasePageProps) {
  const session = await requireStaff(...adminAccess.cases);
  const record = await getCase((await params).id);
  const audience = caseAudience(record.type);
  const open = isOpenCase(record.status);

  return (
    <>
      <AreaHeading
        breadcrumbs={[
          { label: 'Cases', href: routes.adminCases },
          {
            label: caseTypeLabels[record.type],
            href: withQuery(routes.adminCases, { type: record.type }),
          },
          { label: `No. ${record.case_number}` },
        ]}
        title={record.title}
        lead={
          <span className="flex flex-wrap items-baseline gap-x-5 gap-y-1">
            <RecordStatus kind="case" value={record.status} />
            <span>
              Priority: <RecordStatus kind="priority" value={record.priority} />
            </span>
          </span>
        }
      />
      <RecordLayout
        aside={
          <>
            {open && <DecisionGroup record={record} session={session} />}
            {open ? (
              <Responsible record={record} session={session} />
            ) : (
              <AsideGroup title="Responsible">
                <Text size="small">
                  {record.assigned_to?.display_name ?? 'Nobody was assigned.'}
                </Text>
              </AsideGroup>
            )}
            <Related record={record} session={session} />
          </>
        }
      >
        {record.resolution && <Decision record={record} resolution={record.resolution} />}
        <Opening record={record} />
        {record.type === 'suspicious_bidding' && <FlagsUnderReview record={record} />}
        <CaseHistory record={record} holder={session} />
        <RecordSection
          title={audience.readers ? 'Write a note or a message' : 'Write a note'}
          lead={
            open ? undefined : 'The case is closed. A follow-up can still be added to its record.'
          }
        >
          <CaseWriter caseId={record.id} audience={audience} />
        </RecordSection>
      </RecordLayout>
    </>
  );
}

function DecisionGroup({ record, session }: { record: AdminCase; session: SignedInSession }) {
  const every = caseOutcomes(record.type);
  const allowed = every.filter((outcome) => !outcome.needs || can(session, outcome.needs));
  const accounts = accountsUnderReview(record);
  return (
    <AsideGroup title="Decision">
      {record.type === 'suspicious_bidding' && accounts.length > 0 && (
        <Text size="small">
          It concerns {accounts.map((account) => account.display_name).join(' and ')}.
        </Text>
      )}
      <Text size="small" tone="muted">
        A decision never moves money, changes a bid or a deadline, or chooses a winner.
      </Text>
      <div className="flex flex-wrap gap-2">
        <ResolveCase caseId={record.id} outcomes={allowed} readers={reasonReaders(record.type)} />
        <DismissCase caseId={record.id} releases={dismissal[record.type]} />
      </div>
      {allowed.length < every.length && (
        <Text size="small" tone="muted">
          Suspending accounts needs a permission that your role does not have.
        </Text>
      )}
    </AsideGroup>
  );
}

async function Responsible({ record, session }: { record: AdminCase; session: SignedInSession }) {
  let colleagues: Assignee[] | null = null;
  if (can(session, 'staff.manage')) {
    const api = await serverApi();
    const { items } = await unwrap(
      api.GET('/v1/admin/staff', { params: { query: { page_size: 60 } } }),
    );
    colleagues = items
      .filter(
        (member) =>
          member.account_status === 'active' &&
          member.permissions.includes(caseAccess[record.type]),
      )
      .map(({ user }) => ({ id: user.id, name: user.display_name }));
  }
  return (
    <AsideGroup title="Responsible">
      <Text size="small">
        {record.assigned_to
          ? record.assigned_to.id === session.user.id
            ? 'You are responsible for this case.'
            : record.assigned_to.display_name
          : 'Nobody yet.'}
      </Text>
      <AssignCase
        caseId={record.id}
        self={{ id: session.user.id, name: session.user.display_name }}
        assignedTo={record.assigned_to?.id ?? null}
        colleagues={colleagues}
      />
      <ChangeCaseStatus caseId={record.id} status={record.status} />
    </AsideGroup>
  );
}

function Related({ record, session }: { record: AdminCase; session: SignedInSession }) {
  const { auction, listing_id: listing, settlement, subject_user: subject } = record;
  if (!auction && !listing && !settlement && !subject) return null;
  return (
    <AsideGroup title="It is about">
      {subject && <PersonRef user={subject} />}
      {auction && <LotRef auction={auction} />}
      <ul className="flex flex-col gap-1 text-small">
        {settlement && can(session, ...adminAccess.settlements) && (
          <li>
            <TextLink href={adminRecordPath('settlement', settlement.id)}>The settlement</TextLink>
          </li>
        )}
        {listing && can(session, ...adminAccess.listings) && (
          <li>
            <TextLink href={adminRecordPath('listing', listing)}>The listing</TextLink>
          </li>
        )}
      </ul>
      {settlement && (
        <dl className="grid grid-cols-[auto_1fr] items-baseline gap-x-3 gap-y-1 text-small">
          <dt className="text-graphite">Settlement</dt>
          <dd>
            <RecordStatus kind="settlement" value={settlement.status} />
          </dd>
          <dt className="text-graphite">Payout</dt>
          <dd>
            <RecordStatus kind="payout" value={settlement.payout_status} />
          </dd>
        </dl>
      )}
    </AsideGroup>
  );
}
