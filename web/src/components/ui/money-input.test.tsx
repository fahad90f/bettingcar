import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { Field } from './field';
import { MoneyInput } from './money-input';
import {
  caretAfterFormat,
  formatMoneyInput,
  parseMoneyInput,
  type MoneyInputFormat,
} from './money-input.logic';

const whole: MoneyInputFormat = {
  fractionDigits: 0,
  maxIntegerDigits: 15,
  groupSeparator: ',',
  decimalSeparator: '.',
};
const decimal: MoneyInputFormat = { ...whole, fractionDigits: 2 };
const german: MoneyInputFormat = { ...decimal, groupSeparator: '.', decimalSeparator: ',' };

describe('parseMoneyInput', () => {
  it('groups digits and keeps a canonical value', () => {
    expect(parseMoneyInput('8475000', whole)).toEqual({ value: '8475000', display: '8,475,000' });
    expect(parseMoneyInput('847', whole)).toEqual({ value: '847', display: '847' });
    expect(parseMoneyInput('1000', whole)).toEqual({ value: '1000', display: '1,000' });
  });

  it('discards everything that is not a digit', () => {
    expect(parseMoneyInput('PKR 8,475,000', whole).value).toBe('8475000');
    expect(parseMoneyInput('8 475 000 rupees', whole).value).toBe('8475000');
    expect(parseMoneyInput('-500', whole).value).toBe('500');
    expect(parseMoneyInput('abc', whole)).toEqual({ value: '', display: '' });
  });

  it('never turns pasted decimals into a larger whole amount', () => {
    expect(parseMoneyInput('8475000.00', whole)).toEqual({
      value: '8475000',
      display: '8,475,000',
    });
    expect(parseMoneyInput('8,475,000.50', whole).value).toBe('8475000');
  });

  it('strips leading zeros but keeps a single zero', () => {
    expect(parseMoneyInput('0008475', whole).value).toBe('8475');
    expect(parseMoneyInput('0', whole)).toEqual({ value: '0', display: '0' });
    expect(parseMoneyInput('000', whole).value).toBe('0');
  });

  it('limits the integer part to what the API accepts', () => {
    const state = parseMoneyInput('1234567890123456789', whole);
    expect(state.value).toBe('123456789012345');
    expect(state.display).toBe('123,456,789,012,345');
  });

  it('is exact where a floating-point number would not be', () => {
    expect(parseMoneyInput('900719925474099.31', decimal).value).toBe('900719925474099.31');
  });

  it('allows a fraction when the format has decimal places', () => {
    expect(parseMoneyInput('84750.5', decimal)).toEqual({ value: '84750.5', display: '84,750.5' });
    expect(parseMoneyInput('84750.509', decimal).value).toBe('84750.50');
    expect(parseMoneyInput('1.2.3', decimal).value).toBe('1.23');
  });

  it('shows a trailing separator while the fraction is being typed', () => {
    expect(parseMoneyInput('12.', decimal)).toEqual({ value: '12', display: '12.' });
    expect(parseMoneyInput('.5', decimal)).toEqual({ value: '0.5', display: '0.5' });
    expect(parseMoneyInput('.', decimal)).toEqual({ value: '0', display: '0.' });
  });

  it('follows the separators of the locale', () => {
    expect(parseMoneyInput('8475000,5', german)).toEqual({
      value: '8475000.5',
      display: '8.475.000,5',
    });
    // A full stop is the grouping mark here, so it cannot start the fraction.
    expect(parseMoneyInput('8.475.000', german).value).toBe('8475000');
  });
});

describe('formatMoneyInput', () => {
  it('formats a canonical value for display', () => {
    expect(formatMoneyInput('8475000', whole)).toBe('8,475,000');
    expect(formatMoneyInput('8475000.50', decimal)).toBe('8,475,000.50');
    expect(formatMoneyInput('8475000.5', german)).toBe('8.475.000,5');
    expect(formatMoneyInput('', whole)).toBe('');
  });
});

describe('caretAfterFormat', () => {
  it('keeps the caret after the same digits when separators appear', () => {
    // Typing the fourth digit: "1000|" becomes "1,000|".
    expect(caretAfterFormat('1000', '1,000', whole)).toBe(5);
    // Typing in the middle: "84|75" stays between 4 and 7 in "8,4|75".
    expect(caretAfterFormat('84', '8,475', whole)).toBe(3);
  });

  it('stays at the start when nothing significant precedes it', () => {
    expect(caretAfterFormat('', '8,475', whole)).toBe(0);
    expect(caretAfterFormat(',', '8,475', whole)).toBe(0);
  });

  it('counts the decimal separator', () => {
    expect(caretAfterFormat('1234.5', '1,234.56', decimal)).toBe(7);
  });

  it('clamps to the end when leading zeros were removed', () => {
    expect(caretAfterFormat('05', '5', whole)).toBe(1);
  });
});

function Harness({
  onValueChange,
  initial = '',
}: {
  onValueChange?: (value: string) => void;
  initial?: string;
}) {
  const [value, setValue] = useState(initial);
  return (
    <Field label="Your bid">
      <MoneyInput
        value={value}
        name="amount"
        onValueChange={(next) => {
          setValue(next);
          onValueChange?.(next);
        }}
      />
    </Field>
  );
}

describe('MoneyInput', () => {
  it('groups digits as the user types and reports an exact string', async () => {
    const onValueChange = vi.fn();
    render(<Harness onValueChange={onValueChange} />);
    const input = screen.getByRole('textbox', { name: 'Your bid' });

    await userEvent.type(input, '8475000');

    expect(input).toHaveValue('8,475,000');
    expect(onValueChange).toHaveBeenLastCalledWith('8475000');
    expect(onValueChange.mock.calls.every(([value]) => typeof value === 'string')).toBe(true);
  });

  it('is a text input with a numeric keypad, not a number input', () => {
    render(<Harness />);
    const input = screen.getByRole('textbox', { name: 'Your bid' });
    expect(input).toHaveAttribute('type', 'text');
    expect(input).toHaveAttribute('inputmode', 'numeric');
  });

  it('shows the market currency inside the box', () => {
    render(<Harness />);
    expect(screen.getByText('PKR')).toBeInTheDocument();
  });

  it('submits the canonical value through a hidden input', async () => {
    const { container } = render(<Harness />);
    await userEvent.type(screen.getByRole('textbox'), '25000');
    expect(container.querySelector('input[type="hidden"][name="amount"]')).toHaveValue('25000');
  });

  it('ignores letters and pasted formatting', async () => {
    render(<Harness />);
    const input = screen.getByRole('textbox');
    await userEvent.click(input);
    await userEvent.paste('PKR 8,475,000.00');
    expect(input).toHaveValue('8,475,000');
  });

  it('keeps the caret in place when a separator is inserted before it', async () => {
    render(<Harness initial="847500" />);
    const input = screen.getByRole<HTMLInputElement>('textbox');
    expect(input).toHaveValue('847,500');

    // Place the caret after "84" and type a digit: 84|7,500 -> 8,49|7,500
    input.focus();
    input.setSelectionRange(2, 2);
    await userEvent.keyboard('9');

    expect(input).toHaveValue('8,497,500');
    expect(input.selectionStart).toBe(4);
  });

  it('follows a value changed from outside', async () => {
    function Shortcut() {
      const [value, setValue] = useState('8000000');
      return (
        <>
          <MoneyInput aria-label="Bid" value={value} onValueChange={setValue} />
          <button type="button" onClick={() => setValue('8475000')}>
            Use minimum
          </button>
        </>
      );
    }
    render(<Shortcut />);
    await userEvent.click(screen.getByRole('button', { name: 'Use minimum' }));
    expect(screen.getByRole('textbox', { name: 'Bid' })).toHaveValue('8,475,000');
  });

  it('becomes empty when cleared', async () => {
    const onValueChange = vi.fn();
    render(<Harness initial="500" onValueChange={onValueChange} />);
    await userEvent.clear(screen.getByRole('textbox'));
    expect(onValueChange).toHaveBeenLastCalledWith('');
  });
});
