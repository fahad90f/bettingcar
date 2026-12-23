import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import {
  answerSourceKind,
  inspectionSourceKind,
  SourceLabel,
  sourceName,
  type SourceKind,
} from './source-label';

const kinds: SourceKind[] = [
  'seller_statement',
  'independent_inspection',
  'document_seen',
  'seller_report',
  'staff',
];

describe('SourceLabel', () => {
  it('says who stands behind a fact, in words', () => {
    render(
      <>
        {kinds.map((kind) => (
          <SourceLabel key={kind} kind={kind} />
        ))}
      </>,
    );

    expect(kinds.map(sourceName)).toEqual([
      'Seller statement',
      'Independent inspection',
      'Document seen',
      'Seller-provided report',
      'Staff check',
    ]);
    for (const kind of kinds) expect(screen.getByText(sourceName(kind))).toBeInTheDocument();
  });

  it('never looks the same for a seller statement and an independent inspection', () => {
    const { container } = render(
      <>
        <SourceLabel kind="seller_statement" />
        <SourceLabel kind="independent_inspection" />
      </>,
    );
    const [seller, inspection] = [...container.children] as [HTMLElement, HTMLElement];

    expect(seller.dataset.source).toBe('seller_statement');
    expect(inspection.dataset.source).toBe('independent_inspection');
    // Different words, a different fill and a different icon: not colour alone.
    expect(seller.textContent).not.toBe(inspection.textContent);
    expect(seller.className).not.toBe(inspection.className);
    expect(seller.querySelector('svg')?.innerHTML).not.toBe(
      inspection.querySelector('svg')?.innerHTML,
    );
    expect(seller).toHaveClass('border-control');
    expect(inspection).not.toHaveClass('border-control');
  });

  it('is the same label wherever it is used', () => {
    const { container } = render(
      <>
        <SourceLabel kind="seller_statement" />
        <SourceLabel kind="seller_statement" />
      </>,
    );
    expect(container.children[0]?.outerHTML).toBe(container.children[1]?.outerHTML);
  });

  it('takes other words where the context needs them, and keeps its kind', () => {
    render(<SourceLabel kind="staff">Auction staff</SourceLabel>);
    expect(screen.getByText('Auction staff')).toHaveAttribute('data-source', 'staff');
  });

  it('maps the contract’s own source fields', () => {
    expect(inspectionSourceKind('independent')).toBe('independent_inspection');
    expect(inspectionSourceKind('seller_provided')).toBe('seller_report');
    expect(answerSourceKind('seller')).toBe('seller_statement');
    expect(answerSourceKind('staff')).toBe('staff');
  });
});
