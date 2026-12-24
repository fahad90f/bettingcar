/* The contract's staff enumerations in words. A code is never shown bare. */
import type { Schema } from '@/lib/api/types';

export const roleLabels: Record<Schema<'StaffRole'>, string> = {
  support: 'Support',
  reviewer: 'Reviewer',
  auction_manager: 'Auction manager',
  finance: 'Finance',
  compliance: 'Compliance',
  admin: 'Administrator',
};

export const roleSummaries: Record<Schema<'StaffRole'>, string> = {
  support: 'Reads records, moderates questions, handles reports and support requests.',
  reviewer: 'Reviews sellers, bidders, listings and photographs, and may open private documents.',
  auction_manager:
    'Drafts, publishes and cancels auctions, and asks for a live one to be cancelled.',
  finance:
    'Works settlements, refunds and payouts, and asks for payout destinations to be approved.',
  compliance:
    'Reviews suspicious bidding, handles disputes, suspends accounts and gives second approvals.',
  admin: 'Holds every permission, including staff roles and the audit log.',
};

export const caseTypeLabels: Record<Schema<'AdminCaseType'>, string> = {
  report: 'Report about a lot',
  support_request: 'Support request',
  suspicious_bidding: 'Suspicious bidding',
  dispute: 'Dispute',
  settlement_exception: 'Settlement exception',
  default_review: 'Overdue payment',
};

export const approvalActionLabels: Record<Schema<'AdminApprovalAction'>, string> = {
  cancel_live_auction: 'Cancel a live auction',
  change_payout_destination: 'Activate a payout destination',
};

export const reportReasonLabels: Record<Schema<'ReportReason'>, string> = {
  inaccurate_description: 'The description is inaccurate',
  misleading_photos: 'The photographs are misleading',
  suspected_fraud: 'Suspected fraud',
  ownership_concern: 'A concern about who owns the car',
  other: 'Something else',
};

export const disputeReasonLabels: Record<Schema<'DisputeReason'>, string> = {
  not_as_described: 'The vehicle is not as described',
  documents_problem: 'A problem with the documents',
  not_handed_over: 'The seller did not hand the vehicle over',
  not_collected: 'The buyer did not collect the vehicle',
  transfer_not_completed: 'The registration was not transferred',
  payment_problem: 'A problem with the payment or the proceeds',
  other: 'Something else',
};

export const supportTopicLabels: Record<Schema<'SupportTopic'>, string> = {
  buying: 'Buying and bidding',
  selling: 'Selling a car',
  payments: 'Payments and refunds',
  account: 'The account',
  dispute: 'A problem with a sale',
  privacy: 'Privacy and personal data',
  other: 'Something else',
};

export const mediaPurposeLabels: Record<Schema<'MediaPurpose'>, string> = {
  listing_photo: 'Photograph',
  listing_document_public: 'Document for the public page',
  ownership_document: 'Ownership document',
  authority_document: 'Authority to sell',
  identity_document: 'Identity document',
  inspection_report: 'Inspection report',
  service_evidence: 'Service record',
  handover_evidence: 'Handover evidence',
  transfer_evidence: 'Transfer evidence',
  dispute_evidence: 'Dispute evidence',
  payment_receipt: 'Payment receipt',
};

export const listingSectionLabels: Record<Schema<'ListingSection'>, string> = {
  authority: 'Authority to sell',
  identification: 'Identification',
  specification: 'Specification',
  history: 'History and description',
  photos: 'Photographs',
  condition: 'Condition index',
  collection: 'Collection and viewing',
  reserve: 'Reserve and schedule',
  terms: 'Seller terms',
};

export const reviewDecisionLabels: Record<Schema<'ListingReviewDecision'>, string> = {
  approved: 'Approved',
  changes_requested: 'Changes requested',
  rejected: 'Rejected',
};

export const declarationLabels: Record<Schema<'DeclarationStatus'>, string> = {
  none_declared: 'None declared',
  declared: 'Declared',
  unknown: 'The seller does not know',
};

export const inspectionSourceLabels: Record<Schema<'InspectionSource'>, string> = {
  independent: 'Independent inspection',
  seller_provided: 'Report supplied by the seller',
};

export const findingSourceLabels: Record<Schema<'FindingSource'>, string> = {
  seller_statement: 'Seller’s statement',
  independent_inspection: 'Independent inspection',
};

export const recordSourceLabels: Record<Schema<'DisclosureSource'>, string> = {
  seller_statement: 'Seller’s statement',
  independent_inspection: 'Independent inspection',
  document_seen: 'Document seen',
};

export const auctionEventLabels: Record<Schema<'AuctionEventType'>, string> = {
  published: 'Published',
  started: 'Bidding opened',
  bid_accepted: 'Bid accepted',
  closed: 'Closed',
  cancelled: 'Cancelled',
};

export const responsibleLabels: Record<Schema<'HandoverResponsible'>, string> = {
  buyer: 'Buyer',
  seller: 'Seller',
  both: 'Buyer and seller',
  staff: 'Staff',
  system: 'The platform',
};

export const discrepancyLabels: Record<Schema<'AdminPaymentDiscrepancy'>['kind'], string> = {
  status_mismatch: 'Status differs',
  amount_mismatch: 'Amount differs',
  currency_mismatch: 'Currency differs',
  not_found_at_provider: 'The provider has no such payment',
  no_answer: 'The provider has not said how it ended',
};

export const sessionMethodLabels: Record<Schema<'SessionAuthMethod'>, string> = {
  password: 'Password',
  passkey: 'Passkey',
  recovery: 'Recovery link',
  demo: 'Demo sign-in',
};

export const secondFactorLabels: Record<Schema<'SessionMfaMethod'>, string> = {
  totp: 'Authenticator app',
  passkey: 'Passkey',
  recovery_code: 'Recovery code',
  demo: 'Demo sign-in',
};

export const teamRoleLabels: Record<Schema<'SellerTeamRole'>, string> = {
  agent: 'Agent',
  staff: 'Dealership staff',
};

export const actorKindLabels: Record<Schema<'AdminAuditEntry'>['actor_kind'], string> = {
  user: 'Account holder',
  staff: 'Staff',
  system: 'The platform',
  provider: 'Payment provider',
};
