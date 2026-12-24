import { adminAccess } from '@/components/admin/access';
import { deviceWords, sessionState } from '@/components/admin/account.logic';
import { secondFactorLabels, sessionMethodLabels, teamRoleLabels } from '@/components/admin/labels';
import { PersonRef } from '@/components/admin/person-ref';
import { RecordSection } from '@/components/admin/record-section';
import { RecordStatus } from '@/components/admin/record-status';
import { humanise } from '@/components/admin/status';
import { DataTable } from '@/components/ui/data-table';
import { DateTime } from '@/components/ui/date-time';
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { TextLink } from '@/components/ui/link';
import { Money } from '@/components/ui/money';
import { StatusLabel } from '@/components/ui/status-label';
import { Text } from '@/components/ui/typography';
import type { Schema } from '@/lib/api/types';
import { formatCount } from '@/lib/format';
import { can, type PermissionHolder } from '@/lib/permissions';
import { requestTime } from '@/lib/request-time';
import { adminRecordPath } from '@/lib/routes';

type User = Schema<'AdminUser'>;

export function Contact({ user }: { user: User }) {
  return (
    <RecordSection title="Contact">
      <DescriptionList>
        <DescriptionItem label="Email address">
          <span className="wrap-anywhere">{user.email}</span>
          <Confirmed at={user.email_verified_at} />
        </DescriptionItem>
        <DescriptionItem label="Telephone">
          {user.phone ?? 'Not given'}
          {user.phone && <Confirmed at={user.phone_verified_at} />}
        </DescriptionItem>
        <DescriptionItem label="Legal name">{user.legal_name ?? 'Not given'}</DescriptionItem>
        <DescriptionItem label="City">{user.city ?? 'Not given'}</DescriptionItem>
        <DescriptionItem label="Account opened">
          <DateTime value={user.created_at} hideWeekday />
        </DescriptionItem>
      </DescriptionList>
    </RecordSection>
  );
}

function Confirmed({ at }: { at: string | null }) {
  return (
    <span className="block text-small text-graphite">
      {at ? (
        <>
          Confirmed on <DateTime value={at} hideWeekday />
        </>
      ) : (
        'Not confirmed'
      )}
    </span>
  );
}

export function Standing({ user, holder }: { user: User; holder: PermissionHolder }) {
  const { bidder, seller } = user;
  return (
    <RecordSection title="Standing">
      <DescriptionList>
        <DescriptionItem label="As a bidder">
          {bidder ? (
            <>
              <RecordStatus kind="bidder" value={bidder.status} />
              {bidder.status === 'approved' && (
                <span className="block text-small text-graphite">
                  Bid limit: <Money value={bidder.bid_limit} fallback="none" />
                </span>
              )}
              {can(holder, ...adminAccess.bidders) && (
                <TextLink href={adminRecordPath('bidder', user.id)} className="text-small">
                  The bidder profile
                </TextLink>
              )}
            </>
          ) : (
            'Never applied to bid'
          )}
        </DescriptionItem>
        <DescriptionItem label="As a seller">
          {seller ? (
            <>
              <RecordStatus kind="seller" value={seller.status} />
              <span className="block text-small text-graphite">
                {seller.seller_type === 'dealer' ? 'Dealer' : 'Private seller'}
              </span>
              {can(holder, ...adminAccess.sellers) && (
                <TextLink href={adminRecordPath('seller', user.id)} className="text-small">
                  The seller profile
                </TextLink>
              )}
            </>
          ) : (
            'Never applied to sell'
          )}
        </DescriptionItem>
        {user.seller_teams.map((team) => (
          <DescriptionItem key={team.seller.id} label={teamRoleLabels[team.role]}>
            <PersonRef user={team.seller} />
          </DescriptionItem>
        ))}
      </DescriptionList>
    </RecordSection>
  );
}

export function SignIn({ user }: { user: User }) {
  const locked = user.locked_until && Date.parse(user.locked_until) > requestTime();
  return (
    <RecordSection title="How it signs in">
      <DescriptionList>
        <DescriptionItem label="Password">
          {user.has_password ? 'Set' : 'None: it signs in with passkeys only'}
          {user.password_changed_at && (
            <span className="block text-small text-graphite">
              Changed on <DateTime value={user.password_changed_at} hideWeekday />
            </span>
          )}
        </DescriptionItem>
        <DescriptionItem label="Second factor">
          {[
            user.totp_enabled ? 'Authenticator app' : null,
            user.passkey_count > 0 ? formatCount(user.passkey_count, 'passkey') : null,
          ]
            .filter(Boolean)
            .join(' and ') || 'None'}
        </DescriptionItem>
        <DescriptionItem label="Failed attempts">
          {user.failed_login_count === 0
            ? 'None since the last sign-in'
            : formatCount(user.failed_login_count, 'attempt')}
          {locked && (
            <span className="block text-small text-graphite">
              Sign-in is refused until <DateTime value={user.locked_until!} hideWeekday />
            </span>
          )}
        </DescriptionItem>
        <DescriptionItem label="Last sign-in">
          {user.last_login_at ? <DateTime value={user.last_login_at} hideWeekday /> : 'Never'}
        </DescriptionItem>
      </DescriptionList>
    </RecordSection>
  );
}

export function Sessions({ user }: { user: User }) {
  const now = requestTime();
  return (
    <RecordSection title="Recent sessions" lead="Newest first, ended ones included.">
      <DataTable
        caption="Recent sessions"
        hideCaption
        dense
        columns={[
          {
            id: 'started',
            header: 'Started',
            lead: true,
            cell: (session) => <DateTime value={session.created_at} hideWeekday />,
          },
          {
            id: 'state',
            header: 'State',
            cell: (session) => {
              const state = sessionState(session, now);
              return (
                <span className="inline-flex flex-col max-md:items-end">
                  <StatusLabel tone={state === 'open' ? 'positive' : 'neutral'}>
                    {state === 'open' ? 'Open' : state === 'ended' ? 'Ended' : 'Expired'}
                  </StatusLabel>
                  {session.revoked_reason && (
                    <span className="text-graphite">{humanise(session.revoked_reason)}</span>
                  )}
                </span>
              );
            },
          },
          {
            id: 'method',
            header: 'Signed in with',
            cell: (session) => (
              <span className="inline-flex flex-col">
                <span>{sessionMethodLabels[session.auth_method]}</span>
                <span className="text-graphite">
                  {session.mfa_method
                    ? `Second factor: ${secondFactorLabels[session.mfa_method].toLowerCase()}`
                    : 'No second factor'}
                </span>
              </span>
            ),
          },
          {
            id: 'device',
            header: 'From',
            cell: (session) => (
              <span className="inline-flex min-w-0 flex-col">
                <span>{deviceWords(session.user_agent) ?? 'Device not known'}</span>
                {session.ip && <span className="wrap-anywhere text-graphite">{session.ip}</span>}
              </span>
            ),
          },
          {
            id: 'seen',
            header: 'Last used',
            cell: (session) => <DateTime value={session.last_seen_at} hideWeekday />,
          },
        ]}
        rows={user.recent_sessions}
        rowKey={(session) => session.id}
        empty={<Text tone="muted">It has never signed in.</Text>}
      />
    </RecordSection>
  );
}
