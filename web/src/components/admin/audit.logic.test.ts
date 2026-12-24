import { describe, expect, it } from 'vitest';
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
  it('leads to the staff page of a record that has one', () => {
    expect(auditTargetPath({ target_type: 'auction', target_id: ID })).toBe(
      `/admin/auctions/${ID}`,
    );
    expect(auditTargetPath({ target_type: 'seller_profile', target_id: ID })).toBe(
      `/admin/sellers/${ID}`,
    );
  });

  it('is null for a record without a page and for an identifier that is none', () => {
    expect(auditTargetPath({ target_type: 'bid', target_id: ID })).toBeNull();
    expect(auditTargetPath({ target_type: 'auction', target_id: 'queue' })).toBeNull();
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
