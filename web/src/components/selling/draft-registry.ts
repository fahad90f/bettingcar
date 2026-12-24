'use client';

import type { Schema } from '@/lib/api/types';
import { ListingDraft } from './listing-draft';
import { listingTransport } from './listing-transport';

/*
 * Drafts outlive the page of a step, so that moving on neither loses input that could
 * not be saved yet nor stops an upload. In the browser only: on the server this would
 * be shared between people.
 */
const drafts = new Map<string, ListingDraft>();

export function draftOf(
  listing: Schema<'SellerListing'>,
  media: Schema<'SellerListingMedia'>,
): ListingDraft {
  const known = drafts.get(listing.id);
  if (known) return known;
  const draft = new ListingDraft(listing, media, listingTransport(listing.id));
  if (typeof window !== 'undefined') drafts.set(listing.id, draft);
  return draft;
}

/** Lets go of whatever was typed into a listing and could not be saved. */
export function forgetDraft(listingId: string): void {
  drafts.delete(listingId);
}
