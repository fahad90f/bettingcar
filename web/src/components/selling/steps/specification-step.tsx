'use client';

import {
  assemblyLabels,
  bodyTypeLabels,
  drivetrainLabels,
  fuelTypeLabels,
  transmissionLabels,
} from '@/components/lot/labels';
import { market } from '@/config/market';
import { ChoiceField, TextField, WholeNumberField } from '../fields';

export function SpecificationStep() {
  return (
    <div className="grid grid-cols-1 gap-x-gutter gap-y-6 sm:grid-cols-2">
      <TextField section="specification" name="make" label="Make" maxLength={40} />
      <TextField section="specification" name="model" label="Model" maxLength={60} />
      <TextField
        section="specification"
        name="trim"
        label="Trim or variant"
        maxLength={80}
        optional
      />
      <WholeNumberField
        section="specification"
        name="year"
        label="Model year"
        rule={{ min: 1900, max: 2100, message: 'Enter the year with four digits.' }}
      />
      <WholeNumberField
        section="specification"
        name="mileage_km"
        label="Odometer reading"
        hint="As shown today."
        unit={market.distance_unit}
        rule={{ min: 0, max: 2_000_000, message: 'Enter the kilometres shown on the odometer.' }}
      />
      <ChoiceField
        section="specification"
        name="body_type"
        label="Body type"
        hint="The closest match."
        labels={bodyTypeLabels}
      />
      <ChoiceField section="specification" name="fuel_type" label="Fuel" labels={fuelTypeLabels} />
      <ChoiceField
        section="specification"
        name="transmission"
        label="Transmission"
        labels={transmissionLabels}
      />
      <ChoiceField
        section="specification"
        name="drivetrain"
        label="Drivetrain"
        labels={drivetrainLabels}
        optional
        canBeUnknown
      />
      <WholeNumberField
        section="specification"
        name="engine_cc"
        label="Engine size"
        unit="cc"
        optional
        rule={{
          min: 0,
          max: 20_000,
          message: 'Enter the size in cubic centimetres, such as 1498.',
        }}
      />
      <TextField
        section="specification"
        name="exterior_color"
        label="Exterior colour"
        maxLength={60}
      />
      <TextField
        section="specification"
        name="interior_color"
        label="Interior colour"
        maxLength={60}
        optional
      />
      <WholeNumberField
        section="specification"
        name="seats"
        label="Seats"
        optional
        rule={{ min: 1, max: 20, message: 'Enter a number between 1 and 20.' }}
      />
      <ChoiceField
        section="specification"
        name="assembly"
        label="Assembly"
        labels={assemblyLabels}
        optional
        canBeUnknown
      />
    </div>
  );
}
