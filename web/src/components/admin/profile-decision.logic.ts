import type { Schema } from '@/lib/api/types';

type SellerDecision = Schema<'AdminSellerDecisionInput'>['decision'];
type BidderDecision = Schema<'AdminBidderDecisionInput'>['decision'];

/** The decisions the API accepts for a seller profile in this status. */
export function sellerDecisions(status: Schema<'SellerStatus'>): SellerDecision[] {
  switch (status) {
    case 'pending':
      return ['verify', 'reject'];
    case 'verified':
      return ['suspend'];
    case 'suspended':
      return ['reinstate'];
    default:
      return [];
  }
}

/** The decisions the API accepts for a bidder profile in this status. */
export function bidderDecisions(status: Schema<'BidderStatus'>): BidderDecision[] {
  switch (status) {
    case 'pending':
      return ['approve', 'reject'];
    case 'approved':
      return ['approve', 'suspend'];
    case 'suspended':
      return ['reinstate'];
    default:
      return [];
  }
}

export interface Concern {
  key: string;
  text: string;
  /** The API refuses the approval while this stands. */
  blocks: boolean;
}

type IdentityFacts = Pick<
  Schema<'AdminSellerProfile'>,
  'account_status' | 'email_verified' | 'phone_verified' | 'identity_document'
> & { same_identity_accounts: readonly unknown[] };

const scanned = (document: Schema<'AdminDocumentRef'>) =>
  (document.scan_status === 'clean' || document.scan_status === 'skipped_local') &&
  document.status !== 'rejected' &&
  document.status !== 'removed';

/** What speaks against approving somebody, from the facts on their profile. */
export function identityConcerns(profile: IdentityFacts, isStaffAccount = false): Concern[] {
  const concerns: Concern[] = [];
  if (isStaffAccount) {
    concerns.push({
      key: 'staff',
      text: 'This is a staff account. A staff account can never be approved to bid.',
      blocks: true,
    });
  }
  if (!profile.identity_document) {
    concerns.push({
      key: 'document-missing',
      text: 'There is no identity document on file.',
      blocks: true,
    });
  } else if (!scanned(profile.identity_document)) {
    concerns.push({
      key: 'document-unchecked',
      text: 'The identity document has not passed the malware scan.',
      blocks: true,
    });
  }
  const others = profile.same_identity_accounts.length;
  if (others > 0) {
    concerns.push({
      key: 'same-identity',
      text:
        others === 1
          ? 'Another account carries the same identity number.'
          : `${others} other accounts carry the same identity number.`,
      blocks: false,
    });
  }
  if (!profile.email_verified) {
    concerns.push({ key: 'email', text: 'The email address is not verified.', blocks: false });
  }
  if (!profile.phone_verified) {
    concerns.push({ key: 'phone', text: 'The mobile number is not verified.', blocks: false });
  }
  if (profile.account_status !== 'active') {
    concerns.push({
      key: 'account',
      text: `The account itself is ${profile.account_status}.`,
      blocks: false,
    });
  }
  return concerns;
}
