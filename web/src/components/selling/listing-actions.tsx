'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { announce } from '@/components/ui/announcer';
import { Button } from '@/components/ui/button';
import { FieldError } from '@/components/ui/field';
import { api, isApiError, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { routes, sellingListingPath } from '@/lib/routes';
import { ConfirmButton } from './confirm-button';
import { forgetDraft } from './draft-registry';

/** Ends a listing before its auction, for good. */
export function WithdrawButton({ listingId }: { listingId: string }) {
  const router = useRouter();
  return (
    <ConfirmButton
      size="sm"
      title="Withdraw this listing?"
      description="Staff stop working on it and it will not be auctioned. It stays here as a record, and you can list the car again from it."
      confirm="Withdraw"
      cancel="Keep the listing"
      onConfirm={async () => {
        await unwrap(
          api.POST('/v1/seller/listings/{id}/withdraw', { params: { path: { id: listingId } } }),
        );
        forgetDraft(listingId);
        announce('The listing is withdrawn');
        router.refresh();
      }}
    >
      Withdraw the listing
    </ConfirmButton>
  );
}

/** Deletes a draft with everything uploaded for it. */
export function DeleteDraftButton({ listingId }: { listingId: string }) {
  const router = useRouter();
  return (
    <ConfirmButton
      size="sm"
      title="Delete this draft?"
      description="Everything you entered and every photograph and document of this draft is deleted. This cannot be undone."
      confirm="Delete"
      cancel="Keep the draft"
      onConfirm={async () => {
        await unwrap(
          api.DELETE('/v1/seller/listings/{id}', { params: { path: { id: listingId } } }),
        );
        forgetDraft(listingId);
        announce('The draft is deleted');
        router.replace(routes.sellingListings);
        router.refresh();
      }}
    >
      Delete the draft
    </ConfirmButton>
  );
}

/** Starts a new draft from a listing that has ended, and goes to it. */
export function RelistButton({ listingId }: { listingId: string }) {
  const router = useRouter();
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<string | null>(null);

  async function relist() {
    setBusy(true);
    setFailure(null);
    try {
      const draft: Schema<'SellerListing'> = await unwrap(
        api.POST('/v1/seller/listings/{id}/relist', { params: { path: { id: listingId } } }),
      );
      announce('A new draft was made from this listing');
      router.push(sellingListingPath(draft.id));
      router.refresh();
    } catch (error) {
      setFailure((isApiError(error) && error.detail) || 'That did not work. Try again.');
      setBusy(false);
    }
  }

  return (
    <div>
      <Button loading={busy} loadingLabel="Making a new draft" onClick={() => void relist()}>
        List the car again
      </Button>
      {failure && (
        <div role="alert" className="mt-2">
          <FieldError>{failure}</FieldError>
        </div>
      )}
    </div>
  );
}
