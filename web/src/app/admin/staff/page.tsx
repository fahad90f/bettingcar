import { adminAccess } from '@/components/admin/access';
import { ChangeRoles } from '@/components/admin/account-actions';
import { rolesObstacle, staffRoles } from '@/components/admin/account.logic';
import { roleLabels, roleSummaries } from '@/components/admin/labels';
import { pageNumber, type SearchParams } from '@/components/admin/list-query.logic';
import { PersonRef } from '@/components/admin/person-ref';
import { RecordList } from '@/components/admin/record-list';
import { RecordSection } from '@/components/admin/record-section';
import { RecordStatus } from '@/components/admin/record-status';
import { AreaHeading } from '@/components/layout/area-heading';
import type { DataTableColumn } from '@/components/ui/data-table';
import { DateTime } from '@/components/ui/date-time';
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { TextLink } from '@/components/ui/link';
import { StatusLabel } from '@/components/ui/status-label';
import { serverApi, unwrap } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { pageMetadata } from '@/lib/metadata';
import { routes } from '@/lib/routes';
import { requireStaff, type SignedInSession } from '@/lib/session';

export const metadata = pageMetadata({ title: 'Staff', path: routes.adminStaff, noindex: true });

type Member = Schema<'AdminStaffMember'>;

const columns = (session: SignedInSession): readonly DataTableColumn<Member>[] => [
  {
    id: 'person',
    header: 'Person',
    lead: true,
    cell: ({ user }) => <PersonRef user={user} />,
  },
  {
    id: 'roles',
    header: 'Roles',
    cell: ({ role_grants: grants }) => (
      <ul className="flex flex-col gap-1">
        {grants.map((grant) => (
          <li key={grant.role}>
            {roleLabels[grant.role]}
            <span className="block text-small text-graphite">
              {grant.granted_by ? `By ${grant.granted_by.display_name}, ` : 'At set-up, '}
              <DateTime value={grant.granted_at} hideWeekday />
            </span>
          </li>
        ))}
      </ul>
    ),
  },
  {
    id: 'account',
    header: 'Account',
    cell: (member) => <RecordStatus kind="account" value={member.account_status} />,
  },
  {
    id: 'factor',
    header: 'Second factor',
    cell: (member) => (
      <StatusLabel tone={member.mfa_enrolled ? 'positive' : 'attention'}>
        {member.mfa_enrolled ? 'Set up' : 'Not set up'}
      </StatusLabel>
    ),
  },
  {
    id: 'login',
    header: 'Last sign-in',
    cell: (member) =>
      member.last_login_at ? (
        <DateTime value={member.last_login_at} hideWeekday />
      ) : (
        <span className="text-graphite">Never</span>
      ),
  },
  {
    id: 'change',
    header: 'Change',
    cell: (member) => {
      const roles = member.role_grants.map((grant) => grant.role);
      const obstacle = rolesObstacle(
        { id: member.user.id, status: member.account_status, roles },
        session,
      );
      return obstacle ? (
        <span className="block max-w-48 text-small text-graphite">{obstacle}</span>
      ) : (
        <ChangeRoles
          userId={member.user.id}
          name={member.user.display_name}
          held={roles}
          size="sm"
        />
      );
    },
  },
];

export default async function StaffPage({ searchParams }: { searchParams: Promise<SearchParams> }) {
  const session = await requireStaff(...adminAccess.staff);
  const query = await searchParams;
  const api = await serverApi();
  const list = await unwrap(
    api.GET('/v1/admin/staff', { params: { query: { page: pageNumber(query) } } }),
  );
  return (
    <>
      <AreaHeading
        title="Staff"
        lead={
          <>
            Everybody who holds a staff role. To give somebody a first role, open their page under{' '}
            <TextLink href={routes.adminUsers}>Accounts</TextLink>. Changing roles needs a fresh
            verification, and one active administrator always remains. Without a second factor a
            password alone opens nothing here.
          </>
        }
      />
      <RecordList
        caption="Staff"
        noun="member of staff"
        nouns="members of staff"
        order="By name"
        columns={columns(session)}
        list={list}
        rowKey={(member) => member.user.id}
        pathname={routes.adminStaff}
        searchParams={query}
        empty={{ title: 'Nobody holds a staff role', text: 'That should not be possible.' }}
      />
      <div className="mt-12">
        <RecordSection
          title="What each role may do"
          lead="Roles add up. No role can change a bid, a deadline or a winner: there is no such operation."
        >
          <DescriptionList>
            {staffRoles.map((role) => (
              <DescriptionItem key={role} label={roleLabels[role]}>
                {roleSummaries[role]}
              </DescriptionItem>
            ))}
          </DescriptionList>
        </RecordSection>
      </div>
    </>
  );
}
