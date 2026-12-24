/*
 * The outcomes a case can be closed with, by type, and what each one does and does not do.
 * It follows the table at resolveAdminCase in api/src/admin-operations.yaml. A decision on
 * a case never moves money, so every outcome that owes a refund says who issues it.
 */
import type { Schema } from '@/lib/api/types';
import type { StaffPermission } from '@/lib/permissions';

type CaseType = Schema<'AdminCaseType'>;
type Code = Schema<'AdminCaseResolutionCode'>;

export interface CaseOutcome {
  code: Code;
  label: string;
  does: string;
  doesNot: string;
  /** Beyond the permission of the case's type. */
  needs?: StaffPermission;
  /** Asks for the buyer's new payment deadline. */
  deadline?: true;
}

const refundByFinance =
  'It does not move money: finance issues the refund on the settlement page, and it counts as refunded only once the payment provider confirms it.';

const outcomes: Readonly<Record<CaseType, readonly CaseOutcome[]>> = {
  dispute: [
    {
      code: 'uphold_seller_continue',
      label: 'The complaint is not upheld: the sale continues',
      does: 'The settlement leaves its hold and continues from the step it was at before the dispute.',
      doesNot: 'It does not release the seller’s payout: finance does that when it is due.',
    },
    {
      code: 'uphold_buyer_refund',
      label: 'The complaint is upheld: the buyer is refunded',
      does: 'The sale is cancelled, the seller is not paid, and what the buyer paid is recorded as due back.',
      doesNot: refundByFinance,
    },
    {
      code: 'mutual_cancel',
      label: 'Buyer and seller agreed to undo the sale',
      does: 'The sale is cancelled, the seller is not paid, and what the buyer paid is recorded as due back.',
      doesNot: refundByFinance,
    },
  ],
  default_review: [
    {
      code: 'extend_deadline',
      label: 'Give the buyer more time',
      does: 'The buyer can pay until the new deadline, and the settlement waits for payment again.',
      doesNot: 'It does not charge the buyer for paying late.',
      deadline: true,
    },
    {
      code: 'cancel_sale_buyer_default',
      label: 'Cancel the sale because the buyer did not pay',
      does: 'The sale is cancelled and the vehicle stays unsold in that auction. The seller can list it again.',
      doesNot:
        'It charges nobody, neither this buyer nor the next bidder, and it does not offer the lot to anybody else.',
    },
  ],
  settlement_exception: [
    {
      code: 'retry',
      label: 'Try the failed step again',
      does: 'The step that failed is queued once more.',
      doesNot: 'It does not send a second payment: the provider recognises a repeated request.',
    },
    {
      code: 'manual_reconcile',
      label: 'The difference is cleared up with the provider',
      does: 'The order is read from the provider again. The case closes only if the two records then agree.',
      doesNot: 'It does not let anybody enter an amount or a status by hand.',
    },
    {
      code: 'cancel',
      label: 'Cancel the settlement',
      does: 'The sale is cancelled, and what the buyer paid is recorded as due back.',
      doesNot: refundByFinance,
    },
  ],
  suspicious_bidding: [
    {
      code: 'no_action',
      label: 'Nothing to do',
      does: 'The flags are marked as reviewed.',
      doesNot: 'It changes nothing for the accounts, and they are not told.',
    },
    {
      code: 'warn',
      label: 'Warn the accounts',
      does: 'The accounts under review are sent a warning, and the flags are marked as reviewed.',
      doesNot: 'It does not stop them bidding.',
    },
    {
      code: 'suspend_accounts',
      label: 'Suspend the accounts',
      does: 'The accounts under review are suspended and can no longer bid. The flags are marked as reviewed.',
      doesNot:
        'It removes no bid and cancels no lot. A live lot is cancelled only by request, with a second person’s approval.',
      needs: 'users.suspend',
    },
  ],
  report: [
    {
      code: 'no_action',
      label: 'The report did not show a problem',
      does: 'The case is closed with your reason.',
      doesNot: 'It changes nothing about the lot.',
    },
    {
      code: 'listing_corrected',
      label: 'The problem has been put right',
      does: 'It records that the correction was made, for example that a photograph was taken down.',
      doesNot: 'It makes no correction itself: do that first, on the listing.',
    },
    {
      code: 'auction_cancellation_requested',
      label: 'Cancellation of the lot has been requested',
      does: 'It records that the report justified asking for the lot to be cancelled.',
      doesNot: 'It does not ask for it: an auction manager does that on the auction’s page.',
    },
  ],
  support_request: [
    {
      code: 'answered',
      label: 'The request was answered',
      does: 'The case is closed with your reason.',
      doesNot: 'It sends nothing: write the answer as a message first.',
    },
  ],
};

export const caseOutcomes = (type: CaseType): readonly CaseOutcome[] => outcomes[type];

export function outcomeLabel(type: CaseType, code: Code): string {
  return outcomes[type].find((outcome) => outcome.code === code)?.label ?? code;
}

/** What closing the case without an outcome releases. */
export const dismissal: Readonly<Record<CaseType, string>> = {
  dispute:
    'The settlement leaves its hold and continues from the step it was at before the dispute.',
  default_review:
    'The settlement leaves the review and continues from the step it was at, for example because the payment has arrived.',
  settlement_exception: 'The settlement continues from the step it was at.',
  suspicious_bidding: 'The flags are marked as reviewed. Nothing changes for the accounts.',
  report: 'Nothing changes about the lot. Dismiss a duplicate, or a report that is not one.',
  support_request: 'Nobody is written to. Dismiss a duplicate, or a message that needs no answer.',
};

/** Who reads the reason of the decision, besides the audit log. */
export function reasonReaders(type: CaseType): string | undefined {
  return type === 'dispute'
    ? 'The buyer and the seller both read this, so write it for them.'
    : undefined;
}

export interface CaseAudience {
  /** Who can read a message: "the buyer and the seller". Null when nobody can. */
  readers: string | null;
  /** How it reaches them, or why nobody is written to. */
  explanation: string;
}

/** Who reads a message written in a case of this type. A note is read by staff only. */
export function caseAudience(type: CaseType): CaseAudience {
  switch (type) {
    case 'dispute':
    case 'default_review':
    case 'settlement_exception':
      return {
        readers: 'the buyer and the seller',
        explanation: 'Both read it on the page of their sale.',
      };
    case 'report':
      return {
        readers: 'the person who sent the report',
        explanation: 'It is sent by email to the address the report came from.',
      };
    case 'support_request':
      return {
        readers: 'the person who wrote to us',
        explanation: 'It is sent by email to the address the request came from.',
      };
    case 'suspicious_bidding':
      return {
        readers: null,
        explanation:
          'Nobody outside the staff is written to: accounts under review are not told about it here.',
      };
  }
}

/** The statuses an open case can be moved to from the one it has. */
export function nextStatuses(
  status: Schema<'CaseStatus'>,
): Schema<'AdminCaseStatusInput'>['status'][] {
  if (!isOpenCase(status)) return [];
  return (['open', 'in_review', 'awaiting_approval'] as const).filter((next) => next !== status);
}

export const isOpenCase = (status: Schema<'CaseStatus'>): boolean =>
  status !== 'resolved' && status !== 'dismissed';

/** The accounts a suspicious-bidding decision reaches: every one its flags name, once. */
export function accountsUnderReview(record: Schema<'AdminCase'>): Schema<'AdminUserRef'>[] {
  const accounts = new Map<string, Schema<'AdminUserRef'>>();
  for (const flag of record.flags) {
    for (const { user } of flag.subjects) accounts.set(user.id, user);
  }
  return [...accounts.values()];
}
