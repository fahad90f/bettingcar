'use client';

import { market } from '@/config/market';
import { useDraft, useField } from '../draft-context';
import { ChoiceField, IdentifierField, RadioField, WholeNumberField } from '../fields';

const regions = Object.fromEntries(
  market.registration_regions
    .filter((region) => region !== 'Unregistered')
    .map((region) => [region, region]),
);

export function IdentificationStep() {
  const { state } = useDraft();
  const { text: status } = useField('identification', 'registration_status');
  const stored = state.listing.identification;
  return (
    <div className="flex flex-col gap-8">
      <IdentifierField
        section="identification"
        name="chassis_number"
        label="Chassis number"
        hint="Stamped on the body and printed in the registration book. Buyers see its last six characters."
        stored={stored.chassis_number_masked}
        minimum={7}
        maxLength={32}
        message="A chassis number has at least seven letters and digits. Enter it as it is stamped."
        className="max-w-lg"
      />
      <RadioField
        section="identification"
        name="registration_status"
        label="Is the car registered?"
        options={[
          { value: 'registered', label: 'Yes, it is registered' },
          { value: 'applied_for', label: 'Registration has been applied for' },
          { value: 'unregistered', label: 'No' },
        ]}
      />
      {status !== 'unregistered' && status !== '' && (
        <>
          <IdentifierField
            section="identification"
            name="registration_number"
            label="Registration number"
            hint="For our records and the check with the excise authority. No part of it is published."
            optional={status !== 'registered'}
            stored={stored.registration_number_masked}
            minimum={2}
            maxLength={20}
            message="Enter the number as it is on the plate."
            className="max-w-lg"
          />
          <ChoiceField
            section="identification"
            name="registration_region"
            label="Registered in"
            labels={regions}
            placeholder="Choose a region"
            optional
            canBeUnknown
            className="max-w-lg"
          />
          <WholeNumberField
            section="identification"
            name="registration_year"
            label="Year of registration"
            optional
            rule={{ min: 1900, max: 2100, message: 'Enter the year with four digits.' }}
            className="max-w-60"
          />
        </>
      )}
    </div>
  );
}
