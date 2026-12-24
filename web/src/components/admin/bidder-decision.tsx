'use client';

import { useState } from 'react';
import { Field } from '@/components/ui/field';
import { MoneyInput } from '@/components/ui/money-input';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { formatMoney, type Money } from '@/lib/format';
import { bidderDecisions } from './profile-decision.logic';
import { StaffAction, type StaffActionProps } from './staff-action';

type Decision = Schema<'AdminBidderDecisionInput'>['decision'];

const actions: Record<Decision, Omit<StaffActionProps, 'send'>> = {
  approve: {
    label: 'Approve',
    variant: 'primary',
    title: 'Approve this bidder?',
    description:
      'The account can then place binding bids on every lot except its own and those of sellers it acts for.',
    confirm: 'Approve the bidder',
    done: 'Bidder approved',
  },
  reject: {
    label: 'Reject',
    title: 'Reject this application?',
    description: 'The applicant can correct the profile and submit it again.',
    reasonHint: 'The applicant reads this, so write it for them.',
    confirm: 'Reject the application',
    done: 'Application rejected',
  },
  suspend: {
    label: 'Suspend',
    title: 'Suspend this bidder?',
    description:
      'The account can no longer bid. No bid is removed: if it holds the highest bid when a lot closes, it still wins that lot.',
    reasonHint: 'The bidder reads this, so write it for them.',
    confirm: 'Suspend the bidder',
    done: 'Bidder suspended',
  },
  reinstate: {
    label: 'Reinstate',
    variant: 'primary',
    title: 'Reinstate this bidder?',
    description: 'The account can bid again.',
    confirm: 'Reinstate the bidder',
    done: 'Bidder reinstated',
  },
};

const changeLimit: Omit<StaffActionProps, 'send'> = {
  label: 'Change the bid limit',
  title: 'Change the bid limit?',
  description: 'The account stays approved. The new limit applies to its next bid on any lot.',
  confirm: 'Save the bid limit',
  done: 'Bid limit saved',
};

export function BidderDecision({
  userId,
  status,
  bidLimit,
}: {
  userId: string;
  status: Schema<'BidderStatus'>;
  bidLimit: Money | null;
}) {
  const [limit, setLimit] = useState('');
  return (
    <div className="flex flex-wrap gap-2">
      {bidderDecisions(status).map((decision) => {
        const takesLimit = decision === 'approve' || decision === 'reinstate';
        const action =
          decision === 'approve' && status === 'approved' ? changeLimit : actions[decision];
        return (
          <StaffAction
            key={decision}
            {...action}
            onOpen={() => setLimit(bidLimit ? (bidLimit.amount.split('.')[0] ?? '') : '')}
            send={(reason) =>
              unwrap(
                api.POST('/v1/admin/bidder-profiles/{user_id}/decision', {
                  params: { path: { user_id: userId } },
                  body: {
                    decision,
                    reason,
                    ...(takesLimit && limit ? { bid_limit: limit } : {}),
                  },
                }),
              )
            }
          >
            {takesLimit
              ? (errors) => (
                  <Field
                    label="Bid limit"
                    optional
                    hint={
                      bidLimit
                        ? `Now ${formatMoney(bidLimit)}. Empty means no limit.`
                        : 'The highest amount the account may bid on any lot. Empty means no limit.'
                    }
                    error={errors.bid_limit}
                  >
                    <MoneyInput value={limit} onValueChange={setLimit} />
                  </Field>
                )
              : undefined}
          </StaffAction>
        );
      })}
    </div>
  );
}
