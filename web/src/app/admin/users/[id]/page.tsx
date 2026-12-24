import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import { cache } from 'react';
import { adminAccess } from '@/components/admin/access';
import { ChangeRoles, ReinstateAccount, SuspendAccount } from '@/components/admin/account-actions';
import { accountDecision, rolesObstacle } from '@/components/admin/account.logic';
import { AuditEntries } from '@/components/admin/audit-entries';
import { roleLabels } from '@/components/admin/labels';
import { isRecordId } from '@/components/admin/list-query.logic';
import { readRecord } from '@/components/admin/read';
import { AsideGroup, RecordLayout } from '@/components/admin/record-layout';
import { RecordSection } from '@/components/admin/record-section';
import { RecordStatus } from '@/components/admin/record-status';
import { AreaHeading } from '@/components/layout/area-heading';
import { DateTime } from '@/components/ui/date-time';
import { TextLink } from '@/components/ui/link';
import { Notice } from '@/components/ui/notice';
import { Text } from '@/components/ui/typography';
import { serverApi } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { pageMetadata } from '@/lib/metadata';
import { can } from '@/lib/permissions';
import { adminRecordPath, routes, withQuery } from '@/lib/routes';
import { requireStaff, type SignedInSession } from '@/lib/session';
import { Contact, Sessions, SignIn, Standing } from './_sections/account-sections';

type User = Schema<'AdminUser'>;

interface UserPageProps {
  params: Promise<{ id: string }>;
}

const getUser = cache(async (id: string) => {
  if (!isRecordId(id)) notFound();
  const api = await serverApi();
  return readRecord(api.GET('/v1/admin/users/{user_id}', { params: { path: { user_id: id } } }));
});

export async function generateMetadata({ params }: UserPageProps): Promise<Metadata> {
  await requireStaff(...adminAccess.users);
  const { id } = await params;
  const user = await getUser(id);
  return pageMetadata({
    title: `Account: ${user.display_name}`,
    path: adminRecordPath('user', id),
    noindex: true,
  });
}

export default async function UserPage({ params }: UserPageProps) {
  const session = await requireStaff(...adminAccess.users);
  const user = await getUser((await params).id);

  return (
    <>
      <AreaHeading
        breadcrumbs={[{ label: 'Accounts', href: routes.adminUsers }, { label: user.display_name }]}
        title={user.display_name}
        lead={<RecordStatus kind="account" value={user.status} />}
      />
      {user.status_reason && (
        <Notice
          tone={user.status === 'suspended' ? 'attention' : 'info'}
          title={
            user.status === 'closed' ? 'Why the account was closed' : 'Why the account is suspended'
          }
          className="mb-8"
        >
          <p>{user.status_reason}</p>
          <p className="mt-1 text-small">
            The account holder is shown this.{' '}
            {user.status_changed_at && (
              <>
                Since <DateTime value={user.status_changed_at} hideWeekday />.
              </>
            )}
          </p>
        </Notice>
      )}
      <RecordLayout
        aside={
          <>
            <Decision user={user} session={session} />
            <Roles user={user} session={session} />
          </>
        }
      >
        <Contact user={user} />
        <Standing user={user} holder={session} />
        <SignIn user={user} />
        <Sessions user={user} />
        <RecordSection
          title="Recent entries in the audit log"
          lead="What this account did and what was done to it, newest first."
          actions={
            can(session, ...adminAccess.audit) && (
              <TextLink href={withQuery(routes.adminAudit, { actor: user.id })}>
                Everything it did
              </TextLink>
            )
          }
        >
          {user.recent_audit.length > 0 ? (
            <AuditEntries
              entries={user.recent_audit}
              reader={session}
              caption="Recent audit entries"
            />
          ) : (
            <Text tone="muted">Nothing is recorded yet.</Text>
          )}
        </RecordSection>
      </RecordLayout>
    </>
  );
}

const heldRoles = (user: User) => user.role_grants.map((grant) => grant.role);

function Decision({ user, session }: { user: User; session: SignedInSession }) {
  const decision = accountDecision(
    { id: user.id, status: user.status, roles: heldRoles(user) },
    session,
  );
  return (
    <AsideGroup title="Access">
      {decision.state === 'none' ? (
        <Text size="small" tone="muted">
          {decision.why}
        </Text>
      ) : (
        <div>
          {decision.state === 'suspend' ? (
            <SuspendAccount userId={user.id} name={user.display_name} />
          ) : (
            <ReinstateAccount userId={user.id} name={user.display_name} />
          )}
        </div>
      )}
    </AsideGroup>
  );
}

function Roles({ user, session }: { user: User; session: SignedInSession }) {
  const roles = heldRoles(user);
  const manages = can(session, 'staff.manage');
  if (roles.length === 0 && !manages) return null;
  const obstacle = rolesObstacle({ id: user.id, status: user.status, roles }, session);
  return (
    <AsideGroup title="Staff roles">
      {roles.length === 0 ? (
        <Text size="small">None. This is not a staff account.</Text>
      ) : (
        <ul className="flex flex-col gap-2 text-small">
          {user.role_grants.map((grant) => (
            <li key={grant.role}>
              <span className="font-semibold">{roleLabels[grant.role]}</span>
              <br />
              <span className="text-graphite">
                Granted {grant.granted_by ? `by ${grant.granted_by.display_name}, ` : 'at set-up, '}
                <DateTime value={grant.granted_at} hideWeekday />
              </span>
            </li>
          ))}
        </ul>
      )}
      {manages &&
        (obstacle ? (
          <Text size="small" tone="muted">
            {obstacle}
          </Text>
        ) : (
          <div>
            <ChangeRoles userId={user.id} name={user.display_name} held={roles} />
          </div>
        ))}
    </AsideGroup>
  );
}
