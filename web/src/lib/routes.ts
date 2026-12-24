/*
 * Every internal URL is built here, so a route can be renamed in one place and
 * links stay consistent across the application.
 */
import type { LegalDocumentKind } from '@/config/market';

export const routes = {
  home: '/',
  auctions: '/auctions',
  upcoming: '/auctions/upcoming',
  results: '/results',
  sell: '/sell',
  howItWorks: '/how-it-works',
  photoCredits: '/photo-credits',

  help: '/help',
  helpBuying: '/help/buying',
  helpSelling: '/help/selling',
  helpFees: '/help/fees',
  helpReserves: '/help/reserves-and-extensions',
  helpInspections: '/help/inspections',
  helpVerificationLabels: '/help/verification-labels',
  helpDisputes: '/help/disputes',
  helpContact: '/help/contact',

  signIn: '/sign-in',
  signUp: '/sign-up',
  recover: '/recover',
  verifyEmail: '/verify/email',
  verifyContact: '/verify/contact',

  watchlist: '/watchlist',
  account: '/account',
  accountBids: '/account/bids',
  accountWins: '/account/wins',
  accountSavedSearches: '/account/saved-searches',
  accountNotifications: '/account/notifications',
  accountSettings: '/account/settings',
  accountSecurity: '/account/security',
  accountBidderApproval: '/account/bidder-approval',
  accountViewings: '/account/viewings',

  selling: '/selling',
  sellingProfile: '/selling/profile',
  sellingTeam: '/selling/team',
  sellingPayout: '/selling/payout',
  sellingListings: '/selling/listings',
  sellingNewListing: '/selling/listings/new',
  sellingSales: '/selling/sales',

  admin: '/admin',
  adminSellers: '/admin/sellers',
  adminBidders: '/admin/bidders',
  adminListings: '/admin/listings',
  adminAuctions: '/admin/auctions',
  adminNewAuction: '/admin/auctions/new',
  adminQuestions: '/admin/questions',
  adminFlags: '/admin/flags',
  adminCases: '/admin/cases',
  adminApprovals: '/admin/approvals',
  adminPayoutDestinations: '/admin/payout-destinations',
  adminSettlements: '/admin/settlements',
  adminReconciliation: '/admin/reconciliation',
  adminUsers: '/admin/users',
  adminStaff: '/admin/staff',
  adminSearch: '/admin/search',
  adminAudit: '/admin/audit',

  dev: '/dev',
  devStyleguide: '/dev/styleguide',
  devMailbox: '/dev/mailbox',
  devAccounts: '/dev/accounts',
  devLot: '/dev/lot',
  devBidding: '/dev/bidding',
} as const;

/** Path prefixes that require a session. The proxy marks them private and noindex. */
export const PRIVATE_PREFIXES = ['/account', '/selling', '/admin', '/watchlist', '/dev'] as const;

export type SaleRole = 'buyer' | 'seller';

/** One sale, for the side of it the person is on: payment, handover, documents, messages. */
export function salePath(settlementId: string, role: SaleRole = 'buyer'): string {
  const base = role === 'buyer' ? routes.accountWins : routes.sellingSales;
  return `${base}/${encodeURIComponent(settlementId)}`;
}

/** The buyer's invoice or the seller's statement of a sale. */
export function invoicePath(invoiceId: string, role: SaleRole = 'buyer'): string {
  const base = role === 'buyer' ? '/account/invoices' : '/selling/statements';
  return `${base}/${encodeURIComponent(invoiceId)}`;
}

/** `/lots/024-2022-honda-civic-rs` */
export function lotPath(slug: string): string {
  return `/lots/${encodeURIComponent(slug)}`;
}

/** The seller's own page of one listing. */
export function sellingListingPath(listingId: string): string {
  return `${routes.sellingListings}/${encodeURIComponent(listingId)}`;
}

/** One step of the listing form: `/selling/listings/<id>/edit/photographs`. */
export function sellingListingStepPath(listingId: string, step: string): string {
  return `${sellingListingPath(listingId)}/edit/${encodeURIComponent(step)}`;
}

export function sellingListingPreviewPath(listingId: string): string {
  return `${sellingListingPath(listingId)}/preview`;
}

export function sellingListingQuestionsPath(listingId: string): string {
  return `${sellingListingPath(listingId)}/questions`;
}

export function sellingListingViewingsPath(listingId: string): string {
  return `${sellingListingPath(listingId)}/viewing-requests`;
}

const adminRecords = {
  seller: routes.adminSellers,
  bidder: routes.adminBidders,
  listing: routes.adminListings,
  auction: routes.adminAuctions,
  flag: routes.adminFlags,
  case: routes.adminCases,
  approval: routes.adminApprovals,
  settlement: routes.adminSettlements,
  user: routes.adminUsers,
} as const;

export type AdminRecordKind = keyof typeof adminRecords;

/** The staff page of one record: `/admin/cases/3bac3577-…`. */
export function adminRecordPath(kind: AdminRecordKind, id: string): string {
  return `${adminRecords[kind]}/${encodeURIComponent(id)}`;
}

/** A path with a query. Empty values are left out: `withQuery('/admin/cases', { type: 'report' })`. */
export function withQuery(
  path: string,
  query: Readonly<Record<string, string | number | null | undefined>>,
): string {
  const params = new URLSearchParams();
  for (const [name, value] of Object.entries(query)) {
    if (value !== null && value !== undefined && value !== '') params.set(name, String(value));
  }
  const text = params.toString();
  return text ? `${path}?${text}` : path;
}

/**
 * A demo plate from seed/demo/media as the local lot preview serves it, optionally
 * scaled down to `width` pixels: `/dev/lot/media/lot-024/01-cover.jpg?w=480`.
 */
export function devLotMediaPath(file: string, width?: number): string {
  const path = `${routes.devLot}/media/${file.split('/').map(encodeURIComponent).join('/')}`;
  return width ? `${path}?w=${width}` : path;
}

/** URL segment of a legal document: `buyer_terms` is served at `/legal/buyer-terms`. */
export function legalSlug(kind: LegalDocumentKind): string {
  return kind.replaceAll('_', '-');
}

/** Inverse of `legalSlug`; undefined when the segment names no known document. */
export function legalKindFromSlug(slug: string): LegalDocumentKind | undefined {
  const kind = slug.replaceAll('-', '_');
  return LEGAL_KINDS.find((known) => known === kind);
}

const LEGAL_KINDS: readonly LegalDocumentKind[] = [
  'buyer_terms',
  'seller_terms',
  'auction_rules',
  'privacy_notice',
];

/** `/legal/buyer-terms`, or `/legal/buyer-terms/0.1-draft` for a specific version. */
export function legalPath(kind: LegalDocumentKind, version?: string): string {
  const base = `/legal/${legalSlug(kind)}`;
  return version ? `${base}/${encodeURIComponent(version)}` : base;
}

/** The sign-in page, returning to `next` afterwards. `next` must be a path on this site. */
export function signInPath(next?: string): string {
  const target = next ? safeNextPath(next, '') : '';
  return target ? `${routes.signIn}?next=${encodeURIComponent(target)}` : routes.signIn;
}

/**
 * A page that sends the visitor back to `next` once its task is done, such as
 * `/verify/contact?next=%2Flots%2F024-2022-honda-civic-rs`. An unsafe `next` is dropped.
 */
export function withNextPath(path: string, next?: string): string {
  if (path === routes.signIn) return signInPath(next);
  const target = next ? safeNextPath(next, '') : '';
  if (!target) return path;
  return `${path}${path.includes('?') ? '&' : '?'}next=${encodeURIComponent(target)}`;
}

const MAX_PATH_LENGTH = 2048;
const INTERNAL_BASE = 'http://internal.invalid';

/**
 * Validates a post-sign-in destination that arrived in a query string. Only a
 * same-site relative path survives: one leading slash, no scheme, no host, no
 * backslash or control characters, and nothing that points back at the API or the
 * sign-in pages. Anything else becomes `fallback`.
 */
export function safeNextPath(candidate: string | null | undefined, fallback = '/'): string {
  if (!candidate || candidate.length > MAX_PATH_LENGTH) return fallback;
  if (!candidate.startsWith('/') || candidate.startsWith('//')) return fallback;
  // Browsers treat a backslash as a slash and strip tabs and newlines from URLs.
  if (/[\\\u0000-\u001f\u007f]/.test(candidate)) return fallback;

  let url: URL;
  try {
    url = new URL(candidate, INTERNAL_BASE);
  } catch {
    return fallback;
  }
  if (url.origin !== INTERNAL_BASE) return fallback;

  const path = url.pathname;
  // "/.//host" is a path until its dot segments are resolved, and names a host after.
  if (path.startsWith('//')) return fallback;
  const blocked = ['/api', '/_next', routes.signIn, routes.signUp, routes.recover];
  if (blocked.some((prefix) => path === prefix || path.startsWith(`${prefix}/`))) {
    return fallback;
  }
  return `${path}${url.search}${url.hash}`;
}
