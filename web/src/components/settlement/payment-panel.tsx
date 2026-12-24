'use client';

import { useRouter } from 'next/navigation';
import { useEffect, useState } from 'react';
import { FormProblem } from '@/components/auth/form-problem';
import { useSubmission } from '@/components/auth/use-submission';
import { announce } from '@/components/ui/announcer';
import { Button } from '@/components/ui/button';
import { Notice } from '@/components/ui/notice';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { formatMoney } from '@/lib/format';

const POLL_MS = 3000;
const POLL_LIMIT = 60;

const unavailable: Record<Schema<'PaymentUnavailableReason'>, string | null> = {
  not_buyer: null,
  already_paid: null,
  payments_unavailable:
    'Payments are not enabled on this site yet, so this sale cannot be paid here. Contact us before the due time.',
  on_hold: 'Payment is paused while staff review this sale.',
  settlement_closed: null,
};

/**
 * Sends the buyer to the provider's page, and afterwards waits for the provider's own
 * confirmation. Coming back from that page proves nothing and is never shown as payment.
 */
export function PaymentPanel({
  settlementId,
  total,
  payment,
  holdExplained = false,
}: {
  settlementId: string;
  total: Schema<'Money'>;
  payment: Schema<'SettlementPayment'>;
  /** The page already says why the payment is on hold. */
  holdExplained?: boolean;
}) {
  const router = useRouter();
  const form = useSubmission();
  const [leaving, setLeaving] = useState(false);
  const [gaveUp, setGaveUp] = useState(false);
  const waiting = payment.status === 'pending';

  useEffect(() => {
    if (!waiting) return undefined;
    let polls = 0;
    let stopped = false;
    const timer = setInterval(async () => {
      polls += 1;
      if (polls > POLL_LIMIT) {
        clearInterval(timer);
        setGaveUp(true);
        return;
      }
      try {
        const next = await unwrap(
          api.GET('/v1/me/settlements/{id}/payment', { params: { path: { id: settlementId } } }),
        );
        if (stopped || next.status === 'pending') return;
        clearInterval(timer);
        announce(
          next.status === 'received' ? 'Payment received' : 'The payment did not go through',
        );
        router.refresh();
      } catch {
        // The next poll asks again; the page keeps saying that it is waiting.
      }
    }, POLL_MS);
    return () => {
      stopped = true;
      clearInterval(timer);
    };
  }, [waiting, settlementId, router]);

  async function pay() {
    const session = await form.run(() =>
      unwrap(
        api.POST('/v1/me/settlements/{id}/checkout', { params: { path: { id: settlementId } } }),
      ),
    );
    if (!session) return;
    setLeaving(true);
    window.location.assign(session.redirect_url);
  }

  const reason =
    payment.unavailable_reason && !(holdExplained && payment.unavailable_reason === 'on_hold')
      ? unavailable[payment.unavailable_reason]
      : null;
  return (
    <div className="flex flex-col gap-4">
      <FormProblem message={form.message} />
      {waiting && (
        <Notice title="Waiting for the payment provider" live="polite">
          {gaveUp
            ? 'The confirmation is taking longer than usual. You do not need to pay again; we tell you when it arrives.'
            : 'We mark the sale as paid when the provider confirms it to us. This page updates by itself.'}
        </Notice>
      )}
      {payment.status === 'failed' && (
        <Notice tone="error" title="The last payment did not go through">
          {payment.order?.failure_reason ?? 'Nothing was charged.'} You can try again.
        </Notice>
      )}
      {reason && <Notice tone="attention">{reason}</Notice>}
      {payment.can_pay && (
        <div>
          <Button
            size="lg"
            loading={form.busy || leaving}
            loadingLabel="Opening the payment page"
            onClick={pay}
          >
            {waiting ? 'Return to the payment page' : `Pay ${formatMoney(total)}`}
          </Button>
          <p className="mt-2 text-small text-graphite">
            You pay on the provider’s page. We never see or store card details.
          </p>
        </div>
      )}
    </div>
  );
}
