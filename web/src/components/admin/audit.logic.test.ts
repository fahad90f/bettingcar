import { describe, expect, it } from 'vitest';
import { STAFF_PERMISSIONS } from '@/lib/permissions';
import {
  auditActions,
  auditFacts,
  auditTargetLabel,
  auditTargetPath,
  olderEntriesPath,
  readAuditQuery,
} from './audit.logic';

const ID = '0b9f6c1e-7d3a-4c58-9e21-4a6f0d2b8c24';

describe('auditTargetPath', () => {
  const everything = { permissions: STAFF_PERMISSIONS };
  const compliance = {
    permissions: ['bidding.review_suspicious', 'disputes.handle', 'users.view', 'records.view'],
  };
  const about = (target_type: string, target_id = ID, metadata = {}) => ({
    target_type,
    target_id,
    metadata,
  });

  it('leads to the staff page of a record that has one', () => {
    expect(auditTargetPath(about('auction'), everything)).toBe(`/admin/auctions/${ID}`);
    expect(auditTargetPath(about('seller_profile'), everything)).toBe(`/admin/sellers/${ID}`);
    expect(auditTargetPath(about('case'), everything)).toBe(`/admin/cases/${ID}`);
  });

  it('is null for a record without a page and for an identifier that is none', () => {
    expect(auditTargetPath(about('bid'), everything)).toBeNull();
    expect(auditTargetPath(about('auction', 'queue'), everything)).toBeNull();
  });

  it('offers no link to a record the reader may not open', () => {
    expect(auditTargetPath(about('user'), compliance)).toBe(`/admin/users/${ID}`);
    expect(auditTargetPath(about('bidder_profile'), compliance)).toBeNull();
    expect(auditTargetPath(about('seller_profile'), compliance)).toBeNull();
    expect(auditTargetPath(about('dual_approval'), compliance)).toBeNull();
  });

  it('asks for the type of a case, and leaves out one whose type is not recorded', () => {
    const ofType = (case_type: string) => about('case', ID, { case_type });
    expect(auditTargetPath(ofType('dispute'), compliance)).toBe(`/admin/cases/${ID}`);
    expect(auditTargetPath(ofType('support_request'), compliance)).toBeNull();
    expect(auditTargetPath(about('case'), compliance)).toBeNull();
  });

  it('names a kind of record it does not know', () => {
    expect(auditTargetLabel('media_asset')).toBe('File');
    expect(auditTargetLabel('login_attempt')).toBe('Login attempt');
  });
});

describe('readAuditQuery', () => {
  it('reads every filter and the position in the log', () => {
    expect(
      readAuditQuery({
        target_type: 'auction',
        target_id: ID,
        actor: ID,
        action: 'Auction.Cancelled',
        before: '120',
      }),
    ).toEqual({
      filters: { target_type: 'auction', target_id: ID, actor: ID, action: 'auction.cancelled' },
      problems: {},
      before: 120,
    });
  });

  it('leaves out what the API would refuse and says why', () => {
    const query = readAuditQuery({ target_id: ID, actor: 'farah', action: 'cancelled' });
    expect(query.filters).toEqual({});
    expect(query.before).toBeUndefined();
    expect(Object.keys(query.problems).sort()).toEqual(['action', 'actor', 'target_id']);
  });

  it('ignores a position that is not one', () => {
    expect(readAuditQuery({ before: '-3' }).before).toBeUndefined();
    expect(readAuditQuery({ before: '0' }).before).toBeUndefined();
  });

  it('accepts every action it suggests', () => {
    for (const action of auditActions) {
      expect(readAuditQuery({ action }).filters.action, action).toBe(action);
    }
  });

  it('keeps the filters on the next page', () => {
    expect(olderEntriesPath({ action: 'bid.accepted' }, 41)).toBe(
      '/admin/audit?action=bid.accepted&before=41',
    );
  });
});

describe('auditFacts', () => {
  it('shows amounts as money and leaves out what is empty', () => {
    expect(
      auditFacts({
        seq: 17,
        currency: 'PKR',
        amount_minor: 221000000,
        extended: false,
        withheld: [],
        note: null,
        roles: ['admin'],
      }),
    ).toEqual([
      { label: 'Seq', value: { text: '17' } },
      { label: 'Amount', value: { minor: 221000000, currency: 'PKR' } },
      { label: 'Extended', value: { text: 'No' } },
      { label: 'Roles', value: { text: '["admin"]' } },
    ]);
  });

  it('keeps a currency that no amount uses', () => {
    expect(auditFacts({ currency: 'PKR' })).toEqual([
      { label: 'Currency', value: { text: 'PKR' } },
    ]);
  });
});
