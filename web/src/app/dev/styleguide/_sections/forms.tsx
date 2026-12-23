import { Search } from 'lucide-react';
import { Field } from '@/components/ui/field';
import { Icon } from '@/components/ui/icon';
import { Input, Textarea } from '@/components/ui/input';
import { Select, SelectGroup, SelectItem } from '@/components/ui/select';
import { market } from '@/config/market';
import { ChoiceDemo, ExampleForm, MoneyInputDemo } from './form-demos';
import { Chapter, Specimen } from './frame';

export function FormsChapter() {
  return (
    <Chapter
      id="forms"
      title="Forms"
      lead="Labels are always visible. Hints sit above the control so a keyboard never hides them. Errors say what to do, in words, next to the field and again in a summary that takes focus."
    >
      <Specimen
        title="Text inputs"
        className="grid grid-cols-1 gap-gutter md:grid-cols-2 xl:grid-cols-3"
      >
        <Field label="Default">
          <Input placeholder="For example, Civic" />
        </Field>
        <Field label="With a hint" hint="As shown on the registration book.">
          <Input defaultValue="LEA-22-4410" />
        </Field>
        <Field label="With an error" error="Enter the mileage shown on the odometer">
          <Input defaultValue="about 40k" />
        </Field>
        <Field label="Disabled" disabled>
          <Input defaultValue="Frozen at publication" />
        </Field>
        <Field label="Optional field" optional>
          <Input />
        </Field>
        <Field label="Search" hint="An icon or fixed text can sit inside the box.">
          <Input
            type="search"
            placeholder="Make or model"
            leading={<Icon icon={Search} size="sm" />}
          />
        </Field>
        <Field label="Mileage">
          <Input
            inputMode="numeric"
            defaultValue="38,400"
            trailing={market.distance_unit}
            className="tabular"
          />
        </Field>
        <Field label="Text area" hint="Resizes vertically.">
          <Textarea defaultValue="One owner from new. Serviced at the dealer every 5,000 km." />
        </Field>
      </Specimen>

      <Specimen
        title="Select"
        className="grid grid-cols-1 gap-gutter md:grid-cols-2 xl:grid-cols-3"
      >
        <Field label="City">
          <Select placeholder="Any city">
            {market.cities.map((city) => (
              <SelectItem key={city} value={city}>
                {city}
              </SelectItem>
            ))}
          </Select>
        </Field>
        <Field label="Grouped options">
          <Select defaultValue="cvt">
            <SelectGroup label="Automatic">
              <SelectItem value="automatic">Automatic</SelectItem>
              <SelectItem value="cvt">CVT</SelectItem>
              <SelectItem value="dual_clutch">Dual clutch</SelectItem>
            </SelectGroup>
            <SelectGroup label="Manual">
              <SelectItem value="manual">Manual</SelectItem>
            </SelectGroup>
          </Select>
        </Field>
        <Field label="With an error" error="Choose a registration region">
          <Select placeholder="Choose a region">
            {market.registration_regions.map((region) => (
              <SelectItem key={region} value={region}>
                {region}
              </SelectItem>
            ))}
          </Select>
        </Field>
      </Specimen>

      <Specimen title="Choices">
        <ChoiceDemo />
      </Specimen>

      <Specimen
        title="Money input"
        note="A text input: no spinner, no rounding, no floating point."
      >
        <MoneyInputDemo />
      </Specimen>

      <Specimen
        title="A form with errors"
        note="Press the button. Focus moves to the summary; each entry links to its field."
      >
        <ExampleForm />
      </Specimen>
    </Chapter>
  );
}
