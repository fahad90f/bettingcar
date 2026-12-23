import { render, screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { lot024 } from '@/test/fixtures/lot-024';
import { ServiceRecords } from './service-records';

const { service_records: records } = lot024.condition;
const summary = lot024.history.service_history_summary;

describe('ServiceRecords', () => {
  it('lists each service with its date, mileage, work and whether a document was seen', () => {
    render(<ServiceRecords records={records} summary={summary} />);

    const table = screen.getByRole('table', { name: 'Service records, newest first' });
    expect(
      within(table)
        .getAllByRole('columnheader')
        .map((header) => header.textContent),
    ).toEqual(['Date', 'Mileage', 'Work', 'Record']);

    const [, first, , , last] = within(table).getAllByRole('row');
    const cells = within(first!).getAllByRole('cell');
    expect(cells[0]).toHaveTextContent('14 Sep 2026');
    expect(cells[1]).toHaveTextContent('36,900 km');
    expect(cells[2]).toHaveTextContent(
      'Scheduled service with engine oil, oil filter and cabin filter.',
    );
    expect(cells[2]).toHaveTextContent('Carried out by: Authorised Honda dealer, Lahore');
    expect(within(cells[3]!).getByText('Document seen')).toHaveAttribute(
      'data-source',
      'document_seen',
    );

    // The oldest service has no date, no mileage, no provider and no document.
    const unknown = within(last!).getAllByRole('cell');
    expect(unknown[0]).toHaveTextContent(/Unknown$/);
    expect(unknown[1]).toHaveTextContent(/Unknown$/);
    expect(unknown[2]).toHaveTextContent('Carried out by: Unknown');
    expect(within(unknown[3]!).getByText('Seller statement')).toHaveAttribute(
      'data-source',
      'seller_statement',
    );
  });

  it('never leaves a cell empty', () => {
    render(<ServiceRecords records={records} summary={summary} />);
    for (const cell of screen.getAllByRole('cell')) expect(cell.textContent?.trim()).not.toBe('');
  });

  it('gives the seller’s own summary as a seller statement and explains the two records', () => {
    render(<ServiceRecords records={records} summary={summary} />);

    expect(screen.getByText(summary!)).toBeInTheDocument();
    expect(
      screen.getByText(/means staff viewed an invoice or a service-book entry/),
    ).toBeInTheDocument();
    expect(screen.getByText(/no\s+document was seen/)).toBeInTheDocument();
  });

  it('says so when there is no summary and no record', () => {
    render(<ServiceRecords records={[]} summary={null} />);

    expect(
      screen.getByText('The seller gave no summary of the service history.'),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/No individual services were recorded for this lot/),
    ).toBeInTheDocument();
    expect(screen.queryByRole('table')).toBeNull();
  });
});
