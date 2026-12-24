'use client';

import { useEffect, useState } from 'react';
import { api, isApiError, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';

const DEBOUNCE_MS = 350;

/**
 * What selling at a price would leave the seller, with the fees that apply to this
 * listing. `amount` is empty until a price has been entered; nothing is asked then.
 */
export function useProceeds(listingId: string, amount: string) {
  const [proceeds, setProceeds] = useState<Schema<'SellerProceedsBreakdown'> | null>(null);
  const [failure, setFailure] = useState<string | null>(null);
  const priced = /[1-9]/.test(amount);

  useEffect(() => {
    if (!priced) return;
    const abort = new AbortController();
    const timer = setTimeout(async () => {
      try {
        const result = await unwrap(
          api.POST('/v1/seller/listings/{id}/proceeds-estimate', {
            params: { path: { id: listingId } },
            body: { sale_price: amount },
            signal: abort.signal,
          }),
        );
        setProceeds(result);
        setFailure(null);
      } catch (error) {
        if (abort.signal.aborted) return;
        setFailure(
          isApiError(error, 'rate_limited')
            ? 'Too many estimates in a short time. Wait a moment.'
            : 'The estimate could not be fetched. Check your connection and change the amount.',
        );
      }
    }, DEBOUNCE_MS);
    return () => {
      clearTimeout(timer);
      abort.abort();
    };
  }, [listingId, amount, priced]);

  return { priced, proceeds: priced ? proceeds : null, failure: priced ? failure : null };
}
