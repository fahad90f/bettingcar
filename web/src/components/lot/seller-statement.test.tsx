import { render, screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { lot024 } from '@/test/fixtures/lot-024';
import { SellerStatement } from './seller-statement';

describe('SellerStatement', () => {
  it('is clearly headed as the seller’s own words', () => {
    render(<SellerStatement seller={lot024.seller} />);

    const section = screen.getByRole('region', { name: 'Seller’s statement' });
    expect(within(section).getByText('Seller statement')).toHaveAttribute(
      'data-source',
      'seller_statement',
    );
    expect(within(section).getByText('In the seller’s own words')).toBeInTheDocument();
    expect(within(section).getByText(/Nobody has checked it\./)).toBeInTheDocument();
    expect(within(section).getByText('Private seller')).toBeInTheDocument();
  });

  it('quotes the statement and lists the faults the seller knows of', () => {
    render(<SellerStatement seller={lot024.seller} />);

    const quote = screen.getByText(lot024.seller.statement!);
    expect(quote.tagName).toBe('BLOCKQUOTE');
    expect(
      screen.getByRole('heading', { level: 3, name: 'Known faults, as the seller describes them' }),
    ).toBeInTheDocument();
    expect(screen.getByText(lot024.seller.known_faults_summary!)).toBeInTheDocument();
  });

  it('says what is missing when the seller wrote nothing', () => {
    render(
      <SellerStatement
        seller={{ seller_type: 'dealer', statement: null, known_faults_summary: null }}
      />,
    );

    expect(screen.getByText('Dealer')).toBeInTheDocument();
    expect(
      screen.getByText('The seller did not write a description of the car.'),
    ).toBeInTheDocument();
    expect(
      screen.getByText('Unknown. The seller did not say whether the car has any faults.'),
    ).toBeInTheDocument();
    expect(screen.queryByRole('blockquote')).toBeNull();
  });

  it('keeps the seller’s paragraphs', () => {
    render(
      <SellerStatement
        seller={{ ...lot024.seller, statement: 'First paragraph.\n\nSecond paragraph.' }}
      />,
    );
    expect(screen.getByText(/First paragraph\./)).toHaveClass('whitespace-pre-line');
  });
});
