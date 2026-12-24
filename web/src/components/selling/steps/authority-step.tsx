'use client';

import { TextLink } from '@/components/ui/link';
import { Text } from '@/components/ui/typography';
import { sellingListingStepPath } from '@/lib/routes';
import { useDraft } from '../draft-context';
import { LongTextField, RadioField, WholeNumberField } from '../fields';

export function AuthorityStep() {
  const { state } = useDraft();
  return (
    <div className="flex flex-col gap-8">
      <RadioField
        section="authority"
        name="authority_to_sell"
        label="In what capacity are you selling?"
        options={[
          {
            value: 'registered_owner',
            label: 'I am the registered owner',
            description: 'The registration book or smart card is in your name.',
          },
          {
            value: 'authorised_agent',
            label: 'I sell on behalf of the owner',
            description: 'You also need the owner’s written authority.',
          },
          {
            value: 'dealer_stock',
            label: 'The car is dealer stock',
            description: 'It belongs to your business.',
          },
        ]}
      />
      <WholeNumberField
        section="authority"
        name="owners_count"
        label="Number of owners so far"
        hint="Including the current one. Leave it empty if you do not know: it is published as unknown."
        optional
        rule={{ min: 1, max: 50, message: 'Enter a number between 1 and 50.' }}
        className="max-w-60"
      />
      <LongTextField
        section="authority"
        name="ownership_notes"
        label="About the ownership"
        hint="Published on the lot page: “Bought new by the seller in 2022.” No names or contact details."
        optional
        maxLength={1000}
        rows={3}
      />
      <Text tone="muted">
        The document that shows this belongs under{' '}
        <TextLink href={sellingListingStepPath(state.listing.id, 'documents')}>
          Private documents
        </TextLink>
        .
      </Text>
    </div>
  );
}
