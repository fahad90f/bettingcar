/* What the statuses of a sale mean, in words both parties can read. */
import type { StatusTone } from '@/components/ui/status-label';
import type { Schema } from '@/lib/api/types';
import type { SaleRole } from '@/lib/routes';

interface Words {
  tone: StatusTone;
  label: string;
}

export const settlementStatus: Record<Schema<'SettlementStatus'>, Words> = {
  awaiting_payment: { tone: 'attention', label: 'Awaiting payment' },
  payment_pending: { tone: 'attention', label: 'Payment being confirmed' },
  paid: { tone: 'positive', label: 'Paid' },
  in_handover: { tone: 'positive', label: 'Handover in progress' },
  completed: { tone: 'inactive', label: 'Completed' },
  default_review: { tone: 'critical', label: 'Overdue, under review' },
  disputed: { tone: 'attention', label: 'On hold: dispute' },
  cancelled: { tone: 'inactive', label: 'Cancelled' },
  refunded: { tone: 'inactive', label: 'Refunded' },
};

export const paymentStatus: Record<Schema<'SettlementPaymentStatus'>, Words> = {
  not_started: { tone: 'attention', label: 'Not paid yet' },
  pending: { tone: 'attention', label: 'Waiting for confirmation' },
  received: { tone: 'positive', label: 'Received' },
  failed: { tone: 'critical', label: 'The last attempt failed' },
  partially_refunded: { tone: 'neutral', label: 'Partly refunded' },
  refunded: { tone: 'inactive', label: 'Refunded' },
};

export const stepStatus: Record<Schema<'HandoverStepStatus'>, Words> = {
  pending: { tone: 'inactive', label: 'To do' },
  in_progress: { tone: 'attention', label: 'In progress' },
  done: { tone: 'positive', label: 'Done' },
  waived: { tone: 'inactive', label: 'Not needed' },
  blocked: { tone: 'attention', label: 'On hold' },
};

export const payoutStatus: Record<Schema<'PayoutStatus'>, Words> = {
  not_due: { tone: 'inactive', label: 'Not due yet' },
  due: { tone: 'attention', label: 'Due' },
  held: { tone: 'attention', label: 'Held' },
  released: { tone: 'positive', label: 'Released' },
};

export const caseStatus: Record<Schema<'CaseStatus'>, Words> = {
  open: { tone: 'attention', label: 'Open' },
  in_review: { tone: 'attention', label: 'Being reviewed' },
  awaiting_approval: { tone: 'attention', label: 'Awaiting a second decision' },
  resolved: { tone: 'positive', label: 'Resolved' },
  dismissed: { tone: 'inactive', label: 'Closed without action' },
};

export const disputeReasons: Record<Schema<'DisputeReason'>, string> = {
  not_as_described: 'The car is not as described',
  documents_problem: 'A problem with the documents',
  not_handed_over: 'The car was not handed over',
  not_collected: 'The car was not collected',
  transfer_not_completed: 'The transfer was not completed',
  payment_problem: 'A problem with the payment',
  other: 'Something else',
};

export const responsibleWords: Record<Schema<'HandoverResponsible'>, string> = {
  buyer: 'Buyer',
  seller: 'Seller',
  both: 'Buyer and seller',
  staff: 'Our staff',
  system: 'Automatic',
};

type StepCode = Schema<'HandoverStepCode'>;

/** The next step as something to do, for the person whose move it is. */
const yourMove: Record<StepCode, string> = {
  payment: 'pay for the car',
  pickup_arranged: 'agree a time for the collection',
  documents_ready: 'get the documents ready and confirm it',
  vehicle_collected: 'confirm that the car was handed over',
  transfer_submitted: 'submit the transfer of registration and confirm it',
  transfer_completed: 'upload the proof of transfer',
  completion_confirmed: 'confirm that everything is complete',
  payout_released: 'our staff release the proceeds',
};

/** The same step for somebody who is waiting for it. */
const waitingFor: Record<StepCode, string> = {
  payment: 'the payment',
  pickup_arranged: 'a collection time',
  documents_ready: 'the documents',
  vehicle_collected: 'the handover to be confirmed',
  transfer_submitted: 'the transfer to be submitted',
  transfer_completed: 'the proof of transfer',
  completion_confirmed: 'the final confirmation',
  payout_released: 'the proceeds to be released',
};

const waitingOn: Record<Schema<'HandoverResponsible'>, string> = {
  buyer: 'Waiting for the buyer',
  seller: 'Waiting for the seller',
  both: 'Waiting for the other side',
  staff: 'Waiting for our staff',
  system: 'Waiting',
};

/** What happens next in a sale, as one line said to one of its two sides. */
export function nextStepLine(
  sale: Pick<Schema<'SettlementSummary'>, 'next_step' | 'needs_action'>,
  side: SaleRole,
): string | null {
  const step = sale.next_step;
  if (!step) return null;
  const mine = step.responsible === side || step.responsible === 'both';
  if (sale.needs_action && mine) return `Next: ${yourMove[step.code]}`;
  return `${waitingOn[step.responsible]}: ${waitingFor[step.code]}`;
}

/** The state of a handover step, as one of the two parties sees it. */
export function stepStateLabel(
  step: Pick<
    Schema<'HandoverStep'>,
    'status' | 'can_act' | 'buyer_confirmed_at' | 'seller_confirmed_at'
  >,
  side: SaleRole,
): string {
  if (step.can_act) return 'Waiting for you';
  const mine = side === 'buyer' ? step.buyer_confirmed_at : step.seller_confirmed_at;
  if (step.status === 'in_progress' && mine) return 'Waiting for the other side';
  return stepStatus[step.status].label;
}
