'use client';

import { useId, useState } from 'react';
import { z } from 'zod';
import { Button } from '@/components/ui/button';
import { Checkbox, Radio, RadioGroup, Switch } from '@/components/ui/choice';
import { Field, Fieldset } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { FormErrorSummary, type FormErrorItem } from '@/components/ui/form-error-summary';
import { Input, Textarea } from '@/components/ui/input';
import { MoneyInput } from '@/components/ui/money-input';
import { Notice } from '@/components/ui/notice';
import { Select, SelectItem } from '@/components/ui/select';
import { Text } from '@/components/ui/typography';
import { market } from '@/config/market';
import { compareAmounts } from '@/lib/amount';
import { formatMoney } from '@/lib/format';

export function MoneyInputDemo() {
  const [amount, setAmount] = useState('8475000');
  return (
    <div className="max-w-sm">
      <Field label="Your bid" hint="Whole amounts only. Grouping is added as you type.">
        <MoneyInput value={amount} onValueChange={setAmount} name="amount" />
      </Field>
      <Text size="small" tone="muted" className="mt-3">
        Value sent to the API: <span className="font-mono text-ink">{amount || '(empty)'}</span>
      </Text>
    </div>
  );
}

export function ChoiceDemo() {
  const [notify, setNotify] = useState(true);
  return (
    <div className="grid grid-cols-1 gap-gutter md:grid-cols-3">
      <Fieldset legend="Checkboxes">
        <Checkbox defaultChecked>Petrol</Checkbox>
        <Checkbox>Diesel</Checkbox>
        <Checkbox checked="indeterminate" onCheckedChange={() => undefined}>
          Hybrid (some selected)
        </Checkbox>
        <Checkbox disabled>Electric (none listed)</Checkbox>
      </Fieldset>
      <Fieldset legend="Radio group" hint="One choice from a short list.">
        <RadioGroup defaultValue="reserve" aria-label="Reserve">
          <Radio value="no_reserve" description="The car sells to the highest bidder.">
            No reserve
          </Radio>
          <Radio value="reserve" description="The car sells only at or above a confidential price.">
            Reserve
          </Radio>
          <Radio value="unsure" disabled>
            Decide later
          </Radio>
        </RadioGroup>
      </Fieldset>
      <Fieldset legend="Switches" hint="For settings that take effect immediately.">
        <Switch
          checked={notify}
          onCheckedChange={setNotify}
          description="By email, as soon as it happens."
        >
          Tell me when I am outbid
        </Switch>
        <Switch disabled>Text messages (not available)</Switch>
      </Fieldset>
    </div>
  );
}

const minimumBid = '8475000';

const enquirySchema = z.object({
  name: z.string().trim().min(1, 'Enter your name'),
  email: z.email('Enter an email address in the format name@example.com'),
  city: z.string().min(1, 'Choose the city where the car can be collected'),
  amount: z
    .string()
    .min(1, 'Enter an amount')
    .refine((value) => value === '' || compareAmounts(value, minimumBid) >= 0, {
      message: `Enter ${formatMoney({ amount: minimumBid, currency: market.currency })} or more`,
    }),
  message: z.string().trim().max(500, 'Keep the message under 500 characters'),
  terms: z.literal(true, 'Accept the auction rules to continue'),
});

type EnquiryField = keyof z.infer<typeof enquirySchema>;

/** A whole form, showing how validation errors reach the summary and the fields. */
export function ExampleForm() {
  const formId = useId();
  const fieldId = (name: EnquiryField) => `${formId}-${name}`;

  const [amount, setAmount] = useState('8000000');
  const [city, setCity] = useState('');
  const [terms, setTerms] = useState(false);
  const [errors, setErrors] = useState<Partial<Record<EnquiryField, string>>>({});
  const [submitted, setSubmitted] = useState(false);

  const handleSubmit = (data: FormData) => {
    const result = enquirySchema.safeParse({
      name: data.get('name'),
      email: data.get('email'),
      city,
      amount,
      message: data.get('message'),
      terms,
    });
    if (result.success) {
      setErrors({});
      setSubmitted(true);
      return;
    }
    const next: Partial<Record<EnquiryField, string>> = {};
    for (const issue of result.error.issues) {
      const field = issue.path[0] as EnquiryField;
      next[field] ??= issue.message;
    }
    setErrors(next);
    setSubmitted(false);
  };

  const summary: FormErrorItem[] = (Object.entries(errors) as [EnquiryField, string][]).map(
    ([field, message]) => ({ message, fieldId: fieldId(field) }),
  );

  return (
    <Form onSubmit={handleSubmit} className="flex max-w-xl flex-col gap-5">
      <FormErrorSummary errors={summary} />
      {submitted && (
        <Notice tone="success" title="Nothing was sent" live="polite">
          This form is an example. Its values passed validation.
        </Notice>
      )}
      <Field label="Full name" id={fieldId('name')} error={errors.name} required>
        <Input name="name" autoComplete="name" />
      </Field>
      <Field
        label="Email address"
        id={fieldId('email')}
        hint="We only use it to reply to this enquiry."
        error={errors.email}
        required
      >
        <Input
          name="email"
          type="email"
          autoComplete="email"
          inputMode="email"
          defaultValue="ayesha@"
        />
      </Field>
      <Field label="Collection city" id={fieldId('city')} error={errors.city} required>
        <Select value={city} onValueChange={setCity} placeholder="Choose a city" name="city">
          {market.cities.map((name) => (
            <SelectItem key={name} value={name}>
              {name}
            </SelectItem>
          ))}
        </Select>
      </Field>
      <Field label="Your bid" id={fieldId('amount')} error={errors.amount} required>
        <MoneyInput value={amount} onValueChange={setAmount} name="amount" />
      </Field>
      <Field label="Message" id={fieldId('message')} error={errors.message} optional>
        <Textarea name="message" />
      </Field>
      <Fieldset legend="Auction rules" error={errors.terms}>
        <Checkbox
          id={fieldId('terms')}
          checked={terms}
          onCheckedChange={(value) => setTerms(value === true)}
        >
          I have read and accept the auction rules
        </Checkbox>
      </Fieldset>
      <div>
        <Button type="submit" size="lg">
          Check this form
        </Button>
      </div>
    </Form>
  );
}
