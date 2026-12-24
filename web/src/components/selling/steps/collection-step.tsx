'use client';

import { market } from '@/config/market';
import { useField } from '../draft-context';
import { LongTextField, SwitchField, TextField } from '../fields';

export function CollectionStep() {
  const viewing = useField('collection', 'viewing_available').input === true;
  return (
    <div className="flex flex-col gap-8">
      <TextField
        section="collection"
        name="pickup_city"
        label="City"
        hint="Published on the lot page."
        maxLength={80}
        suggestions={market.cities}
        className="max-w-sm"
      />
      <LongTextField
        section="collection"
        name="pickup_address"
        label="Pickup address"
        hint="Private. Staff see it, and the buyer gets it once the payment is confirmed."
        maxLength={300}
        rows={3}
      />
      <SwitchField
        section="collection"
        name="viewing_available"
        label="The car can be viewed before the auction ends"
        hint="Approved bidders can then ask you for a time. You decide on each request."
      />
      {viewing && (
        <LongTextField
          section="collection"
          name="viewing_notes"
          label="When viewings are possible"
          hint="Published: “Weekdays after five, and Saturday mornings.” No address and no telephone number."
          optional
          maxLength={500}
          rows={3}
        />
      )}
    </div>
  );
}
