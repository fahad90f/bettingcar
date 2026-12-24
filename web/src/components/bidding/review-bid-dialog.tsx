'use client';

import { useEffect, useId, useRef, useState, type ReactNode } from 'react';
import { FreshAuthForm } from '@/components/auth/use-fresh-auth';
import { Button } from '@/components/ui/button';
import { DateTime } from '@/components/ui/date-time';
import { Dialog, DialogBody, DialogContent, DialogFooter } from '@/components/ui/dialog';
import { LinkButton } from '@/components/ui/link';
import { Notice } from '@/components/ui/notice';
import { Spinner } from '@/components/ui/spinner';
import { formatLot, formatMoney } from '@/lib/format';
import { signInPath } from '@/lib/routes';
import { BidAmountForm } from './bid-amount-form';
import { BidBlockers } from './bid-blockers';
import { isDismissible, type Explanation, type FlowStep } from './bid-flow.logic';
import { BidQuoteReview } from './bid-quote-review';
import { BidTermsStep } from './bid-terms-step';
import { exactDateTime, hasSeconds, nextSteps } from './bid-view.logic';
import { useBidding } from './bidding-provider';

/** Marks what takes focus when the dialog closes and its opener no longer exists. */
export const FOCUS_RETURN_ATTRIBUTE = 'data-bid-focus-return';

function Waiting({ children }: { children: ReactNode }) {
  return (
    <p role="status" className="flex items-start gap-3 text-body text-ink">
      <Spinner size={20} className="mt-0.5 shrink-0 text-green" />
      <span>{children}</span>
    </p>
  );
}

function header(step: FlowStep, lotLabel: string): { title: string; description: string } {
  switch (step.name) {
    case 'idle':
    case 'amount':
      return {
        title: `Your bid on ${lotLabel}`,
        description:
          'Enter the exact amount you want to offer. You review the costs before anything is placed.',
      };
    case 'terms':
      return {
        title: 'Accept the buyer terms',
        description: 'The terms must be accepted before your bid can be prepared.',
      };
    case 'verify':
      return {
        title: 'Confirm it is you',
        description:
          'For a bid of this size we check again who is bidding. The costs come next, and nothing has been placed.',
      };
    case 'quoting':
      return { title: 'Review bid', description: 'Nothing has been placed.' };
    case 'review':
      return {
        title: 'Review bid',
        description:
          'Check the vehicle, the amount and the costs. A bid cannot be withdrawn once it is placed.',
      };
    case 'submitting':
    case 'recovering':
      return {
        title: 'Checking your bid',
        description:
          'Your bid has been sent. Please keep this page open until the auction has answered.',
      };
    case 'unresolved':
      return {
        title: 'We could not confirm your bid',
        description: 'Nothing more is sent until we know what happened to it.',
      };
    case 'not_received':
      return {
        title: 'Your bid was not placed',
        description: 'The auction has no record of it.',
      };
    case 'accepted':
      return { title: 'Bid accepted', description: 'The auction has recorded your bid.' };
    case 'refused':
      return { title: step.explanation.title, description: 'Your bid was not placed.' };
  }
}

/**
 * Focus goes to the amount when it is asked for and otherwise to the dialog itself,
 * which reads out its title. It never goes to the final button.
 */
function focusStep(contentId: string, name: FlowStep['name']): void {
  const content = document.getElementById(contentId);
  if (!content) return;
  if (name === 'amount') {
    content.querySelector<HTMLInputElement>('input[data-bid-amount]')?.focus();
  } else if (name !== 'submitting') {
    content.focus();
  }
}

const isShown = (element: HTMLElement) =>
  element.isConnected &&
  (typeof element.checkVisibility !== 'function' || element.checkVisibility());

/**
 * Where focus goes when the dialog closes: back to whatever opened it or, when that is
 * gone (after a bid the entry form no longer exists), to the bidding region on screen.
 */
function returnFocus(opener: HTMLElement | null): void {
  if (opener && isShown(opener)) {
    opener.focus();
    return;
  }
  for (const region of document.querySelectorAll<HTMLElement>(`[${FOCUS_RETURN_ATTRIBUTE}]`)) {
    if (isShown(region)) {
      region.focus();
      return;
    }
  }
}

interface RefusalProps {
  explanation: Explanation;
  /** The lot page, for links that come back to it. */
  returnTo: string;
  onClose: () => void;
  onEdit: () => void;
}

/** A refusal in words, with what stands in the way and the one thing to do next. */
function Refusal({ explanation, returnTo, onClose, onEdit }: RefusalProps) {
  const steps = nextSteps(explanation.blockers, returnTo);
  return (
    <>
      <DialogBody>
        {/* The dialog's title is the headline; the notice carries the explanation. */}
        <Notice tone={explanation.tone}>
          <p className="text-body">{explanation.body}</p>
        </Notice>
        {steps.length > 0 && (
          <BidBlockers heading="Before you can bid" steps={steps} className="mt-5" />
        )}
      </DialogBody>
      <DialogFooter>
        <Button variant="secondary" size="lg" onClick={onClose}>
          Close
        </Button>
        {explanation.next === 'edit_amount' && (
          <Button key="edit" size="lg" onClick={onEdit}>
            Change amount
          </Button>
        )}
        {explanation.next === 'review_again' && (
          <Button key="again" size="lg" onClick={onEdit}>
            Review bid again
          </Button>
        )}
        {explanation.next === 'sign_in' && (
          <LinkButton href={signInPath(returnTo)} size="lg">
            Sign in
          </LinkButton>
        )}
      </DialogFooter>
    </>
  );
}

/**
 * The one dialog of the bid flow. It takes the amount on small screens, asks for the
 * buyer terms when they have not been accepted, shows the server's quote, and holds
 * the only control in the product that places a bid: the final button, which carries
 * the exact amount of the quote.
 *
 * That button is never focused when it appears, does not answer for a moment after
 * it does, and exists only while a current quote is on screen.
 */
export function ReviewBidDialog() {
  const { lot, flow, returnTo } = useBidding();
  const { state } = flow;
  const contentId = useId();
  const formId = useId();
  const opener = useRef<HTMLElement | null>(null);

  // While the dialog closes it keeps showing the step it closed on.
  const [lastStep, setLastStep] = useState(state.step);
  if (state.step.name !== 'idle' && state.step !== lastStep) setLastStep(state.step);
  const step = state.step.name === 'idle' ? lastStep : state.step;
  const open = state.open && state.step.name !== 'idle';

  // Only a change of step moves focus.
  const stepName = step.name;
  useEffect(() => {
    if (open) focusStep(contentId, stepName);
  }, [open, stepName, contentId]);

  const { title, description } = header(step, formatLot(lot.lot_number));
  // Sized like the main action beside them, so the footer is one row of equal buttons.
  const close = (
    <Button variant="secondary" size="lg" onClick={flow.dismiss}>
      Close
    </Button>
  );
  const cancel = (
    <Button variant="secondary" size="lg" onClick={flow.dismiss}>
      Cancel
    </Button>
  );

  let content: ReactNode = null;
  switch (step.name) {
    case 'idle':
      break;

    case 'amount':
      content = (
        <>
          <DialogBody>
            <BidAmountForm id={formId} hideSubmit inDialog />
          </DialogBody>
          <DialogFooter>
            {cancel}
            <Button key="review" type="submit" form={formId} size="lg">
              Review bid
            </Button>
          </DialogFooter>
        </>
      );
      break;

    case 'terms':
      content = <BidTermsStep mismatch={step.mismatch} />;
      break;

    case 'verify':
      content = <FreshAuthForm onVerified={flow.verified} />;
      break;

    case 'quoting':
      content = (
        <>
          <DialogBody>
            <Waiting>Preparing the costs of your bid.</Waiting>
          </DialogBody>
          <DialogFooter>{cancel}</DialogFooter>
        </>
      );
      break;

    case 'review':
    case 'submitting': {
      const submitting = step.name === 'submitting';
      content = (
        <>
          <DialogBody>
            <BidQuoteReview quote={step.quote} city={lot.city} mileageKm={lot.mileage_km} />
          </DialogBody>
          <DialogFooter>
            {!submitting && cancel}
            <Button
              key="place"
              size="lg"
              loading={submitting}
              loadingLabel="Checking your bid"
              onClick={flow.confirm}
            >
              Place bid of {formatMoney(step.quote.amount)}
            </Button>
          </DialogFooter>
        </>
      );
      break;
    }

    case 'recovering':
      content = (
        <DialogBody>
          <Waiting>
            The answer to your bid of {formatMoney(step.quote.amount)} did not arrive. We are asking
            the auction whether it was placed. We will not send it again.
          </Waiting>
        </DialogBody>
      );
      break;

    case 'unresolved':
      content = (
        <>
          <DialogBody>
            <Notice tone="attention" title="We do not know yet whether your bid was placed">
              <p>
                Your bid of {formatMoney(step.quote.amount)} was sent, but the auction could not be
                reached to confirm it. Check your connection, then check again.
              </p>
              <p className="mt-2">
                We will not send it a second time, and no other bid can be made from this page until
                this one is settled.
              </p>
            </Notice>
          </DialogBody>
          <DialogFooter>
            {close}
            <Button key="check" size="lg" onClick={flow.checkAgain}>
              Check again
            </Button>
          </DialogFooter>
        </>
      );
      break;

    case 'not_received':
      content = (
        <>
          <DialogBody>
            <Notice tone="info" title="Your bid never reached the auction" className="mb-5">
              Nothing was placed and nothing is pending. If you still want to bid{' '}
              {formatMoney(step.quote.amount)}, you can send it now.
            </Notice>
            <BidQuoteReview quote={step.quote} city={lot.city} mileageKm={lot.mileage_km} />
          </DialogBody>
          <DialogFooter>
            {close}
            <Button key="place-again" size="lg" onClick={flow.confirm}>
              Place bid of {formatMoney(step.quote.amount)}
            </Button>
          </DialogFooter>
        </>
      );
      break;

    case 'accepted': {
      const { result } = step;
      content = (
        <>
          <DialogBody>
            <Notice
              tone="success"
              title={`Your bid of ${formatMoney(result.bid.amount)} was accepted`}
            >
              <p>You&apos;re leading.</p>
              {result.extended && (
                <p className="mt-2">
                  Your bid arrived close to the end, so the auction was extended. It now closes{' '}
                  {exactDateTime(result.state.ends_at)}.
                </p>
              )}
              {result.state.reserve_status === 'reserve_not_met' && (
                <p className="mt-2">
                  The reserve has not been met. The lot will not sell unless a bid reaches it.
                </p>
              )}
            </Notice>
            <p className="mt-4 text-small text-graphite">
              Bid {result.bid.seq}, accepted{' '}
              <DateTime
                value={result.bid.accepted_at}
                seconds={hasSeconds(result.bid.accepted_at)}
              />
              . If someone outbids you, this page says so straight away.
            </p>
          </DialogBody>
          <DialogFooter>
            <Button key="done" size="lg" onClick={flow.dismiss}>
              Done
            </Button>
          </DialogFooter>
        </>
      );
      break;
    }

    case 'refused':
      content = (
        <Refusal
          explanation={step.explanation}
          returnTo={returnTo}
          onClose={flow.dismiss}
          onEdit={flow.editAmount}
        />
      );
      break;
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) flow.dismiss();
      }}
    >
      <DialogContent
        id={contentId}
        title={title}
        description={description}
        aria-busy={!isDismissible(step) || step.name === 'quoting' || undefined}
        hideClose={!isDismissible(step)}
        onOpenAutoFocus={(event) => {
          event.preventDefault();
          // Focus is still where it was when the dialog was asked for.
          opener.current =
            document.activeElement instanceof HTMLElement ? document.activeElement : null;
          focusStep(contentId, step.name);
        }}
        onCloseAutoFocus={(event) => {
          event.preventDefault();
          returnFocus(opener.current);
          opener.current = null;
        }}
        // While the answer to a bid is on its way the dialog stays.
        onEscapeKeyDown={(event) => {
          if (!isDismissible(step)) event.preventDefault();
        }}
        // A click beside the dialog never closes it: a review is not lost to a stray
        // click, nor to the second half of a double click on the button that opened it.
        onInteractOutside={(event) => event.preventDefault()}
      >
        {content}
      </DialogContent>
    </Dialog>
  );
}
