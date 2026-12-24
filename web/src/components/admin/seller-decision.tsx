'use client';

import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { sellerDecisions } from './profile-decision.logic';
import { StaffAction, type StaffActionProps } from './staff-action';

type Decision = Schema<'AdminSellerDecisionInput'>['decision'];

const actions: Record<Decision, Omit<StaffActionProps, 'send'>> = {
  verify: {
    label: 'Verify',
    variant: 'primary',
    title: 'Verify this seller?',
    description:
      'The seller’s listings can then be approved and put up for auction. It says that you compared the identity document with the name on the profile, and nothing about who owns a vehicle.',
    confirm: 'Verify the seller',
    done: 'Seller verified',
  },
  reject: {
    label: 'Reject',
    title: 'Reject this profile?',
    description: 'The seller can correct the profile and submit it again.',
    reasonHint: 'The seller reads this, so write it for them.',
    confirm: 'Reject the profile',
    done: 'Profile rejected',
  },
  suspend: {
    label: 'Suspend',
    title: 'Suspend this seller?',
    description:
      'The seller’s listings can no longer be approved or published. Nothing is cancelled: a lot that is already published keeps running, and a settlement in progress continues.',
    reasonHint: 'The seller reads this, so write it for them.',
    confirm: 'Suspend the seller',
    done: 'Seller suspended',
  },
  reinstate: {
    label: 'Reinstate',
    variant: 'primary',
    title: 'Reinstate this seller?',
    description: 'The seller is verified again and can continue where they left off.',
    confirm: 'Reinstate the seller',
    done: 'Seller reinstated',
  },
};

export function SellerDecision({
  userId,
  status,
}: {
  userId: string;
  status: Schema<'SellerStatus'>;
}) {
  return (
    <div className="flex flex-wrap gap-2">
      {sellerDecisions(status).map((decision) => (
        <StaffAction
          key={decision}
          {...actions[decision]}
          send={(reason) =>
            unwrap(
              api.POST('/v1/admin/seller-profiles/{user_id}/decision', {
                params: { path: { user_id: userId } },
                body: { decision, reason },
              }),
            )
          }
        />
      ))}
    </div>
  );
}
