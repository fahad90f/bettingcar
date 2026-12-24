'use client';

import {
  CollectionAndViewing,
  type CollectionAndViewingProps,
} from '@/components/lot/collection-and-viewing';
import { Questions, type QuestionsProps } from '@/components/lot/questions';
import { api, unwrap } from '@/lib/api/client';

/** The questions section, sending to POST /v1/auctions/{auction_id}/questions. */
export function LotQuestions({
  auctionId,
  ...props
}: Omit<QuestionsProps, 'onAsk'> & { auctionId: string }) {
  return (
    <Questions
      {...props}
      onAsk={(body) =>
        unwrap(
          api.POST('/v1/auctions/{auction_id}/questions', {
            params: { path: { auction_id: auctionId } },
            body,
          }),
        )
      }
    />
  );
}

/** The collection section, sending to POST /v1/auctions/{auction_id}/viewing-requests. */
export function LotCollection({
  auctionId,
  ...props
}: Omit<CollectionAndViewingProps, 'onRequestViewing'> & { auctionId: string }) {
  return (
    <CollectionAndViewing
      {...props}
      onRequestViewing={(body) =>
        unwrap(
          api.POST('/v1/auctions/{auction_id}/viewing-requests', {
            params: { path: { auction_id: auctionId } },
            body,
          }),
        )
      }
    />
  );
}
