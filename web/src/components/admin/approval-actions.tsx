'use client';

import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { approvalEffects } from './approval.logic';
import { StaffAction } from './staff-action';

type Action = Schema<'AdminApprovalAction'>;

const words: Record<Action, { approve: string; title: string; done: string }> = {
  cancel_live_auction: {
    approve: 'Approve and cancel the lot',
    title: 'Approve the cancellation of this live lot?',
    done: 'Approved. The lot is cancelled',
  },
  change_payout_destination: {
    approve: 'Approve and use this account',
    title: 'Approve this payout destination?',
    done: 'Approved. The account is active',
  },
};

/** The second seat: approving carries the action out, rejecting leaves things as they are. */
export function DecideApproval({ approvalId, action }: { approvalId: string; action: Action }) {
  return (
    <div className="flex flex-wrap gap-2">
      <StaffAction
        label="Approve"
        variant="primary"
        title={words[action].title}
        description={approvalEffects[action].approve}
        irreversible
        confirm={words[action].approve}
        done={words[action].done}
        send={(reason) =>
          unwrap(
            api.POST('/v1/admin/approvals/{id}/approve', {
              params: { path: { id: approvalId } },
              body: { reason },
            }),
          )
        }
      />
      <StaffAction
        label="Reject"
        title="Reject this request?"
        description={approvalEffects[action].reject}
        reasonHint="The person who asked reads this."
        confirm="Reject the request"
        done="Request rejected"
        send={(reason) =>
          unwrap(
            api.POST('/v1/admin/approvals/{id}/reject', {
              params: { path: { id: approvalId } },
              body: { reason },
            }),
          )
        }
      />
    </div>
  );
}

export function WithdrawApproval({ approvalId, action }: { approvalId: string; action: Action }) {
  return (
    <StaffAction
      label="Withdraw the request"
      title="Take this request back?"
      description={
        action === 'cancel_live_auction'
          ? 'Nothing is cancelled and the auction goes on. It can be asked for again.'
          : 'The account stays unused until approval is asked for again.'
      }
      confirm="Withdraw the request"
      done="Request withdrawn"
      send={(reason) =>
        unwrap(
          api.POST('/v1/admin/approvals/{id}/withdraw', {
            params: { path: { id: approvalId } },
            body: { reason },
          }),
        )
      }
    />
  );
}
