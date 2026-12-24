import { describe, expect, it } from 'vitest';
import { completeness, listing } from '@/test/fixtures/listing';
import {
  amountInput,
  enteredAmount,
  enteredIdentifier,
  enteredText,
  enteredWhole,
  fieldProblem,
  enteredMoment,
  storedInput,
} from './listing-fields.logic';

const year = { min: 1900, max: 2100, message: 'Four digits.' };

describe('what was typed', () => {
  it('is trimmed, and nothing clears the value', () => {
    expect(enteredText('  City ')).toEqual({ value: 'City' });
    expect(enteredText('   ')).toEqual({ value: null });
  });

  it('is a whole number however it is grouped', () => {
    const kilometres = { min: 0, max: 2_000_000, message: 'Kilometres.' };
    expect(enteredWhole('38,400', kilometres)).toEqual({ value: 38_400 });
    expect(enteredWhole('38 400', kilometres)).toEqual({ value: 38_400 });
    expect(enteredWhole('0', kilometres)).toEqual({ value: 0 });
    expect(enteredWhole('', kilometres)).toEqual({ value: null });
    expect(enteredWhole('38.4', kilometres)).toEqual({ error: 'Kilometres.' });
    expect(enteredWhole('-5', kilometres)).toEqual({ error: 'Kilometres.' });
    expect(enteredWhole('20', year)).toEqual({ error: 'Four digits.' });
  });

  it('is an identifier once it is long enough', () => {
    const rule = { minimum: 7, message: 'Seven.' };
    expect(enteredIdentifier(' NLHFE1650N-0204531 ', rule)).toEqual({
      value: 'NLHFE1650N-0204531',
    });
    expect(enteredIdentifier('NLH-FE1', rule)).toEqual({ error: 'Seven.' });
    expect(enteredIdentifier('NLHFE_1650', rule)).toMatchObject({ error: /letters, digits/ });
    expect(enteredIdentifier('', rule)).toEqual({ value: null });
  });

  it('is an amount above zero', () => {
    expect(enteredAmount('8431000')).toEqual({ value: '8431000' });
    expect(enteredAmount('0')).toHaveProperty('error');
    expect(enteredAmount('')).toEqual({ value: null });
  });
});

describe('what is stored', () => {
  it('is shown the way it would be typed', () => {
    const stored = listing();
    expect(storedInput(stored, 'specification', 'mileage_km')).toBe('38,400');
    expect(storedInput(stored, 'specification', 'year')).toBe('2022');
    expect(storedInput(stored, 'specification', 'interior_color')).toBe('');
    expect(storedInput(stored, 'collection', 'viewing_available')).toBe(false);
    // Write-only numbers are not part of what the API returns.
    expect(storedInput(stored, 'identification', 'chassis_number')).toBe('');
    expect(amountInput({ amount: '8431000.00', currency: 'PKR' })).toBe('8431000');
    expect(amountInput({ amount: '8431000.50', currency: 'PKR' })).toBe('8431000.50');
  });
});

describe('fieldProblem', () => {
  const state = {
    errors: { 'specification.year': 'Four digits.' },
    completeness: completeness({ history: ['seller_description'], specification: ['make'] }),
  };

  it('repeats what was refused', () => {
    expect(fieldProblem(state, 'specification', 'year', '20')).toBe('Four digits.');
  });

  it('explains a text that cannot be published', () => {
    expect(fieldProblem(state, 'history', 'seller_description', 'Call 0300 1234567')).toMatch(
      /contact details cannot be published/i,
    );
  });

  it('does not call an empty field wrong', () => {
    expect(fieldProblem(state, 'specification', 'make', '')).toBeUndefined();
    expect(fieldProblem(state, 'history', 'seller_description', '')).toBeUndefined();
  });

  it('reads and writes the proposed start in the time of the market', () => {
    const stored = listing({
      reserve: { ...listing().reserve, proposed_start_at: '2026-12-27T06:00:00Z' },
    });
    expect(storedInput(stored, 'reserve', 'proposed_start_at')).toBe('2026-12-27T11:00');
    expect(enteredMoment('2026-12-27T11:00')).toEqual({ value: '2026-12-27T06:00:00.000Z' });
    expect(enteredMoment('')).toEqual({ value: null });
    expect(enteredMoment('2026-12')).toHaveProperty('error');
  });
});
