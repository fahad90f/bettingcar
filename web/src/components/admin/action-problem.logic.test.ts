import { describe, expect, it } from 'vitest';
import { ApiError } from '@/lib/api/errors';
import { describeProblem, reasonProblem } from './action-problem.logic';

const problem = (status: number, code: string, more: Record<string, unknown> = {}) =>
  new ApiError(status, { type: 'about:blank', title: 'Problem', status, code, ...more });

describe('describeProblem', () => {
  it('lists the blockers one by one', () => {
    const blockers = [
      { code: 'reserve_missing', message: 'The seller has not set a reserve.' },
      { code: 'starts_in_past', message: 'The start has passed.' },
    ];
    expect(
      describeProblem(problem(422, 'not_publishable', { detail: 'Not yet.', blockers })),
    ).toMatchObject({ kind: 'blocked', message: 'Not yet.', blockers });
  });

  it('says that somebody else decided first', () => {
    const answer = describeProblem(
      problem(409, 'approval_not_pending', { detail: 'It was approved.' }),
    );
    expect(answer.kind).toBe('changed');
    expect(answer.message).toBe('It was approved. Nothing you entered was saved.');
  });

  it('repeats messages about fields once', () => {
    const answer = describeProblem(
      problem(422, 'validation_failed', {
        errors: [
          { field: 'a', code: 'x', message: 'Too short.' },
          { field: 'b', code: 'x', message: 'Too short.' },
        ],
      }),
    );
    expect(answer).toMatchObject({ kind: 'refused', fields: ['Too short.'] });
  });

  it('gives the API’s own words for any other refusal', () => {
    expect(
      describeProblem(problem(409, 'last_admin', { detail: 'This would leave no admin.' })),
    ).toMatchObject({ kind: 'refused', message: 'This would leave no admin.' });
  });
});

describe('reasonProblem', () => {
  it('counts what the API counts', () => {
    expect(reasonProblem('   too short   ')).toContain('at least 10');
    expect(reasonProblem('Long enough now.')).toBeNull();
    expect(reasonProblem('x'.repeat(1001))).toContain('under 1000');
  });
});
