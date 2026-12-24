import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { DescriptionItem, DescriptionList } from './description-list';

describe('DescriptionList', () => {
  it('pairs each label with its value', () => {
    render(
      <DescriptionList>
        <DescriptionItem label="Mileage">38,400 km</DescriptionItem>
      </DescriptionList>,
    );
    expect(screen.getByRole('term')).toHaveTextContent('Mileage');
    expect(screen.getByRole('definition')).toHaveTextContent('38,400 km');
  });

  it.each([null, undefined, ''])('shows Unknown for a missing value (%j)', (value) => {
    render(
      <DescriptionList>
        <DescriptionItem label="Previous owners">{value}</DescriptionItem>
      </DescriptionList>,
    );
    expect(screen.getByRole('definition')).toHaveTextContent('Unknown');
  });

  it('shows zero and false-like numbers as real values', () => {
    render(
      <DescriptionList>
        <DescriptionItem label="Accidents declared">{0}</DescriptionItem>
      </DescriptionList>,
    );
    expect(screen.getByRole('definition')).toHaveTextContent('0');
    expect(screen.getByRole('definition')).not.toHaveTextContent('Unknown');
  });
});
