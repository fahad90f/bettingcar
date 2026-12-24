import { DateTime } from '@/components/ui/date-time';
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { Text } from '@/components/ui/typography';
import type { Schema } from '@/lib/api/types';
import { can } from '@/lib/permissions';
import { getSession } from '@/lib/session';
import { OpenDocument } from './open-document';
import { PersonRef } from './person-ref';
import { RecordStatus } from './record-status';

/** The identity document of a profile: whether there is one, and the way to open it. */
export async function IdentityDocument({
  document,
}: {
  document: Schema<'AdminDocumentRef'> | null;
}) {
  if (!document) return <Text tone="muted">None on file</Text>;
  const session = await getSession();
  const mayOpen = session.state === 'signed_in' && can(session, 'documents.view_private');
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
      <span className="inline-flex flex-col">
        <RecordStatus kind="scan" value={document.scan_status} />
        <span className="text-small text-graphite">
          Received <DateTime value={document.created_at} hideWeekday />
        </span>
      </span>
      {mayOpen ? (
        <OpenDocument assetId={document.asset_id} name="Identity document" />
      ) : (
        <span className="text-small text-graphite">Your role cannot open private documents</span>
      )}
    </div>
  );
}

/** Other accounts that carry the same identity number, by name. */
export function SameIdentity({ accounts }: { accounts: readonly Schema<'AdminUserRef'>[] }) {
  if (accounts.length === 0) return <>None</>;
  return (
    <ul className="flex flex-col gap-2">
      {accounts.map((user) => (
        <li key={user.id}>
          <PersonRef user={user} />
        </li>
      ))}
    </ul>
  );
}

/** Who decided on a profile last, when and why. */
export function LastDecision({
  profile,
}: {
  profile: Pick<
    Schema<'AdminSellerProfile'>,
    'submitted_at' | 'decided_at' | 'decided_by' | 'decision_reason'
  >;
}) {
  return (
    <DescriptionList>
      <DescriptionItem label="Submitted">
        {profile.submitted_at ? <DateTime value={profile.submitted_at} /> : 'Not submitted'}
      </DescriptionItem>
      <DescriptionItem label="Last decision">
        {profile.decided_at ? <DateTime value={profile.decided_at} /> : 'None yet'}
      </DescriptionItem>
      {profile.decided_at && (
        <DescriptionItem label="Decided by">
          {profile.decided_by?.display_name ?? 'The platform'}
        </DescriptionItem>
      )}
      {profile.decision_reason && (
        <DescriptionItem label="Reason given">{profile.decision_reason}</DescriptionItem>
      )}
    </DescriptionList>
  );
}
