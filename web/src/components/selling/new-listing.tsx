'use client';

import { useRouter } from 'next/navigation';
import { useCallback, useEffect, useState } from 'react';
import { Button } from '@/components/ui/button';
import { Notice } from '@/components/ui/notice';
import { Spinner } from '@/components/ui/spinner';
import { api, isApiError, unwrap } from '@/lib/api/client';
import { sellingListingStepPath } from '@/lib/routes';
import { listingSteps } from './listing-steps.logic';

/** The draft being made. Shared, so that a component that mounts twice makes one. */
let starting: Promise<string> | null = null;

function startDraft(): Promise<string> {
  starting ??= unwrap(api.POST('/v1/seller/listings'))
    .then((listing) => listing.id)
    .finally(() => {
      starting = null;
    });
  return starting;
}

/**
 * Makes a draft and goes to its first step. `auto` does so as soon as the page is
 * open: the person asked for a new listing and there is nothing to decide first. It
 * happens in the browser, because a page that was only prefetched must not create one.
 */
export function NewListing({ auto = false }: { auto?: boolean }) {
  const router = useRouter();
  const [busy, setBusy] = useState(auto);
  const [failure, setFailure] = useState<string | null>(null);

  const opened = useCallback(
    (id: string) => router.replace(sellingListingStepPath(id, listingSteps[0].id)),
    [router],
  );
  const failed = useCallback((error: unknown) => {
    setFailure((isApiError(error) && error.detail) || 'The draft could not be made. Try again.');
    setBusy(false);
  }, []);

  useEffect(() => {
    if (auto) startDraft().then(opened, failed);
  }, [auto, opened, failed]);

  return (
    <div className="flex flex-col items-start gap-4">
      {failure && (
        <Notice tone="error" live="assertive" title="No draft was made">
          {failure}
        </Notice>
      )}
      {auto && busy ? (
        <p role="status" className="flex items-center gap-2 text-graphite">
          <Spinner />
          Preparing your draft
        </p>
      ) : (
        <Button
          loading={busy}
          loadingLabel="Preparing your draft"
          onClick={() => {
            setBusy(true);
            setFailure(null);
            startDraft().then(opened, failed);
          }}
        >
          {auto ? 'Try again' : 'Start a new listing'}
        </Button>
      )}
    </div>
  );
}
