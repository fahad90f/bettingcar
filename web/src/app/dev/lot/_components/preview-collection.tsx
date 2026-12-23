'use client';

import {
  CollectionAndViewing,
  type CollectionAndViewingProps,
} from '@/components/lot/collection-and-viewing';
import type { RequestViewing } from '@/components/lot/submissions';
import type { Schema } from '@/lib/api/types';
import { serverNow } from '@/lib/clock';
import { pause } from './preview-api';

/** The collection section with a stand-in for POST /v1/auctions/{auction_id}/viewing-requests. */
export function PreviewCollection({
  lot,
  ...props
}: Omit<CollectionAndViewingProps, 'onRequestViewing' | 'lotTitle'> & {
  lot: Schema<'LotRef'>;
}) {
  const request: RequestViewing = async ({ preferred_window, message }) => {
    await pause();
    return {
      id: 'e1f2a3b4-c5d6-4e7f-8a9b-0c1d2e3f4a5b',
      lot,
      preferred_window,
      message: message ?? null,
      status: 'requested',
      response_note: null,
      responded_at: null,
      created_at: new Date(serverNow()).toISOString(),
    };
  };
  return <CollectionAndViewing {...props} lotTitle={lot.title} onRequestViewing={request} />;
}
