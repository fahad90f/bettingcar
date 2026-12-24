import { adminAccess } from '@/components/admin/access';
import {
  ALL,
  choice,
  isRecordId,
  pageNumber,
  param,
  type SearchParams,
} from '@/components/admin/list-query.logic';
import { ListToolbar } from '@/components/admin/list-toolbar';
import { LotRef } from '@/components/admin/lot-ref';
import { QuestionModeration } from '@/components/admin/question-moderation';
import { RecordStatus } from '@/components/admin/record-status';
import { Statement } from '@/components/admin/statement';
import { statusOptions } from '@/components/admin/status';
import { AreaHeading } from '@/components/layout/area-heading';
import { DateTime } from '@/components/ui/date-time';
import { EmptyState } from '@/components/ui/empty-state';
import { Pagination } from '@/components/ui/pagination';
import { Text } from '@/components/ui/typography';
import { serverApi, unwrap } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { formatCount, formatLot } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { routes } from '@/lib/routes';
import { requireStaff } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Questions',
  path: routes.adminQuestions,
  noindex: true,
});

const statuses = ['pending', 'published', 'rejected', ALL] as const;

export default async function QuestionsPage({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  await requireStaff(...adminAccess.questions);
  const query = await searchParams;
  const status = choice(query, 'status', statuses, 'pending');
  const lot = param(query, 'lot');
  const api = await serverApi();
  const { items, page } = await unwrap(
    api.GET('/v1/admin/questions', {
      params: {
        query: {
          status: status === ALL ? undefined : status,
          auction_id: isRecordId(lot) ? lot : undefined,
          page: pageNumber(query),
        },
      },
    }),
  );

  return (
    <>
      <AreaHeading
        title="Questions"
        lead="A question and its answer are public only once you publish them. Hold back telephone numbers, addresses, web links, offers to deal elsewhere and abuse. The public never sees who asked."
      />
      <ListToolbar
        filters={[
          {
            name: 'status',
            label: 'Show',
            fallback: 'pending',
            options: [...statusOptions('question'), { value: ALL, label: 'Every question' }],
          },
        ]}
      />
      <p role="status" className="mb-3 text-small text-graphite tabular">
        {formatCount(page.total, 'question')}
        {page.total > 1 && (status === 'pending' ? '. Oldest first.' : '. Newest first.')}
      </p>
      {items.length === 0 ? (
        <EmptyState
          title={status === 'pending' ? 'No question or answer is waiting' : 'No question matches'}
        >
          {status === 'pending'
            ? 'New ones appear here as soon as they are sent.'
            : 'Try another status.'}
        </EmptyState>
      ) : (
        <ul className="border-t border-control">
          {items.map((question) => (
            <Question key={question.id} question={question} />
          ))}
        </ul>
      )}
      <Pagination
        page={page.page}
        totalPages={page.total_pages}
        pathname={routes.adminQuestions}
        searchParams={query}
        label="Pages of questions"
        className="mt-6"
      />
    </>
  );
}

function Question({ question }: { question: Schema<'AdminQuestion'> }) {
  const { answer } = question;
  const about = formatLot(question.auction.lot_number);
  return (
    <li className="grid gap-x-gutter gap-y-4 border-b border-mineral py-6 lg:grid-cols-12">
      <div className="lg:col-span-3">
        <LotRef auction={question.auction} />
      </div>
      <div className="flex flex-col gap-4 lg:col-span-9">
        <div className="flex flex-col gap-3">
          <Statement
            label={
              <>
                Asked by {question.asker.display_name} ({question.asker.email}),{' '}
                <DateTime value={question.asked_at} hideWeekday />
              </>
            }
          >
            {question.body}
          </Statement>
          {question.status === 'pending' ? (
            <QuestionModeration questionId={question.id} target="question" about={about} />
          ) : (
            <Decided question={question} />
          )}
        </div>
        {answer && (
          <div className="flex flex-col gap-3">
            <Statement
              label={
                <>
                  Answered by {answer.answered_by.display_name},{' '}
                  {answer.answered_by_role === 'seller'
                    ? 'for the seller'
                    : 'for the auction house'}
                  , <DateTime value={answer.answered_at} hideWeekday />
                </>
              }
            >
              {answer.body}
            </Statement>
            {answer.status !== 'pending' ? (
              <RecordStatus kind="question" value={answer.status} />
            ) : question.status === 'published' ? (
              <QuestionModeration questionId={question.id} target="answer" about={about} />
            ) : (
              <Text size="small" tone="muted">
                Nothing to decide: an answer can appear only under a published question.
              </Text>
            )}
          </div>
        )}
      </div>
    </li>
  );
}

function Decided({ question }: { question: Schema<'AdminQuestion'> }) {
  return (
    <div className="flex flex-wrap items-baseline gap-x-4 gap-y-1">
      <RecordStatus kind="question" value={question.status} />
      {question.moderated_by && question.moderated_at && (
        <Text size="small" tone="muted">
          {question.moderated_by.display_name},{' '}
          <DateTime value={question.moderated_at} hideWeekday />
          {question.moderation_reason && `. ${question.moderation_reason}`}
        </Text>
      )}
    </div>
  );
}
