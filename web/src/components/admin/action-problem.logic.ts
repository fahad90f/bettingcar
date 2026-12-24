import { waitWords } from '@/components/auth/use-submission';
import type { ApiError } from '@/lib/api/errors';
import type { Schema } from '@/lib/api/types';

export type Blocker = Schema<'AdminBlocker'>;

/** What the API answered when it did not carry a decision out. */
export interface ActionProblem {
  /**
   * `changed`: somebody else acted first, so the page is out of date. `blocked`: things
   * have to be put right first. `refused`: everything else.
   */
  kind: 'changed' | 'blocked' | 'refused';
  title: string;
  message: string;
  /** Every reason the API gave, one by one. */
  blockers: readonly Blocker[];
  /** Messages about single fields. */
  fields: readonly string[];
}

/** Conflicts that mean the record moved on while this page was open. */
const CHANGED: ReadonlySet<string> = new Set([
  'decision_not_applicable',
  'approval_not_pending',
  'approval_expired',
  'approval_already_pending',
  'auction_exists',
  'auction_not_draft',
  'auction_not_cancellable',
  'case_closed',
  'payout_already_released',
]);

const isBlocker = (value: unknown): value is Blocker =>
  typeof value === 'object' &&
  value !== null &&
  typeof (value as Partial<Blocker>).code === 'string' &&
  typeof (value as Partial<Blocker>).message === 'string';

export function describeProblem(error: ApiError): ActionProblem {
  const blockers = Array.isArray(error.problem.blockers)
    ? error.problem.blockers.filter(isBlocker)
    : [];
  const fields = [...new Set(error.fieldErrors.map((field) => field.message))];
  const message =
    error.status === 429
      ? waitWords(error)
      : (error.detail ?? 'That did not work. Try again in a moment.');

  if (blockers.length > 0) {
    return { kind: 'blocked', title: 'Not possible yet', message, blockers, fields };
  }
  if (CHANGED.has(error.code)) {
    return {
      kind: 'changed',
      title: 'This record has changed since you opened it',
      message: `${message} Nothing you entered was saved.`,
      blockers,
      fields,
    };
  }
  return {
    kind: 'refused',
    title: 'Nothing was changed',
    message: fields.length > 0 ? 'Check the form and try again.' : message,
    blockers,
    fields,
  };
}

export const REASON_MIN = 10;
export const REASON_MAX = 1000;

/** The API counts a reason without the space around it. Null when it is long enough. */
export function reasonProblem(reason: string): string | null {
  const length = [...reason.trim()].length;
  if (length < REASON_MIN) return `Give a reason of at least ${REASON_MIN} characters.`;
  if (length > REASON_MAX) return `Keep the reason under ${REASON_MAX} characters.`;
  return null;
}
