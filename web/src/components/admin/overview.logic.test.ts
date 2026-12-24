import { describe, expect, it } from 'vitest';
import type { Schema } from '@/lib/api/types';
import { healthLines, workableQueues } from './overview.logic';

describe('workableQueues', () => {
  it('leaves out withheld counts and keeps real zeros', () => {
    const queues = workableQueues({
      seller_reviews: 0,
      disputes: 2,
      reports: null,
    } as unknown as Schema<'AdminQueueCounts'>).filter((queue) => queue.count !== undefined);
    expect(queues.map(({ key, count }) => [key, count])).toEqual([
      ['seller_reviews', 0],
      ['disputes', 2],
    ]);
  });
});

describe('healthLines', () => {
  const fine: Schema<'AdminHealthSignals'> = {
    overdue_auctions: 0,
    unreconciled_payments: 0,
    expiring_approvals: 0,
    failed_jobs: 0,
    stalled_jobs: 0,
    failed_emails: 0,
  };

  it('puts every signal into a sentence', () => {
    const lines = healthLines(fine);
    expect(lines).toHaveLength(6);
    expect(lines.every((line) => line.healthy && line.text.endsWith('.'))).toBe(true);
  });

  it('starts with what needs attention', () => {
    const [first] = healthLines({ ...fine, stalled_jobs: 1 });
    expect(first).toMatchObject({ key: 'stalled_jobs', healthy: false });
    expect(first?.text).toContain('1 job has waited');
  });
});
