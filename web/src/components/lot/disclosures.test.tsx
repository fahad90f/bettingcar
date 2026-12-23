import { render, screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { lot024 } from '@/test/fixtures/lot-024';
import { Disclosures } from './disclosures';

const { disclosures } = lot024.condition;

describe('Disclosures', () => {
  it('lists each disclosure with its kind, its date and who stated it', () => {
    render(<Disclosures disclosures={disclosures} accidentHistory="declared" />);

    expect(
      screen.getByRole('heading', { level: 3, name: 'Accident and repair disclosures' }),
    ).toBeInTheDocument();
    const [accident, repaint, measured] = screen.getAllByRole('listitem');

    expect(accident).toHaveTextContent('Accident · 17 Aug 2024');
    expect(accident).toHaveTextContent('Low-speed parking scrape to the rear bumper.');
    expect(within(accident!).getByText('Seller statement')).toHaveAttribute(
      'data-source',
      'seller_statement',
    );

    expect(repaint).toHaveTextContent('Repaint · Date unknown');
    expect(within(measured!).getByText('Independent inspection')).toHaveAttribute(
      'data-source',
      'independent_inspection',
    );
  });

  it('labels a disclosure that staff saw a document for', () => {
    render(
      <Disclosures
        disclosures={[
          {
            kind: 'import_history',
            occurred_on: '2021-03-22',
            description: 'Imported used from Japan.',
            source: 'document_seen',
          },
        ]}
        accidentHistory="none_declared"
      />,
    );

    expect(screen.getByRole('listitem')).toHaveTextContent('Import history · 22 Mar 2021');
    expect(screen.getByText('Document seen')).toHaveAttribute('data-source', 'document_seen');
  });

  it.each([
    ['none_declared', /not a finding that nothing has happened to the car/],
    ['unknown', /The seller could not say whether the car has been in an accident/],
    ['declared', /declared an accident but gave no details/],
  ] as const)(
    'with nothing disclosed and accidents %s, says only what is known',
    (status, words) => {
      render(<Disclosures disclosures={[]} accidentHistory={status} />);

      expect(screen.getByText(words)).toBeInTheDocument();
      expect(screen.queryByRole('list')).toBeNull();
    },
  );
});
