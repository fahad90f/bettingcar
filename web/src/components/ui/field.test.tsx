import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { Field, Fieldset } from './field';
import { Input, Textarea } from './input';

describe('Field', () => {
  it('connects the label to the control', () => {
    render(
      <Field label="Email address">
        <Input type="email" />
      </Field>,
    );
    const input = screen.getByLabelText('Email address');
    expect(input.tagName).toBe('INPUT');
    expect(input).not.toHaveAttribute('aria-invalid');
    expect(input).not.toHaveAttribute('aria-describedby');
  });

  it('describes the control with its hint', () => {
    render(
      <Field label="Mileage" hint="As shown on the odometer.">
        <Input />
      </Field>,
    );
    const input = screen.getByLabelText('Mileage');
    expect(input).toHaveAccessibleDescription('As shown on the odometer.');
  });

  it('marks the control invalid and describes it with the error first', () => {
    render(
      <Field label="Mileage" hint="As shown on the odometer." error="Enter the mileage">
        <Input />
      </Field>,
    );
    const input = screen.getByLabelText('Mileage');
    expect(input).toHaveAttribute('aria-invalid', 'true');
    expect(input).toHaveAccessibleDescription('Error: Enter the mileage As shown on the odometer.');

    const [errorId, hintId] = (input.getAttribute('aria-describedby') ?? '').split(' ');
    expect(document.getElementById(errorId ?? '')).toHaveTextContent('Enter the mileage');
    expect(document.getElementById(hintId ?? '')).toHaveTextContent('As shown on the odometer.');
  });

  it('passes required and disabled to the control', () => {
    render(
      <Field label="Name" required disabled>
        <Input />
      </Field>,
    );
    const input = screen.getByLabelText('Name');
    expect(input).toHaveAttribute('aria-required', 'true');
    expect(input).toBeDisabled();
  });

  it('labels optional fields in words', () => {
    render(
      <Field label="Message" optional>
        <Textarea />
      </Field>,
    );
    expect(screen.getByLabelText('Message (optional)').tagName).toBe('TEXTAREA');
  });

  it('uses the given id and keeps a description passed to the control', () => {
    render(
      <>
        <p id="extra">Extra help</p>
        <Field label="Amount" id="amount" error="Too low">
          <Input aria-describedby="extra" />
        </Field>
      </>,
    );
    const input = screen.getByLabelText('Amount');
    expect(input).toHaveAttribute('id', 'amount');
    expect(input.getAttribute('aria-describedby')).toBe('extra amount-error');
  });

  it('wires a control that has fixed text inside it', () => {
    render(
      <Field label="Mileage" error="Enter the mileage">
        <Input trailing="km" />
      </Field>,
    );
    expect(screen.getByLabelText('Mileage')).toHaveAttribute('aria-invalid', 'true');
  });

  it('leaves a control outside any field untouched', () => {
    render(<Input aria-label="Search" />);
    const input = screen.getByRole('textbox', { name: 'Search' });
    expect(input).not.toHaveAttribute('id');
    expect(input).not.toHaveAttribute('aria-describedby');
  });
});

describe('Fieldset', () => {
  it('groups controls under a legend with a shared hint and error', () => {
    render(
      <Fieldset legend="Reserve" hint="Choose one." error="Choose whether to set a reserve">
        <input type="radio" name="reserve" aria-label="No reserve" />
      </Fieldset>,
    );
    const group = screen.getByRole('group', { name: 'Reserve' });
    expect(group).toHaveAttribute('aria-invalid', 'true');
    expect(group).toHaveAccessibleDescription('Error: Choose whether to set a reserve Choose one.');
  });
});
