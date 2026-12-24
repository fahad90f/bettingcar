import { describe, expect, it } from 'vitest';
import { compareAccountTitle } from './payout-name.logic';

const profile = {
  legalName: 'Muhammad Kamran Yousaf',
  businessName: 'Indus Motor Traders (Pvt) Ltd',
};

describe('compareAccountTitle', () => {
  it.each([
    ['KAMRAN YOUSAF MUHAMMAD', 'legal_name'],
    ['Indus Motor Traders', 'business_name'],
    ['M/s Indus Motor Traders Private Limited', 'business_name'],
    ['Kamran Yousaf', 'different'],
    ['Sana Javed', 'different'],
  ])('%s is %s', (title, expected) => {
    expect(compareAccountTitle(title, profile)).toBe(expected);
  });

  it('claims nothing without a name to compare', () => {
    expect(compareAccountTitle('Anybody', { legalName: null, businessName: null })).toBe(
      'nothing_to_compare',
    );
  });
});
