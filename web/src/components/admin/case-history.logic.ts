import type { Schema } from '@/lib/api/types';
import { caseAudience, outcomeLabel } from './case-outcomes.logic';
import { humanise, statusWord } from './status';

type AdminCase = Schema<'AdminCase'>;
type CaseEvent = Schema<'AdminCaseEvent'>;

/** Every account the case names, so that an assignment can be told by name. */
function names(record: AdminCase): Map<string, string> {
  const people = [
    record.assigned_to,
    record.subject_user,
    record.opened_by,
    ...record.events.map((event) => event.actor),
  ];
  return new Map(
    people.flatMap((person) => (person ? [[person.id, person.display_name] as const] : [])),
  );
}

const text = (value: unknown): string | null => (typeof value === 'string' ? value : null);

/** What happened, in a few words. The text of the entry, if any, is shown under it. */
export function eventTitle(event: CaseEvent, record: AdminCase): string {
  switch (event.kind) {
    case 'opened':
      return 'Case opened';
    case 'note':
      return 'Note';
    case 'message': {
      if (event.actor_kind === 'user') return 'Message to us';
      const { readers } = caseAudience(record.type);
      return readers ? `Message to ${readers}` : 'Message';
    }
    case 'status_change': {
      const to = text(event.metadata.to);
      return to
        ? `Status changed to “${statusWord('case', to as AdminCase['status']).label}”`
        : 'Status changed';
    }
    case 'assignment': {
      const to = text(event.metadata.to);
      if (!to) return 'Returned to the queue';
      if (to === event.actor?.id) return 'Taken';
      return `Assigned to ${names(record).get(to) ?? 'a colleague'}`;
    }
    case 'decision': {
      const code = text(event.metadata.code) as Schema<'AdminCaseResolutionCode'> | null;
      return code ? `Decided: ${outcomeLabel(record.type, code)}` : 'Dismissed without an outcome';
    }
    case 'evidence':
      return 'Evidence added';
    default:
      return humanise(event.kind);
  }
}

/** Who acted, in words. The system and a visitor without an account have no name. */
export function eventActor(event: CaseEvent): string {
  if (event.actor) return event.actor.display_name;
  return event.actor_kind === 'system' ? 'Automatically' : 'A visitor without an account';
}

/**
 * Who can read an entry. A message a party sent to us is read by its author and the
 * staff, never by the other party.
 */
export function eventReaders(event: CaseEvent, record: AdminCase): string {
  if (event.visible_to_parties) {
    return `Visible to ${caseAudience(record.type).readers ?? 'the people involved'}`;
  }
  if (event.kind === 'message' && event.actor_kind === 'user') return 'Staff and its author only';
  return 'Staff only';
}

/** The private file an evidence entry names, if it names one. */
export const evidenceAsset = (event: CaseEvent): string | null =>
  event.kind === 'evidence' ? text(event.metadata.asset_id) : null;

export interface CaseFact {
  label: string;
  value: { text: string } | { at: string } | { minor: number; currency: string };
}

const labels: Readonly<Record<string, string>> = {
  order_id: 'Payment order',
  provider: 'Payment provider',
  payment_ref: 'Provider’s reference',
  merchant_order: 'Order the provider names',
  provider_status: 'Status at the provider',
  provider_event_id: 'Provider’s event',
  source: 'Found by',
  amount_minor: 'Amount received',
  refunded_minor: 'Refunded',
  refund_due_minor: 'Refund due',
  buyer_total_minor: 'Buyer owes',
  payment_due_at: 'Payment was due',
};

/** Shown elsewhere on the page, or of no use to a person. */
const leftOut = new Set([
  'currency',
  'details',
  'reason_code',
  'opened_by',
  'topic',
  'first_rule',
  'accounts',
  'kind',
  'discrepancy_id',
  'status_when_overdue',
]);

/** The facts recorded when the case was opened that the page does not show otherwise. */
export function caseFacts(record: AdminCase): CaseFact[] {
  const currency = text(record.details.currency);
  return Object.entries(record.details).flatMap(([key, value]): CaseFact[] => {
    if (leftOut.has(key) || value === null || value === undefined) return [];
    const label = labels[key] ?? humanise(key);
    if (key.endsWith('_minor') && typeof value === 'number' && currency) {
      return [{ label, value: { minor: value, currency } }];
    }
    if (key.endsWith('_at') && typeof value === 'string') return [{ label, value: { at: value } }];
    if (typeof value === 'object') return [{ label, value: { text: JSON.stringify(value) } }];
    return [{ label, value: { text: String(value) } }];
  });
}
