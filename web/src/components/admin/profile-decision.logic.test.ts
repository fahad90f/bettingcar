import { describe, expect, it } from 'vitest';
import type { Schema } from '@/lib/api/types';
import { bidderDecisions, identityConcerns, sellerDecisions } from './profile-decision.logic';

const document = { status: 'ready', scan_status: 'clean' } as Schema<'AdminDocumentRef'>;
const profile = {
  account_status: 'active' as const,
  email_verified: true,
  phone_verified: true,
  identity_document: document,
  same_identity_accounts: [] as unknown[],
};

it('offers the decisions a status allows', () => {
  expect(sellerDecisions('pending')).toEqual(['verify', 'reject']);
  expect(sellerDecisions('rejected')).toEqual([]);
  expect(bidderDecisions('approved')).toEqual(['approve', 'suspend']);
  expect(bidderDecisions('suspended')).toEqual(['reinstate']);
});

describe('identityConcerns', () => {
  it('has none for a complete profile', () => {
    expect(identityConcerns(profile)).toEqual([]);
  });

  it('separates what blocks from what has to be weighed', () => {
    const concerns = identityConcerns(
      { ...profile, identity_document: null, phone_verified: false, same_identity_accounts: [{}] },
      true,
    );
    expect(concerns.map(({ key, blocks }) => [key, blocks])).toEqual([
      ['staff', true],
      ['document-missing', true],
      ['same-identity', false],
      ['phone', false],
    ]);
  });

  it('does not trust a document that was not scanned', () => {
    const unscanned = { ...document, scan_status: 'pending' } as Schema<'AdminDocumentRef'>;
    expect(identityConcerns({ ...profile, identity_document: unscanned })[0]?.blocks).toBe(true);
  });
});
