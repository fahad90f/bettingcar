import { render, screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import type { Schema } from '@/lib/api/types';
import { lot024 } from '@/test/fixtures/lot-024';
import { InspectionSummary } from './inspection-summary';

const inspection = lot024.condition.inspection!;

function value(label: string): HTMLElement {
  return screen.getByText(label, { selector: 'dt' }).nextElementSibling as HTMLElement;
}

describe('InspectionSummary', () => {
  it('says who inspected the car, when, and what they concluded', () => {
    render(<InspectionSummary inspection={inspection} />);

    const section = screen.getByRole('region', { name: 'Inspection' });
    expect(within(section).getByText('Independent inspection')).toHaveAttribute(
      'data-source',
      'independent_inspection',
    );
    expect(value('Inspected by')).toHaveTextContent('Lahore Vehicle Inspection Services (demo)');
    expect(value('Inspected on')).toHaveTextContent('10 Dec 2026');
    expect(value("Inspector's grade")).toHaveTextContent('8.4 / 10');
    expect(value("Inspector's grade")).toHaveTextContent('On the inspector’s own scale.');
    expect(value('Report')).toHaveTextContent('Commissioned from a third party');
    expect(screen.getByText(/^Sound mechanically\./)).toBeInTheDocument();
    expect(screen.queryByText('No independent inspection')).toBeNull();
  });

  it('gives every line of the checklist its result in words, by section', () => {
    render(<InspectionSummary inspection={inspection} />);

    expect(
      screen.getAllByRole('heading', { level: 4 }).map((heading) => heading.textContent),
    ).toEqual([
      'Body',
      'Engine',
      'Transmission',
      'Brakes and suspension',
      'Interior',
      'Electrical',
    ]);

    const lines = screen.getAllByRole('listitem');
    expect(lines).toHaveLength(inspection.checklist.length);
    expect(lines[0]).toHaveTextContent('Paint depth, rear bumper');
    expect(lines[0]).toHaveTextContent('Advisory');
    expect(lines[0]).toHaveTextContent('Reading consistent with a refinished panel.');
    expect(lines[3]).toHaveTextContent(/Oil leaks\s*Pass/);
    expect(screen.getByText('Underbody').closest('li')).toHaveTextContent('Not inspected');
    expect(
      screen.getByText('10 items on the checklist: 6 pass, 3 advisory, 0 fail, 1 not inspected.'),
    ).toBeInTheDocument();
  });

  it('prints a failed item as "Fail"', () => {
    const failed: Schema<'Inspection'> = {
      ...inspection,
      checklist: [
        { section: 'Brakes', item: 'Rear discs', result: 'fail', note: 'Below minimum.' },
      ],
    };
    render(<InspectionSummary inspection={failed} />);

    expect(screen.getByRole('listitem')).toHaveTextContent(/Rear discs\s*Fail/);
    expect(
      screen.getByText(/1 item on the checklist: 0 pass, 0 advisory, 1 fail/),
    ).toBeInTheDocument();
  });

  it('states the limits of a report', () => {
    render(<InspectionSummary inspection={inspection} />);
    expect(screen.getByText(/Only the items listed were examined/)).toHaveTextContent(
      'is not a warranty',
    );
  });

  it('says plainly when there is no inspection at all', () => {
    render(<InspectionSummary inspection={null} />);

    expect(screen.getByRole('heading', { level: 3, name: 'Inspection' })).toBeInTheDocument();
    expect(screen.getByText('No independent inspection')).toBeInTheDocument();
    expect(screen.getByText(/No third-party inspector has examined this car\./)).toHaveTextContent(
      'is the seller’s own statement',
    );
    expect(screen.queryByText('Independent inspection')).toBeNull();
    expect(screen.queryByRole('term')).toBeNull();
  });

  it('never passes a seller’s own report off as an independent inspection', () => {
    render(<InspectionSummary inspection={{ ...inspection, source: 'seller_provided' }} />);

    const section = screen.getByRole('region', { name: 'Inspection' });
    expect(within(section).getByText('Seller-provided report')).toHaveAttribute(
      'data-source',
      'seller_report',
    );
    expect(screen.getByText('No independent inspection')).toBeInTheDocument();
    expect(screen.getByText(/This report was supplied by the seller\./)).toBeInTheDocument();
    expect(value('Report')).toHaveTextContent('Supplied by the seller');
    expect(within(section).queryByText('Independent inspection')).toBeNull();
  });

  it('prints "Unknown" for what the report leaves out', () => {
    const { container } = render(
      <InspectionSummary
        inspection={{
          source: 'seller_provided',
          inspector_org: null,
          inspected_on: '2026-11-28',
          summary: null,
          overall_grade: null,
          checklist: [],
        }}
      />,
    );

    expect(value('Inspected by')).toHaveTextContent(/^Unknown$/);
    expect(value("Inspector's grade")).toHaveTextContent(/^Unknown$/);
    expect(screen.getByText('The inspector wrote no summary.')).toBeInTheDocument();
    expect(screen.getByText(/The report has no checklist/)).toBeInTheDocument();
    expect(screen.queryByText(/Only the items listed were examined/)).toBeNull();
    for (const cell of container.querySelectorAll('dd')) {
      expect(cell.textContent?.trim()).not.toBe('');
    }
  });
});
