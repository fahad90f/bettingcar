'use client';

import { useRef } from 'react';
import { SellerProceeds } from '@/components/settlement/seller-proceeds';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { TextLink } from '@/components/ui/link';
import { Notice } from '@/components/ui/notice';
import { SkeletonText } from '@/components/ui/skeleton';
import { Heading, Text } from '@/components/ui/typography';
import { market } from '@/config/market';
import { routes } from '@/lib/routes';
import { useDraft, useField } from '../draft-context';
import { MoneyField, RadioField, WholeNumberField } from '../fields';
import { enteredMoment } from '../listing-fields.logic';
import { useProceeds } from '../use-proceeds';

function StartField() {
  const { id, text, error, enter, focus } = useField('reserve', 'proposed_start_at');
  return (
    <Field
      id={id}
      label="Preferred start"
      hint={`Date and time in ${market.country} (${market.time_zone_label}).`}
      error={error}
      optional
    >
      <Input
        type="datetime-local"
        value={text}
        className="tabular"
        onChange={(event) => enter(event.target.value, enteredMoment(event.target.value))}
        {...focus}
      />
    </Field>
  );
}

function Estimate() {
  const { state } = useDraft();
  const { text } = useField('reserve', 'estimate_sale_price');
  const { priced, proceeds, failure } = useProceeds(state.listing.id, text);
  return (
    <section aria-labelledby="estimate-title" className="border-t border-mineral pt-6">
      <Heading level={2} size="title-3" id="estimate-title">
        What you would receive
      </Heading>
      <Text tone="muted" className="mt-1">
        Enter a sale price to see it with every deduction. It is an illustration: not a valuation,
        and no promise that the car will sell.{' '}
        <TextLink href={routes.helpFees}>About fees</TextLink>
      </Text>
      <MoneyField
        section="reserve"
        name="estimate_sale_price"
        label="Sale price to calculate with"
        optional
        className="mt-5 max-w-xs"
      />
      <div className="mt-5" aria-live="polite">
        {failure && <Notice tone="attention">{failure}</Notice>}
        {priced &&
          !failure &&
          (proceeds ? <SellerProceeds proceeds={proceeds} /> : <SkeletonText lines={4} />)}
      </div>
    </section>
  );
}

export function ReserveStep() {
  const choice = useField('reserve', 'reserve_choice').text;
  const reserve = useField('reserve', 'reserve');
  const leftOut = useRef('');
  return (
    <div className="flex flex-col gap-8">
      <RadioField
        section="reserve"
        name="reserve_choice"
        label="Do you want a reserve?"
        options={[
          {
            value: 'reserve',
            label: 'Yes, there is a lowest price',
            description:
              'If the highest bid stays below it, the car is not sold. Bidders see only whether it has been met.',
          },
          {
            value: 'no_reserve',
            label: 'No reserve',
            description: 'The car is sold to the highest bidder, whatever the bid is.',
          },
        ]}
        onChosen={(chosen) => {
          // Without a reserve no amount is stored; it is back when the person changes their mind.
          if (chosen === 'no_reserve') {
            leftOut.current = reserve.text;
            reserve.enter('', { value: null });
          } else if (leftOut.current && !reserve.text) {
            reserve.enter(leftOut.current, { value: leftOut.current });
          }
        }}
      />
      {choice === 'reserve' && (
        <MoneyField
          section="reserve"
          name="reserve"
          label="Reserve"
          hint="Confidential. Only you and the staff who manage auctions can see the amount."
          className="max-w-xs"
        />
      )}
      <MoneyField
        section="reserve"
        name="proposed_opening_bid"
        label="Opening bid you suggest"
        hint="Published as the first bid that is accepted. A low one brings more bidders."
        optional
        className="max-w-xs"
      />
      <div className="grid grid-cols-1 gap-x-gutter gap-y-6 sm:grid-cols-2">
        <StartField />
        <WholeNumberField
          section="reserve"
          name="proposed_duration_days"
          label="Length of the auction"
          hint="Between 1 and 30 days."
          optional
          unit="days"
          rule={{ min: 1, max: 30, message: 'Enter a number of days between 1 and 30.' }}
        />
      </div>
      <Text tone="muted">
        Staff set the final opening bid and dates when they approve the listing, and tell you before
        bidding opens.
      </Text>
      <Estimate />
    </div>
  );
}
