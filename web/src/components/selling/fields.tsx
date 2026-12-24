'use client';

import type { ReactNode } from 'react';
import { Radio, RadioGroup, Switch } from '@/components/ui/choice';
import { Field, Fieldset } from '@/components/ui/field';
import { Input, Textarea } from '@/components/ui/input';
import { MoneyInput } from '@/components/ui/money-input';
import { Select, SelectItem } from '@/components/ui/select';
import { useField } from './draft-context';
import type { PatchSection } from './listing-draft';
import {
  enteredAmount,
  enteredIdentifier,
  enteredText,
  enteredWhole,
  type WholeNumberRule,
} from './listing-fields.logic';

/*
 * The controls of the listing form. Each is one property of one section: it shows what
 * the draft holds and hands every change to it, which saves by itself.
 */

interface CommonProps {
  section: PatchSection;
  name: string;
  label: string;
  hint?: ReactNode;
  optional?: boolean;
  className?: string;
}

export function TextField({
  section,
  name,
  maxLength,
  suggestions,
  placeholder,
  autoComplete = 'off',
  ...field
}: CommonProps & {
  maxLength: number;
  /** Offered while typing; anything else is accepted too. */
  suggestions?: readonly string[];
  placeholder?: string;
  autoComplete?: string;
}) {
  const { id, text, error, enter, ...focus } = useField(section, name);
  return (
    <Field id={id} error={error} {...field}>
      <Input
        value={text}
        maxLength={maxLength}
        placeholder={placeholder}
        autoComplete={autoComplete}
        list={suggestions ? `${id}-suggestions` : undefined}
        onChange={(event) => enter(event.target.value, enteredText(event.target.value))}
        {...focus}
      />
      {suggestions && (
        <datalist id={`${id}-suggestions`}>
          {suggestions.map((suggestion) => (
            <option key={suggestion} value={suggestion} />
          ))}
        </datalist>
      )}
    </Field>
  );
}

export function LongTextField({
  section,
  name,
  maxLength,
  rows = 4,
  ...field
}: CommonProps & { maxLength: number; rows?: number }) {
  const { id, text, error, enter, ...focus } = useField(section, name);
  return (
    <Field id={id} error={error} {...field}>
      <Textarea
        value={text}
        rows={rows}
        maxLength={maxLength}
        onChange={(event) => enter(event.target.value, enteredText(event.target.value))}
        {...focus}
      />
    </Field>
  );
}

export function WholeNumberField({
  section,
  name,
  rule,
  unit,
  placeholder,
  ...field
}: CommonProps & { rule: WholeNumberRule; unit?: string; placeholder?: string }) {
  const { id, text, error, enter, ...focus } = useField(section, name);
  return (
    <Field id={id} error={error} {...field}>
      <Input
        value={text}
        inputMode="numeric"
        autoComplete="off"
        maxLength={12}
        trailing={unit}
        placeholder={placeholder}
        className="tabular"
        onChange={(event) => enter(event.target.value, enteredWhole(event.target.value, rule))}
        {...focus}
      />
    </Field>
  );
}

/** A number that is stored encrypted and never shown again in full. */
export function IdentifierField({
  section,
  name,
  stored,
  minimum,
  maxLength,
  message,
  hint,
  ...field
}: CommonProps & {
  /** The masked number, when one is stored. */
  stored: string | null;
  minimum: number;
  maxLength: number;
  message: string;
}) {
  const { id, text, error, enter, ...focus } = useField(section, name);
  return (
    <Field
      id={id}
      error={error}
      hint={
        <>
          {hint}
          {stored && (
            <span className="mt-0.5 block text-ink">
              Stored as <span className="tabular">{stored}</span>. Fill this in only to replace it.
            </span>
          )}
        </>
      }
      {...field}
    >
      <Input
        value={text}
        maxLength={maxLength}
        autoComplete="off"
        autoCapitalize="characters"
        spellCheck={false}
        className="tabular"
        onChange={(event) =>
          enter(event.target.value, enteredIdentifier(event.target.value, { minimum, message }))
        }
        {...focus}
      />
    </Field>
  );
}

export function MoneyField({ section, name, ...field }: CommonProps) {
  const { id, text, error, enter, ...focus } = useField(section, name);
  return (
    <Field id={id} error={error} {...field}>
      <MoneyInput
        value={text}
        onValueChange={(amount) => enter(amount, enteredAmount(amount))}
        {...focus}
      />
    </Field>
  );
}

const NOT_KNOWN = 'not-known';

/** One of a list. `labels` has the stored values and their words. */
export function ChoiceField({
  section,
  name,
  labels,
  placeholder = 'Choose',
  canBeUnknown = false,
  ...field
}: CommonProps & {
  labels: Readonly<Record<string, string>>;
  placeholder?: string;
  /** Offer "Not known", which clears the value. */
  canBeUnknown?: boolean;
}) {
  const { id, text, error, enter } = useField(section, name);
  return (
    <Field id={id} error={error} {...field}>
      <Select
        value={text}
        valueLabel={labels[text]}
        placeholder={placeholder}
        onValueChange={(value) =>
          value === NOT_KNOWN ? enter('', { value: null }) : enter(value, { value })
        }
      >
        {canBeUnknown && <SelectItem value={NOT_KNOWN}>Not known</SelectItem>}
        {Object.entries(labels).map(([value, label]) => (
          <SelectItem key={value} value={value}>
            {label}
          </SelectItem>
        ))}
      </Select>
    </Field>
  );
}

export interface RadioOption {
  value: string;
  label: string;
  description?: ReactNode;
}

export function RadioField({
  section,
  name,
  label,
  hint,
  optional,
  options,
  className,
  onChosen,
}: CommonProps & {
  options: readonly RadioOption[];
  /** For a choice that another field depends on. */
  onChosen?: (value: string) => void;
}) {
  const { id, text, error, enter } = useField(section, name);
  return (
    <Fieldset legend={label} hint={hint} error={error} optional={optional} className={className}>
      <RadioGroup
        id={id}
        value={text}
        aria-label={label}
        onValueChange={(value) => {
          enter(value, { value });
          onChosen?.(value);
        }}
      >
        {options.map((option) => (
          <Radio key={option.value} value={option.value} description={option.description}>
            {option.label}
          </Radio>
        ))}
      </RadioGroup>
    </Fieldset>
  );
}

export function SwitchField({
  section,
  name,
  label,
  hint,
}: Pick<CommonProps, 'section' | 'name' | 'label' | 'hint'>) {
  const { id, input, enter } = useField(section, name);
  return (
    <Switch
      id={id}
      checked={input === true}
      description={hint}
      onCheckedChange={(checked) => enter(checked, { value: checked })}
    >
      {label}
    </Switch>
  );
}
