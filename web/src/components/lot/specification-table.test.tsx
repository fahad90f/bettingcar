import { render, screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import type { Schema } from '@/lib/api/types';
import { lot024 } from '@/test/fixtures/lot-024';
import { lotVariants } from '@/test/fixtures/lot-variants';
import { SpecificationTable } from './specification-table';

const { vehicle } = lot024;

/** The value printed beside a label. */
function value(label: string): HTMLElement {
  const term = screen.getByText(label, { selector: 'dt' });
  return term.nextElementSibling as HTMLElement;
}

describe('SpecificationTable', () => {
  it('prints every specification of the vehicle', () => {
    render(<SpecificationTable vehicle={vehicle} />);

    expect(screen.getByRole('heading', { level: 2, name: 'Specification' })).toBeInTheDocument();
    const expected: Record<string, string> = {
      Make: 'Honda',
      Model: 'Civic',
      Variant: 'RS',
      'Model year': '2022',
      Body: 'Saloon',
      Seats: '5',
      'Exterior colour': 'Meteoroid Grey',
      'Interior colour': 'Black with red stitching',
      Fuel: 'Petrol',
      Engine: '1,498 cc',
      Transmission: 'CVT',
      'Driven wheels': 'Front-wheel drive',
      'Registered in': 'Punjab',
      'Registration year': '2022',
      'Registration status': 'Registered',
      Assembly: 'Locally assembled',
    };
    for (const [label, text] of Object.entries(expected)) {
      expect(value(label), label).toHaveTextContent(text);
    }
    expect(value('Mileage')).toHaveTextContent(/^38,400 km/);
    expect(screen.getAllByRole('term')).toHaveLength(18);
  });

  it('groups the rows under headings', () => {
    render(<SpecificationTable vehicle={vehicle} />);

    expect(
      screen.getAllByRole('heading', { level: 3 }).map((heading) => heading.textContent),
    ).toEqual(['Vehicle', 'Engine and transmission', 'Registration and identity']);
  });

  it('prints "Unknown" for every fact that is missing, and never leaves a cell empty', () => {
    const { container } = render(
      <SpecificationTable vehicle={lotVariants['missing-facts'].lot.vehicle} />,
    );

    for (const label of [
      'Variant',
      'Seats',
      'Interior colour',
      'Engine',
      'Driven wheels',
      'Registered in',
      'Registration year',
      'Assembly',
      'Chassis number',
    ]) {
      expect(value(label), label).toHaveTextContent(/^Unknown$/);
    }
    expect(value('Registration status')).toHaveTextContent('Registration applied for');

    const cells = [...container.querySelectorAll('dd')];
    expect(cells).toHaveLength(18);
    for (const cell of cells) {
      expect(cell.textContent?.trim(), cell.previousElementSibling?.textContent ?? '').not.toBe('');
      expect(cell.textContent).not.toMatch(/^(-|–|—|null|undefined|N\/A)$/i);
    }
  });

  it('says "Not applicable", not "Unknown", for the engine of an electric car', () => {
    const electric: Schema<'VehicleSpecs'> = { ...vehicle, fuel_type: 'electric', engine_cc: null };
    render(<SpecificationTable vehicle={electric} />);
    expect(value('Engine')).toHaveTextContent('Not applicable');
  });

  it('shows the chassis number only in its masked form, and says so', () => {
    render(<SpecificationTable vehicle={vehicle} />);

    expect(value('Chassis number')).toHaveTextContent(/^\*{6}204531/);
    expect(value('Chassis number')).toHaveTextContent('The full number is never shown here.');
  });

  it('is headed as the seller’s statement', () => {
    render(<SpecificationTable vehicle={vehicle} />);

    const section = screen.getByRole('region', { name: 'Specification' });
    expect(within(section).getByText('Seller statement')).toHaveAttribute(
      'data-source',
      'seller_statement',
    );
    expect(within(section).queryByText(/Staff check|record checked|Matched to/)).toBeNull();
  });

  it('marks the rows that staff compared with a record or a document', () => {
    render(
      <SpecificationTable
        vehicle={vehicle}
        verificationLabels={[{ code: 'registration_checked' }, { code: 'chassis_number_matched' }]}
      />,
    );

    expect(within(value('Registered in')).getByText('Registration record checked')).toHaveAttribute(
      'data-source',
      'staff',
    );
    expect(
      within(value('Chassis number')).getByText('Matched to the ownership document'),
    ).toHaveAttribute('data-source', 'staff');
  });
});
