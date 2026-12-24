import { describe, expect, it } from 'vitest';
import {
  accountDecision,
  describeRoleChange,
  deviceWords,
  roleChange,
  roleNames,
  rolesObstacle,
  sessionState,
} from './account.logic';

const viewer = (...permissions: string[]) => ({ user: { id: 'me' }, permissions });
const member = { id: 'them', status: 'active' as const, roles: [] };

describe('accountDecision', () => {
  it('offers what the status allows', () => {
    expect(accountDecision(member, viewer('users.suspend'))).toEqual({ state: 'suspend' });
    expect(accountDecision({ ...member, status: 'suspended' }, viewer('users.suspend'))).toEqual({
      state: 'reinstate',
    });
  });

  it.each([
    ['a closed account', { ...member, status: 'closed' as const }, ['users.suspend'], 'closed'],
    ['one’s own account', { ...member, id: 'me' }, ['users.suspend'], 'your own account'],
    ['somebody without the permission', member, ['users.view'], 'Compliance or an administrator'],
    [
      'a staff account, without the staff permission',
      { ...member, roles: ['support' as const] },
      ['users.suspend'],
      'Only an administrator',
    ],
  ])('explains why not: %s', (_, account, permissions, words) => {
    const decision = accountDecision(account, viewer(...permissions));
    expect(decision.state === 'none' && decision.why).toContain(words);
  });

  it('lets an administrator decide about a staff account', () => {
    expect(
      accountDecision({ ...member, roles: ['support'] }, viewer('users.suspend', 'staff.manage'))
        .state,
    ).toBe('suspend');
  });
});

describe('staff roles', () => {
  it('are changed by somebody else, on an active account', () => {
    expect(rolesObstacle(member, viewer('staff.manage'))).toBeNull();
    expect(rolesObstacle({ ...member, id: 'me' }, viewer('staff.manage'))).toContain('your own');
    expect(rolesObstacle({ ...member, status: 'suspended' }, viewer())).toContain('not active');
  });

  it('says what a change grants and takes away', () => {
    expect(roleChange(['support', 'finance'], ['finance', 'reviewer'])).toEqual({
      granted: ['reviewer'],
      revoked: ['support'],
    });
    expect(describeRoleChange(['support'], ['support'])).toEqual([]);
    expect(describeRoleChange(['support'], ['reviewer'])).toEqual([
      'Grants Reviewer.',
      'Takes away Support.',
    ]);
    expect(roleNames(['admin', 'support'])).toBe('Support, Administrator');
  });

  it('warns about the first role and about the last', () => {
    expect(describeRoleChange([], ['support']).join(' ')).toContain('can never bid');
    expect(describeRoleChange(['support'], []).join(' ')).toContain('no longer a staff account');
  });
});

describe('sessions', () => {
  const now = Date.parse('2026-12-24T12:00:00Z');
  const session = {
    revoked_at: null,
    idle_expires_at: '2026-12-24T13:00:00Z',
    absolute_expires_at: '2026-12-30T00:00:00Z',
  };

  it('are open until they are ended or run out, whichever limit comes first', () => {
    expect(sessionState(session, now)).toBe('open');
    expect(sessionState({ ...session, revoked_at: '2026-12-24T11:00:00Z' }, now)).toBe('ended');
    expect(sessionState({ ...session, idle_expires_at: '2026-12-24T12:00:00Z' }, now)).toBe(
      'expired',
    );
  });

  it('are named by browser and system when both are known', () => {
    expect(
      deviceWords(
        'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36 Edg/140.0',
      ),
    ).toBe('Edge on Windows');
    expect(
      deviceWords(
        'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1',
      ),
    ).toBe('Safari on iPhone');
    expect(deviceWords('curl/8.5.0')).toBeNull();
    expect(deviceWords(null)).toBeNull();
  });
});
