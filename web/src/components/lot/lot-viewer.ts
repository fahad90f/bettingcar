import type { Schema } from '@/lib/api/types';
import type { Session } from '@/lib/session';

/**
 * Who is looking at the lot, as far as asking a question or requesting a viewing is
 * concerned. Both need an account with a verified email address.
 */
export type LotViewer =
  /** Not signed in, or the session could not be read. */
  | 'visitor'
  /** Signed in, email address not yet verified. */
  | 'unverified'
  /** Signed in with a verified email address. */
  | 'verified';

export function lotViewer(session: Session): LotViewer {
  if (session.state !== 'signed_in') return 'visitor';
  return session.email_verified ? 'verified' : 'unverified';
}

/** Questions and viewing requests are accepted while a lot is upcoming or live. */
export function acceptsRequests(phase: Schema<'AuctionPhase'>): boolean {
  return phase === 'upcoming' || phase === 'live';
}
