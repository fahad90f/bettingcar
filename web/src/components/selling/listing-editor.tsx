'use client';

import { useEffect, useLayoutEffect, useState, type ReactNode } from 'react';
import type { Schema } from '@/lib/api/types';
import { ConflictDialog } from './conflict-dialog';
import { DraftProvider } from './draft-context';
import { draftOf } from './draft-registry';
import { FormBar } from './form-bar';
import { LeaveGuard } from './leave-guard';
import type { StepId } from './listing-steps.logic';
import { StepNav } from './step-nav';

/** Signed links to photographs last a quarter of an hour; they are renewed before that. */
const RENEW_MEDIA_MS = 10 * 60_000;

/**
 * The frame around every step of the listing form: the draft that saves by itself, the
 * list of steps with what each still needs, the state of saving, and the two
 * interruptions (somebody else changed the listing; unsaved input when leaving).
 */
export function ListingEditor({
  listing,
  media,
  step,
  readOnly = false,
  children,
}: {
  listing: Schema<'SellerListing'>;
  media: Schema<'SellerListingMedia'>;
  step: StepId;
  /** Show the steps of a listing that can no longer be changed. */
  readOnly?: boolean;
  children: ReactNode;
}) {
  const [draft] = useState(() => draftOf(listing, media));

  // Before paint, so that a step never shows what an earlier visit had read.
  useLayoutEffect(() => {
    draft.adopt(listing, media);
    draft.reach(step);
  }, [draft, listing, media, step]);

  useEffect(() => {
    const online = () => draft.retry();
    window.addEventListener('online', online);
    const renewal = setInterval(() => {
      if (document.visibilityState === 'visible') void draft.refreshMedia().catch(() => undefined);
    }, RENEW_MEDIA_MS);
    return () => {
      window.removeEventListener('online', online);
      clearInterval(renewal);
      void draft.flush();
    };
  }, [draft]);

  // A link such as "Mileage" on the review page names the field it is about.
  useEffect(() => {
    const target = window.location.hash.slice(1);
    if (target) document.getElementById(target)?.focus();
  }, []);

  return (
    <DraftProvider draft={draft} step={step}>
      <div className="grid gap-x-gutter lg:grid-cols-10">
        <StepNav listingId={listing.id} className="lg:order-last lg:col-span-3" />
        <div className="min-w-0 lg:col-span-7">
          {children}
          <FormBar listingId={listing.id} readOnly={readOnly} className="mt-12" />
        </div>
      </div>
      <ConflictDialog />
      <LeaveGuard listingId={listing.id} />
    </DraftProvider>
  );
}
