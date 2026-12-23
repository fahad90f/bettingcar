'use client';

import { Questions, type QuestionsProps } from '@/components/lot/questions';
import type { AskQuestion } from '@/components/lot/submissions';
import { serverNow } from '@/lib/clock';
import { pause, refuseContactDetails } from './preview-api';

/** The questions section with a stand-in for POST /v1/auctions/{auction_id}/questions. */
export function PreviewQuestions({
  auctionId,
  ...props
}: Omit<QuestionsProps, 'onAsk'> & { auctionId: string }) {
  const ask: AskQuestion = async ({ body }) => {
    await pause();
    refuseContactDetails('body', body);
    return {
      id: '5f0c2a9e-1b3d-4e6f-8a7b-9c0d1e2f3a4b',
      auction_id: auctionId,
      body,
      status: 'pending',
      asked_at: new Date(serverNow()).toISOString(),
    };
  };
  return <Questions {...props} onAsk={ask} />;
}
