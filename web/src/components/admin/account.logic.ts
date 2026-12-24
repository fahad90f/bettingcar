/*
 * What can be done to an account, and what the pages about it say. The rules repeat
 * suspendAdminUser, reinstateAdminUser and setAdminStaffRoles so that a control that
 * could only be refused is replaced by the reason. The API decides.
 */
import type { Schema } from '@/lib/api/types';
import { can, type PermissionHolder } from '@/lib/permissions';
import { roleLabels } from './labels';

type Role = Schema<'StaffRole'>;

/** Roles in the order they are offered and named. */
export const staffRoles = Object.keys(roleLabels) as Role[];

export const roleNames = (roles: readonly Role[]): string =>
  staffRoles
    .filter((role) => roles.includes(role))
    .map((role) => roleLabels[role])
    .join(', ');

interface Viewer extends PermissionHolder {
  user: { id: string };
}
interface Account {
  id: string;
  status: Schema<'AdminUserStatus'>;
  roles: readonly Role[];
}

export type AccountDecision =
  { state: 'suspend' } | { state: 'reinstate' } | { state: 'none'; why: string };

/** Whether this person can suspend or reinstate the account, or why neither. */
export function accountDecision(account: Account, viewer: Viewer): AccountDecision {
  const none = (why: string): AccountDecision => ({ state: 'none', why });
  if (account.status === 'closed') return none('The account is closed. That cannot be undone.');
  if (account.id === viewer.user.id) {
    return none('This is your own account. Nobody suspends themselves.');
  }
  if (!can(viewer, 'users.suspend')) {
    return none('Compliance or an administrator suspends and reinstates accounts.');
  }
  if (account.roles.length > 0 && !can(viewer, 'staff.manage')) {
    return none('This is a staff account. Only an administrator can suspend or reinstate it.');
  }
  return { state: account.status === 'suspended' ? 'reinstate' : 'suspend' };
}

/** Why the roles of an account cannot be changed by this person. Null when they can. */
export function rolesObstacle(account: Account, viewer: Viewer): string | null {
  if (account.id === viewer.user.id)
    return 'These are your own roles. Another administrator changes them.';
  if (account.status !== 'active') return 'The account is not active, so its roles cannot change.';
  return null;
}

export interface RoleChange {
  granted: Role[];
  revoked: Role[];
}

export function roleChange(before: readonly Role[], after: readonly Role[]): RoleChange {
  return {
    granted: staffRoles.filter((role) => after.includes(role) && !before.includes(role)),
    revoked: staffRoles.filter((role) => before.includes(role) && !after.includes(role)),
  };
}

/** What sending the roles would do, in sentences. Empty when nothing would change. */
export function describeRoleChange(before: readonly Role[], after: readonly Role[]): string[] {
  const { granted, revoked } = roleChange(before, after);
  const sentences: string[] = [];
  if (granted.length > 0) sentences.push(`Grants ${roleNames(granted)}.`);
  if (revoked.length > 0) sentences.push(`Takes away ${roleNames(revoked)}.`);
  if (before.length === 0 && after.length > 0) {
    sentences.push('It becomes a staff account, and a staff account can never bid.');
  }
  if (before.length > 0 && after.length === 0) {
    sentences.push('It is no longer a staff account and loses all access to this area.');
  }
  return sentences;
}

type Session = Schema<'AdminUserSession'>;

/** Whether somebody could still be using the session. */
export function sessionState(
  session: Pick<Session, 'revoked_at' | 'idle_expires_at' | 'absolute_expires_at'>,
  now: number,
): 'open' | 'ended' | 'expired' {
  if (session.revoked_at) return 'ended';
  const end = Math.min(
    Date.parse(session.idle_expires_at),
    Date.parse(session.absolute_expires_at),
  );
  return end <= now ? 'expired' : 'open';
}

/** "Firefox on Windows" from a user agent, or null when it names nothing familiar. */
export function deviceWords(userAgent: string | null): string | null {
  if (!userAgent) return null;
  const browser = (
    [
      ['Edge', /\bEdg(e|A|iOS)?\//],
      ['Opera', /\bOPR\//],
      ['Samsung Internet', /\bSamsungBrowser\//],
      ['Firefox', /\b(Firefox|FxiOS)\//],
      ['Chrome', /\b(Chrome|CriOS|HeadlessChrome)\//],
      ['Safari', /\bSafari\//],
    ] as const
  ).find(([, pattern]) => pattern.test(userAgent))?.[0];
  const system = (
    [
      ['Android', /\bAndroid\b/],
      ['iPhone', /\biPhone\b/],
      ['iPad', /\biPad\b/],
      ['Windows', /\bWindows\b/],
      ['macOS', /\bMacintosh\b/],
      ['Linux', /\bLinux\b/],
    ] as const
  ).find(([, pattern]) => pattern.test(userAgent))?.[0];
  if (browser && system) return `${browser} on ${system}`;
  return browser ?? system ?? null;
}
