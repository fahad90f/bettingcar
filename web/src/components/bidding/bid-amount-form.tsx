'use client';

import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { MoneyInput } from '@/components/ui/money-input';
import { Notice } from '@/components/ui/notice';
import { cn } from '@/lib/cn';
import { formatMoney } from '@/lib/format';
import { describeMinimumNotice } from './bid-flow.logic';
import { useBidding } from './bidding-provider';
import { ExcludedCosts } from './excluded-costs';
import { LiveCosts } from './live-costs';

export interface BidAmountFormProps {
  /** Set to submit the form from a button outside it (`<Button form={id} type="submit">`). */
  id?: string;
  /** Leave out the form's own "Review bid" button, when the dialog footer provides it. */
  hideSubmit?: boolean;
  /**
   * True for the copy of the form inside the dialog. An explanation of a changed
   * minimum is announced there; the form on the page shows it, silently, only once
   * the dialog has been closed.
   */
  inDialog?: boolean;
  className?: string;
}

/**
 * Where an exact amount is entered. "Use minimum" fills the field and nothing more;
 * submitting the form, by its button or with Enter, opens the review. Nothing in
 * this form places a bid.
 */
export function BidAmountForm({
  id,
  hideSubmit = false,
  inDialog = false,
  className,
}: BidAmountFormProps) {
  const { auction, flow, estimate } = useBidding();
  const { state, check } = flow;
  const notice =
    state.notice && (inDialog || !state.open)
      ? describeMinimumNotice(state.notice, state.amount, auction.min_next_bid)
      : null;
  const error = state.showAmountError && !check.ok ? check.message : undefined;

  return (
    <Form id={id} onSubmit={() => flow.requestReview()} className={cn('flex flex-col', className)}>
      {notice && (
        <Notice
          tone="attention"
          title={notice.title}
          {...(inDialog ? { live: 'polite' as const } : {})}
          className="mb-5"
        >
          <p>{notice.change}</p>
          <p className="mt-1">{notice.consequence}</p>
        </Notice>
      )}

      <Field
        label={
          <span className="flex flex-wrap items-baseline justify-between gap-x-3">
            <span>Your bid</span>
            <span className="font-normal text-graphite">
              Minimum {formatMoney(auction.min_next_bid)}
            </span>
          </span>
        }
        error={error}
      >
        <div className="flex flex-wrap gap-2">
          <div className="min-w-40 flex-1">
            <MoneyInput
              value={state.amount}
              onValueChange={flow.setAmount}
              onBlur={flow.blurAmount}
              currency={auction.currency}
              fractionDigits={flow.fractionDigits}
              enterKeyHint="next"
              data-bid-amount
            />
          </div>
          <Button variant="secondary" onClick={flow.fillMinimum}>
            Use minimum
          </Button>
        </div>
      </Field>

      <LiveCosts
        estimate={estimate}
        bidLabel={check.ok ? 'Your bid' : 'Minimum bid'}
        showExcluded={false}
        className="mt-4"
      />

      {!hideSubmit && (
        <>
          <Button type="submit" size="lg" fullWidth className="mt-5">
            Review bid
          </Button>
          <p className="mt-2 text-small text-graphite">
            Nothing is placed until you confirm on the next step.
          </p>
        </>
      )}

      <ExcludedCosts costs={estimate.breakdown?.excluded_costs ?? []} className="mt-5" />
    </Form>
  );
}
