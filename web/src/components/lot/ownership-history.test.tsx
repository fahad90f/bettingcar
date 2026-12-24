import { render, screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { lot024 } from '@/test/fixtures/lot-024';
import { lotVariants } from '@/test/fixtures/lot-variants';
import { OwnershipHistory } from './ownership-history';

function value(label: string): HTMLElement {
  return screen.getByText(label, { selector: 'dt' }).nextElementSibling as HTMLElement;
}

describe('OwnershipHistory', () => {
  it('prints who is selling, how many owners and what the seller declared', () => {
    render(<OwnershipHistory history={lot024.history} />);

    expect(screen.getByRole('heading', { level: 3, name: 'Ownership' })).toBeInTheDocument();
    expect(value('Sold by')).toHaveTextContent('Registered owner');
    expect(value('Owners')).toHaveTextContent('1 owner');
    expect(value('Owners')).toHaveTextContent('Counting the current owner.');
    expect(value("Seller's notes")).toHaveTextContent('Bought new by the seller in 2022.');
    expect(value('Accident history')).toHaveTextContent(/^Declared/);
    expect(value('Finance or lien')).toHaveTextContent(/^None declared/);
  });

  it('never words "none declared" as a finding that nothing happened', () => {
    render(<OwnershipHistory history={{ ...lot024.history, accident_history: 'none_declared' }} />);

    expect(value('Accident history')).toHaveTextContent(
      'It is not a finding that the car has never been in an accident.',
    );
    expect(value('Finance or lien')).toHaveTextContent(
      'It has not been checked with a lender or an excise office.',
    );
  });

  it('prints "Unknown" for what the seller could not say', () => {
    const { container } = render(
      <OwnershipHistory history={lotVariants['missing-facts'].lot.history} />,
    );

    expect(value('Sold by')).toHaveTextContent('Authorised agent of the owner');
    expect(value('Owners')).toHaveTextContent(/^Unknown$/);
    expect(value("Seller's notes")).toHaveTextContent(/^Unknown$/);
    expect(value('Accident history')).toHaveTextContent(/^Unknown/);
    expect(value('Accident history')).toHaveTextContent('The seller could not say.');
    expect(value('Finance or lien')).toHaveTextContent(/^Unknown/);
    for (const cell of container.querySelectorAll('dd')) {
      expect(cell.textContent?.trim()).not.toBe('');
    }
  });

  it('is headed as the seller’s statement, and says when staff saw the ownership document', () => {
    const { rerender } = render(<OwnershipHistory history={lot024.history} />);
    const section = () => screen.getByRole('region', { name: 'Ownership' });

    expect(within(section()).getByText('Seller statement')).toBeInTheDocument();
    expect(within(section()).queryByText('Ownership document seen')).toBeNull();

    rerender(
      <OwnershipHistory
        history={lot024.history}
        verificationLabels={[{ code: 'ownership_document_seen' }]}
      />,
    );
    expect(within(value('Sold by')).getByText('Ownership document seen')).toHaveAttribute(
      'data-source',
      'staff',
    );
  });
});
