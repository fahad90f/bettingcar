import { describe, expect, it } from 'vitest';
import type { Schema } from '@/lib/api/types';
import { approvalSituation } from './approval.logic';

const now = Date.parse('2026-12-24T12:00:00Z');
const approval = {
  action: 'cancel_live_auction',
  status: 'pending',
  can_decide: true,
  requested_by: { id: 'requester' },
  expires_at: '2026-12-25T12:00:00Z',
} as Schema<'AdminApproval'>;
const approver = { id: 'second', permissions: ['auctions.approve_live_cancellation'] };

describe('approvalSituation', () => {
  it('lets a second authorised person decide', () => {
    expect(approvalSituation(approval, approver, now)).toEqual({
      canDecide: true,
      canWithdraw: false,
      explanation: null,
    });
  });

  it('never lets the requester decide, not even with every permission', () => {
    const everything = [
      'auctions.request_live_cancellation',
      'auctions.approve_live_cancellation',
      'staff.manage',
    ];
    const own = approvalSituation(approval, { id: 'requester', permissions: everything }, now);
    expect(own).toMatchObject({ canDecide: false, canWithdraw: true });
    expect(own.explanation).toContain('You made this request');
  });

  it('explains every other obstacle', () => {
    const why = (record: typeof approval, viewer = approver) =>
      approvalSituation(record, viewer, now).explanation;
    expect(why({ ...approval, status: 'approved' })).toContain('closed');
    expect(why({ ...approval, expires_at: '2026-12-24T12:00:00Z' })).toContain('in time');
    expect(why(approval, { id: 'third', permissions: [] })).toContain('not approve it');
    expect(why({ ...approval, can_decide: false })).toContain('cannot decide');
  });
});
