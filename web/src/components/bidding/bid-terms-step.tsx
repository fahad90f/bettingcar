'use client';

import { useId, useState } from 'react';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/choice';
import { DialogBody, DialogFooter } from '@/components/ui/dialog';
import { Fieldset } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { TextLink } from '@/components/ui/link';
import { Money } from '@/components/ui/money';
import { Notice } from '@/components/ui/notice';
import { formatLot } from '@/lib/format';
import { legalPath } from '@/lib/routes';
import { useBidding } from './bidding-provider';

/**
 * Shown when the server will not issue a quote until the caller has accepted the
 * buyer terms the auction was published with. The acceptance is an explicit act: a
 * box to tick and a button to press. It is recorded by the server with the quote.
 */
export function BidTermsStep({ mismatch }: { mismatch: boolean }) {
  const { lot, auction, buyerTerms: terms, flow } = useBidding();
  const formId = useId();
  const [accepted, setAccepted] = useState(false);
  const [showError, setShowError] = useState(false);

  const submit = () => {
    if (!accepted) {
      setShowError(true);
      return;
    }
    flow.acceptTerms(terms.version);
  };

  return (
    <>
      <DialogBody>
        <Form id={formId} onSubmit={submit} className="flex flex-col gap-4">
          <p className="text-body text-ink">
            {formatLot(lot.lot_number)}, {lot.title}. Your bid of{' '}
            <Money
              value={{ amount: flow.state.amount, currency: auction.currency }}
              className="font-semibold"
            />{' '}
            has not been placed.
          </p>
          {mismatch && (
            <Notice tone="attention" title="The terms were not accepted">
              This auction was published with a different version of the terms than the one sent.
              Reload the page to read the version that applies, then try again.
            </Notice>
          )}
          <div className="text-body text-ink">
            <p>Every bid on this lot is bound by the buyer terms it was published with.</p>
            <p className="mt-2">
              <TextLink href={legalPath(terms.kind, terms.version)} external>
                Read the {terms.title}, version {terms.version}
              </TextLink>
            </p>
            {terms.needs_legal_review && (
              <p className="mt-2 text-small text-graphite">
                This text is a draft that has not been approved by counsel.
              </p>
            )}
          </div>
          <Fieldset
            legend="Your acceptance"
            error={showError && !accepted ? 'Tick the box to accept the terms' : undefined}
          >
            <Checkbox
              checked={accepted}
              onCheckedChange={(checked) => setAccepted(checked === true)}
              aria-invalid={showError && !accepted ? true : undefined}
            >
              I have read and accept the {terms.title}, version {terms.version}.
            </Checkbox>
          </Fieldset>
        </Form>
      </DialogBody>
      <DialogFooter>
        <Button variant="secondary" size="lg" onClick={flow.dismiss}>
          Cancel
        </Button>
        <Button type="submit" form={formId} size="lg">
          Accept and continue
        </Button>
      </DialogFooter>
    </>
  );
}
