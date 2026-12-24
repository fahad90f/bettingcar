/*
 * What can be done with the money of a sale, and what stands in the way. It repeats the
 * rules of decideAdminSettlementPayout and refundAdminSettlement so that the page can
 * name an obstacle before somebody fills in a form. The API checks them again.
 */
import type { Schema } from '@/lib/api/types';
import { compareAmounts, fromMinorUnits, toMinorUnits } from '@/lib/amount';

type Settlement = Schema<'AdminSettlement'>;

const onHold = (status: Settlement['status']) =>
  status === 'disputed' || status === 'default_review';
/** Cancelled or paid back: nobody is owed the proceeds any more. */
export const saleUndone = (status: Settlement['status']) =>
  status === 'cancelled' || status === 'refunded';

type PayoutFacts = Pick<Settlement, 'status' | 'paid_at' | 'payout' | 'withheld'>;

/** Everything that stops the proceeds from being released, one by one. */
export function releaseObstacles(sale: PayoutFacts): string[] {
  if (sale.payout.status === 'released') return [];
  if (saleUndone(sale.status)) return ['The sale was undone, so there are no proceeds.'];
  const obstacles: string[] = [];
  if (sale.status === 'disputed') obstacles.push('A dispute is open. Decide its case first.');
  if (sale.status === 'default_review') {
    obstacles.push('The overdue payment is under review. Decide its case first.');
  }
  if (!sale.paid_at) {
    obstacles.push('The payment provider has not confirmed the buyer’s payment.');
  } else if (sale.status !== 'completed' && !onHold(sale.status)) {
    obstacles.push('The buyer and the seller have not both confirmed the handover.');
  }
  if (compareAmounts(sale.payout.amount.amount, '0') <= 0) {
    obstacles.push('Nothing is left to pay out after the deductions.');
  }
  if (!sale.payout.destination && !sale.withheld.includes('payout_destination')) {
    obstacles.push('The seller has no approved bank account to be paid to.');
  }
  return obstacles;
}

export const canRelease = (sale: PayoutFacts): boolean =>
  (sale.payout.status === 'due' || sale.payout.status === 'held') &&
  releaseObstacles(sale).length === 0;

export const canHold = (sale: Pick<Settlement, 'status' | 'payout'>): boolean =>
  (sale.payout.status === 'due' || sale.payout.status === 'not_due') && !saleUndone(sale.status);

/** What the buyer paid and has not been given back. Null when there is nothing. */
export function refundable(orders: Settlement['payment_orders']): Schema<'Money'> | null {
  const order = orders.find(
    ({ status }) => status === 'succeeded' || status === 'partially_refunded',
  );
  if (!order) return null;
  const rest = toMinorUnits(order.amount.amount) - toMinorUnits(order.refunded.amount);
  if (rest <= 0n) return null;
  return { amount: fromMinorUnits(rest), currency: order.amount.currency };
}

export type RefundSituation =
  | { state: 'possible'; amount: Schema<'Money'>; owed: boolean }
  | { state: 'impossible'; why: string };

/** Whether the buyer's money can go back now, and why not. */
export function refundSituation(
  sale: Pick<Settlement, 'status' | 'payout' | 'payment_orders'>,
): RefundSituation {
  const amount = refundable(sale.payment_orders);
  if (!amount) {
    return {
      state: 'impossible',
      why:
        sale.status === 'refunded'
          ? 'Everything the buyer paid has been returned.'
          : 'There is no confirmed payment to return.',
    };
  }
  if (sale.payout.status === 'released') {
    return {
      state: 'impossible',
      why: 'The proceeds have gone to the seller, so the money is no longer held for this sale.',
    };
  }
  if (onHold(sale.status)) {
    return {
      state: 'impossible',
      why: 'Money does not move while a case is undecided. Decide the case first.',
    };
  }
  return { state: 'possible', amount, owed: sale.status === 'cancelled' };
}

/** A refund amount somebody typed. Undefined when it can be sent. */
export function refundProblem(value: string, most: string): string | undefined {
  if (!value) return 'Enter an amount.';
  if (compareAmounts(value, '0') <= 0) return 'Enter an amount above zero.';
  return compareAmounts(value, most) > 0
    ? 'That is more than the buyer paid and has not been given back.'
    : undefined;
}

/** The bank's reference of a transfer, as the API accepts it. */
export function referenceProblem(value: string): string | undefined {
  const length = [...value.trim()].length;
  return length >= 3 && length <= 80
    ? undefined
    : 'Enter the bank’s reference, between 3 and 80 characters.';
}

export const reconciliationWords: Readonly<
  Record<Schema<'AdminReconciledOrder'>['outcome'], string>
> = {
  updated: 'The provider’s record was applied, and the order changed.',
  unchanged: 'The two records already agreed.',
  mismatch: 'The two records disagree in a way that cannot be applied. Nothing was changed.',
  provider_unavailable: 'The provider did not answer. Nothing is known, and nothing was changed.',
};
