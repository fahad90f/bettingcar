import { describe, expect, it } from 'vitest';
import { describeEvidence, describeRule, flagRules, flagRuleTitle } from './flag-evidence.logic';

describe('flag rules', () => {
  it('covers every check of the bidding domain', () => {
    expect([...flagRules].sort()).toEqual([
      'alternating_bidders',
      'new_account_burst',
      'seller_shared_address',
      'seller_shared_device',
      'shared_address',
      'shared_device',
      'shared_identity',
      'shared_payout',
    ]);
  });

  it('says for each one what it does not prove', () => {
    for (const code of flagRules) expect(describeRule(code).caution, code).not.toBe('');
  });

  it('still names a check it does not know', () => {
    expect(flagRuleTitle('late_withdrawals')).toBe('Late withdrawals');
    expect(describeRule('late_withdrawals').meaning).toContain('as it was stored');
  });
});

describe('describeEvidence', () => {
  it('puts the evidence into words', () => {
    expect(
      describeEvidence({
        alternating_bids: 6,
        first_bid_at: '2026-12-20T10:00:00Z',
        last_bid_at: '2026-12-20T10:20:00Z',
      }),
    ).toEqual([
      { label: 'Bids in turn', value: { text: '6 bids' } },
      { label: 'First of them', value: { at: '2026-12-20T10:00:00Z' } },
      { label: 'Last of them', value: { at: '2026-12-20T10:20:00Z' } },
    ]);
    expect(
      describeEvidence({
        bid_address_matches_sign_in_of: 'seller_team',
        same_device_description: false,
      }),
    ).toEqual([
      { label: 'Who signed in from there', value: { text: 'Somebody on the seller’s team' } },
      { label: 'Device', value: { text: 'A different description' } },
    ]);
  });

  it('hides nothing a newer check records', () => {
    expect(describeEvidence({ odd_hours: 3, pairs: [['a', 'b']], empty: null })).toEqual([
      { label: 'Odd hours', value: { text: '3' } },
      { label: 'Pairs', value: { text: '[["a","b"]]' } },
    ]);
  });
});
