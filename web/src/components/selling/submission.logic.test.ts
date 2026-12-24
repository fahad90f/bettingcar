import { describe, expect, it } from 'vitest';
import { ApiError } from '@/lib/api/errors';
import { completeness } from '@/test/fixtures/listing';
import { corrections, fieldPath, gaps } from './submission.logic';

describe('what stops a submission', () => {
  it('is listed by step, in the order of the form', () => {
    const open = gaps(
      completeness({
        photos: ['odometer'],
        authority: ['ownership_document'],
        specification: ['mileage_km', 'make'],
      }),
    );
    expect(open.map((gap) => [gap.step.id, gap.items.length])).toEqual([
      ['specification', 2],
      ['photographs', 1],
      ['documents', 1],
    ]);
  });

  it('links to the field that corrects it', () => {
    expect(fieldPath('id', 'specification', 'mileage_km')).toBe(
      '/selling/listings/id/edit/specification#specification-mileage_km',
    );
    expect(fieldPath('id', 'authority', 'ownership_document')).toBe(
      '/selling/listings/id/edit/documents#authority-ownership_document',
    );
    expect(fieldPath('id', 'history', 'disclosures.accident')).toBe(
      '/selling/listings/id/edit/history',
    );
  });

  it('comes with the words of the API', () => {
    const error = new ApiError(422, {
      code: 'listing_incomplete',
      errors: [
        { field: 'photos.odometer', code: 'required', message: 'Add a photograph.' },
        { field: 'version', code: 'required', message: 'Is required.' },
      ],
    });
    expect(corrections('id', error)).toEqual([
      {
        message: 'Add a photograph.',
        href: '/selling/listings/id/edit/photographs#photos-odometer',
      },
    ]);
  });
});
