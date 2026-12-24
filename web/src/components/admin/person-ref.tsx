import { TextLink } from '@/components/ui/link';
import type { Schema } from '@/lib/api/types';
import { can } from '@/lib/permissions';
import { adminRecordPath } from '@/lib/routes';
import { getSession } from '@/lib/session';

/**
 * An account by name and email address. The name leads to the account's page when the
 * signed-in person's role may open accounts.
 */
export async function PersonRef({
  user,
  hideEmail = false,
}: {
  user: Schema<'AdminUserRef'>;
  hideEmail?: boolean;
}) {
  const session = await getSession();
  const linked = session.state === 'signed_in' && can(session, 'users.view');
  return (
    <span className="inline-flex min-w-0 flex-col">
      {linked ? (
        <TextLink href={adminRecordPath('user', user.id)}>{user.display_name}</TextLink>
      ) : (
        <span>{user.display_name}</span>
      )}
      {!hideEmail && <span className="text-small wrap-anywhere text-graphite">{user.email}</span>}
    </span>
  );
}
