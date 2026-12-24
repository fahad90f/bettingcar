import type { Schema } from '@/lib/api/types';
import { can, type StaffPermission } from '@/lib/permissions';

type Approval = Schema<'AdminApproval'>;
type Action = Schema<'AdminApprovalAction'>;

export const approvalPermissions = {
  cancel_live_auction: {
    request: 'auctions.request_live_cancellation',
    approve: 'auctions.approve_live_cancellation',
  },
  change_payout_destination: {
    request: 'payout_destinations.request_change',
    approve: 'payout_destinations.approve_change',
  },
} as const satisfies Record<Action, { request: StaffPermission; approve: StaffPermission }>;

/** What approving carries out, and what it leaves alone. */
export const approvalEffects: Readonly<Record<Action, { approve: string; reject: string }>> = {
  cancel_live_auction: {
    approve:
      'The lot is cancelled at once, without a winner. The bids already accepted stay in the ledger. The seller, the bidders and everybody watching are told, with the reason of the request.',
    reject: 'The auction goes on as if nobody had asked. Its deadline does not move.',
  },
  change_payout_destination: {
    approve:
      'Payouts to this seller go to this account from now on, and the account used so far is replaced. No money moves now.',
    reject:
      'This account is never used, and the seller’s current one stays in use. The seller can submit another.',
  },
};

export interface Viewer {
  id: string;
  permissions: readonly string[];
}

export interface ApprovalSituation {
  /** May approve or reject now. */
  canDecide: boolean;
  /** Made the request and can take it back. */
  canWithdraw: boolean;
  /** Why there is no button to approve with. Null when there is one. */
  explanation: string | null;
}

/**
 * What the signed-in person can do about a request, and why not when they cannot. The
 * API decides on every attempt; this only keeps a button from promising what it refuses.
 */
export function approvalSituation(
  approval: Pick<Approval, 'action' | 'status' | 'can_decide' | 'requested_by' | 'expires_at'>,
  viewer: Viewer,
  now: number,
): ApprovalSituation {
  const none = (explanation: string): ApprovalSituation => ({
    canDecide: false,
    canWithdraw: false,
    explanation,
  });
  if (approval.status !== 'pending') return none('This request is closed.');
  if (Date.parse(approval.expires_at) <= now) {
    return none(
      'Nobody decided in time, so this request can no longer be approved. A new one is needed.',
    );
  }
  if (approval.requested_by.id === viewer.id) {
    return {
      canDecide: false,
      canWithdraw: can(viewer, approvalPermissions[approval.action].request),
      explanation:
        'You made this request, so you cannot approve or reject it. A different authorised member of staff has to decide. An administrator is no exception.',
    };
  }
  if (!can(viewer, approvalPermissions[approval.action].approve)) {
    return none(
      'Your role can ask for this but not approve it. A member of staff with the permission to approve has to decide.',
    );
  }
  if (!approval.can_decide) return none('You cannot decide this request.');
  return { canDecide: true, canWithdraw: false, explanation: null };
}
