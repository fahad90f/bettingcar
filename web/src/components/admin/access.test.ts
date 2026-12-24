import { expect, it } from 'vitest';
import { mayOpenDocument } from './access';

it('opens each kind of private file only to those whose work needs it', () => {
  const reviewer = { permissions: ['media.review', 'listings.review', 'documents.view_private'] };
  const finance = { permissions: ['settlements.manage'] };
  expect(mayOpenDocument(reviewer, 'identity_document')).toBe(true);
  expect(mayOpenDocument(finance, 'identity_document')).toBe(false);
  expect(mayOpenDocument(finance, 'transfer_evidence')).toBe(true);
  expect(mayOpenDocument(reviewer, 'dispute_evidence')).toBe(false);
  expect(mayOpenDocument({ permissions: ['media.review'] }, 'ownership_document')).toBe(false);
});
