'use client';

import { useLayoutEffect, useMemo, useRef, useState, type ChangeEvent, type Ref } from 'react';
import { market } from '@/config/market';
import { numberSeparators } from '@/lib/format';
import { mergeRefs } from '@/lib/merge-refs';
import { Input, type InputProps } from './input';
import {
  caretAfterFormat,
  formatMoneyInput,
  parseMoneyInput,
  type MoneyInputFormat,
} from './money-input.logic';

export interface MoneyInputProps extends Omit<
  InputProps,
  'value' | 'defaultValue' | 'onChange' | 'type' | 'inputMode' | 'leading'
> {
  /** Canonical decimal string ("8475000" or "8475000.50"); "" when empty. */
  value: string;
  /** Receives the canonical decimal string, ready to send to the API. */
  onValueChange: (value: string) => void;
  /** ISO 4217 code shown inside the input. Defaults to the market currency. */
  currency?: string;
  /** Digits allowed after the decimal separator. Defaults to 0: whole units. */
  fractionDigits?: number;
  /** When set, a hidden input with this name submits the canonical value with the form. */
  name?: string;
  ref?: Ref<HTMLInputElement>;
}

/**
 * A text input for an amount of money. It groups digits as the user types
 * ("8,475,000") while the value it reports stays an exact decimal string. No
 * floating-point number is ever created from what the user enters.
 */
export function MoneyInput({
  value,
  onValueChange,
  currency = market.currency,
  fractionDigits = 0,
  name,
  ref,
  ...props
}: MoneyInputProps) {
  const format = useMemo<MoneyInputFormat>(
    () => ({ fractionDigits, maxIntegerDigits: 15, ...numberSeparators() }),
    [fractionDigits],
  );

  const [display, setDisplay] = useState(() => formatMoneyInput(value, format));
  const [syncedValue, setSyncedValue] = useState(value);
  // Follow a value changed from outside (a "minimum bid" shortcut, a form reset)
  // without discarding a half-typed "12." that already represents the same value.
  if (value !== syncedValue) {
    setSyncedValue(value);
    if (parseMoneyInput(display, format).value !== value) {
      setDisplay(formatMoneyInput(value, format));
    }
  }

  const inputRef = useRef<HTMLInputElement>(null);
  const pendingCaret = useRef<number | null>(null);

  useLayoutEffect(() => {
    if (pendingCaret.current !== null && inputRef.current) {
      inputRef.current.setSelectionRange(pendingCaret.current, pendingCaret.current);
      pendingCaret.current = null;
    }
  });

  const handleChange = (event: ChangeEvent<HTMLInputElement>) => {
    const raw = event.target.value;
    const next = parseMoneyInput(raw, format);
    const caret = event.target.selectionStart ?? raw.length;
    pendingCaret.current = caretAfterFormat(raw.slice(0, caret), next.display, format);
    setDisplay(next.display);
    setSyncedValue(next.value);
    if (next.value !== value) onValueChange(next.value);
  };

  return (
    <>
      <Input
        {...props}
        ref={mergeRefs(inputRef, ref)}
        type="text"
        inputMode={fractionDigits > 0 ? 'decimal' : 'numeric'}
        autoComplete="off"
        leading={currency}
        value={display}
        onChange={handleChange}
        className="tabular"
      />
      {name && <input type="hidden" name={name} value={value} />}
    </>
  );
}
