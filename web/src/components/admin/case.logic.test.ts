import { describe, expect, it } from 'vitest';
import type { Schema } from '@/lib/api/types';
import { caseTypeLabels } from './labels';
import { caseFacts, eventActor, eventReaders, eventTitle } from './case-history.logic';
import {
  accountsUnderReview,
  caseAudience,
  caseOutcomes,
  dismissal,
  nextStatuses,
} from './case-outcomes.logic';

type AdminCase = Schema<'AdminCase'>;
type CaseEvent = Schema<'AdminCaseEvent'>;
const types = Object.keys(caseTypeLabels) as Schema<'AdminCaseType'>[];

describe('case outcomes', () => {
  it('exist for every type, each saying what it does and does not do', () => {
    for (const type of types) {
      expect(caseOutcomes(type).length, type).toBeGreaterThan(0);
      for (const outcome of caseOutcomes(type)) {
        expect(outcome.does, outcome.code).toMatch(/\.$/);
        expect(outcome.doesNot, outcome.code).toMatch(/\.$/);
      }
      expect(dismissal[type]).toMatch(/\.$/);
    }
  });

  it('never claim that a decision moves money', () => {
    for (const code of ['uphold_buyer_refund', 'mutual_cancel'] as const) {
      const outcome = caseOutcomes('dispute').find((one) => one.code === code);
      expect(outcome?.doesNot).toContain('does not move money');
    }
  });

  it('do not mix between types', () => {
    const codes = (type: Schema<'AdminCaseType'>) => caseOutcomes(type).map(({ code }) => code);
    expect(codes('default_review')).toEqual(['extend_deadline', 'cancel_sale_buyer_default']);
    expect(codes('support_request')).toEqual(['answered']);
  });
});

it('moves an open case between the working statuses and a closed one nowhere', () => {
  expect(nextStatuses('in_review')).toEqual(['open', 'awaiting_approval']);
  expect(nextStatuses('resolved')).toEqual([]);
});

it('names every account of the flags once', () => {
  const subject = (id: string) => ({ user: { id, display_name: id, email: `${id}@example.test` } });
  const record = {
    flags: [{ subjects: [subject('a'), subject('b')] }, { subjects: [subject('b')] }],
  } as unknown as AdminCase;
  expect(accountsUnderReview(record).map(({ id }) => id)).toEqual(['a', 'b']);
});

describe('case history', () => {
  const person = { id: 'p1', display_name: 'Ali', email: 'ali@example.test' };
  const record = {
    type: 'dispute',
    assigned_to: person,
    subject_user: null,
    opened_by: null,
    details: {},
    events: [],
  } as unknown as AdminCase;
  const event = (values: Partial<CaseEvent>) =>
    ({
      actor: person,
      actor_kind: 'staff',
      metadata: {},
      visible_to_parties: false,
      ...values,
    }) as CaseEvent;

  it('says who can read an entry', () => {
    expect(eventReaders(event({ kind: 'note' }), record)).toBe('Staff only');
    expect(eventReaders(event({ kind: 'message', visible_to_parties: true }), record)).toBe(
      `Visible to ${caseAudience('dispute').readers}`,
    );
    expect(eventReaders(event({ kind: 'message', actor_kind: 'user' }), record)).toBe(
      'Staff and its author only',
    );
  });

  it('tells an assignment by name', () => {
    expect(eventTitle(event({ kind: 'assignment', metadata: { to: 'p1' } }), record)).toBe('Taken');
    expect(
      eventTitle(event({ kind: 'assignment', actor: null, metadata: { to: 'p1' } }), record),
    ).toBe('Assigned to Ali');
    expect(eventTitle(event({ kind: 'assignment', metadata: { to: null } }), record)).toBe(
      'Returned to the queue',
    );
  });

  it('names the outcome of a decision', () => {
    const decided = event({ kind: 'decision', metadata: { code: 'mutual_cancel' } });
    expect(eventTitle(decided, record)).toContain('agreed to undo the sale');
    expect(eventTitle(event({ kind: 'decision' }), record)).toContain('Dismissed');
  });

  it('gives an actor without an account a description', () => {
    expect(eventActor(event({ actor: null, actor_kind: 'system' }))).toBe('Automatically');
    expect(eventActor(event({ actor: null, actor_kind: 'user' }))).toContain('visitor');
  });

  it('shows amounts and times of the facts as such', () => {
    expect(
      caseFacts({
        ...record,
        details: {
          currency: 'PKR',
          amount_minor: 500,
          payment_due_at: '2026-12-24T13:00:00Z',
          topic: 'other',
          order_id: 'o-1',
        },
      }),
    ).toEqual([
      { label: 'Amount received', value: { minor: 500, currency: 'PKR' } },
      { label: 'Payment was due', value: { at: '2026-12-24T13:00:00Z' } },
      { label: 'Payment order', value: { text: 'o-1' } },
    ]);
  });
});
