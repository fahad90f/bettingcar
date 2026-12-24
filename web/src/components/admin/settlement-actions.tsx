'use client';

import { useState } from 'react';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { MoneyInput } from '@/components/ui/money-input';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { formatMoney } from '@/lib/format';
import { reconciliationWords, referenceProblem, refundProblem } from './settlement.logic';
import { StaffAction } from './staff-action';
import { humanise } from './status';

type Money = Schema<'Money'>;

/** Records a transfer that finance has already sent. Nothing is sent from here. */
export function ReleasePayout({
  settlementId,
  amount,
  account,
}: {
  settlementId: string;
  amount: Money;
  /** Where it went: "Demo Bank, ending in 0010, held by Nadia Saleem". */
  account: string;
}) {
  const [reference, setReference] = useState('');
  return (
    <StaffAction
      label="Record the release"
      variant="primary"
      title="Record that the seller has been paid?"
      description={
        <>
          <p>
            It records a transfer of {formatMoney(amount)} to {account}. It does not send the money:
            make the transfer at the bank first.
          </p>
          <p className="mt-2">
            Afterwards the payout cannot be held or changed, and the buyer’s payment can no longer
            be returned from here. The seller is told.
          </p>
        </>
      }
      irreversible
      confirm="Record the release"
      done="Release recorded"
      onOpen={() => setReference('')}
      check={() => ({ reference: referenceProblem(reference) })}
      send={(reason) =>
        unwrap(
          api.POST('/v1/admin/settlements/{id}/payout', {
            params: { path: { id: settlementId } },
            body: { action: 'release', reference: reference.trim(), reason },
          }),
        )
      }
    >
      {(errors) => (
        <Field
          label="Bank’s reference for the transfer"
          hint="From the confirmation of the bank. The seller sees it."
          error={errors.reference}
        >
          <Input
            value={reference}
            maxLength={80}
            autoComplete="off"
            onChange={(event) => setReference(event.target.value)}
          />
        </Field>
      )}
    </StaffAction>
  );
}

export function HoldPayout({ settlementId }: { settlementId: string }) {
  return (
    <StaffAction
      label="Hold the payout"
      title="Hold the seller’s proceeds?"
      description="They are not released until somebody in finance releases them. The sale itself goes on, and the seller sees that the payout is held."
      confirm="Hold the payout"
      done="Payout held"
      send={(reason) =>
        unwrap(
          api.POST('/v1/admin/settlements/{id}/payout', {
            params: { path: { id: settlementId } },
            body: { action: 'hold', reason },
          }),
        )
      }
    />
  );
}

/** Asks the payment provider to return money to the buyer. */
export function RefundBuyer({ settlementId, most }: { settlementId: string; most: Money }) {
  const [amount, setAmount] = useState(most.amount);
  return (
    <StaffAction
      label="Refund the buyer"
      title="Return money to the buyer?"
      description="The payment provider is asked to return the amount the way it was paid. It counts as refunded only once the provider has confirmed it, which can take a while."
      irreversible
      confirm="Ask the provider for the refund"
      done="Refund requested from the provider"
      onOpen={() => setAmount(most.amount)}
      check={() => ({ amount: refundProblem(amount, most.amount) })}
      send={(reason) =>
        unwrap(
          api.POST('/v1/admin/settlements/{id}/refund', {
            params: { path: { id: settlementId } },
            body: { amount, reason },
          }),
        )
      }
    >
      {(errors) => (
        <Field
          label="Amount to return"
          hint={`At most ${formatMoney(most)}: what was paid and not yet given back.`}
          error={errors.amount}
          className="sm:max-w-xs"
        >
          <MoneyInput value={amount} onValueChange={setAmount} />
        </Field>
      )}
    </StaffAction>
  );
}

/** Reads the payments from the provider and says, order by order, what came of it. */
export function ReconcileSettlement({
  settlementId,
  label = 'Compare with the provider',
  labelFor,
}: {
  settlementId: string;
  label?: string;
  labelFor?: string;
}) {
  const [orders, setOrders] = useState<Schema<'AdminReconciledOrder'>[] | null>(null);
  return (
    <div className="flex flex-col gap-3">
      <div>
        <StaffAction
          label={label}
          labelFor={labelFor}
          size="sm"
          title="Compare the payments with the provider?"
          description="The provider’s own record of each payment order is read and applied under the usual rules. Nothing is marked as paid because somebody here says so."
          confirm="Read the provider’s record"
          done="Compared with the provider"
          onOpen={() => setOrders(null)}
          send={async (reason) => {
            const result = await unwrap(
              api.POST('/v1/admin/settlements/{id}/reconcile', {
                params: { path: { id: settlementId } },
                body: { reason },
              }),
            );
            setOrders(result.orders);
          }}
        />
      </div>
      <div role="status" className="text-small">
        {orders?.length === 0 && 'There is no payment order to compare.'}
        {orders && orders.length > 0 && (
          <ul className="flex flex-col gap-2">
            {orders.map((order) => (
              <li key={order.order_id}>
                <span className="font-semibold">
                  {order.provider_status
                    ? `At the provider: ${humanise(order.provider_status).toLowerCase()}.`
                    : 'No answer.'}
                </span>{' '}
                {reconciliationWords[order.outcome]} {order.note}
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  );
}
