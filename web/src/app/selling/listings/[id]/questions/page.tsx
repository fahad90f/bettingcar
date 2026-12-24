import { parsePage, type SearchParams } from '@/components/catalogue/catalogue-query.logic';
import { AreaHeading } from '@/components/layout/area-heading';
import { AnswerForm } from '@/components/selling/answer-form';
import { listingTitle } from '@/components/selling/listing-status.logic';
import { getListingIfOwn } from '@/components/selling/seller-data';
import { DateTime } from '@/components/ui/date-time';
import { EmptyState } from '@/components/ui/empty-state';
import { TextLink } from '@/components/ui/link';
import { Pagination } from '@/components/ui/pagination';
import { StatusLabel, type StatusTone } from '@/components/ui/status-label';
import { TabNav } from '@/components/ui/tabs';
import { serverApi, unwrapOrNotFound } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { formatLot } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { lotPath, routes, sellingListingPath, sellingListingQuestionsPath } from '@/lib/routes';
import { requireUser } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Questions',
  path: routes.sellingListings,
  noindex: true,
});

const answerStates: Record<Schema<'QuestionStatus'>, { tone: StatusTone; label: string }> = {
  pending: { tone: 'neutral', label: 'With staff, not published yet' },
  published: { tone: 'positive', label: 'Published' },
  rejected: { tone: 'attention', label: 'Not published' },
};

function Question({ question }: { question: Schema<'SellerQuestion'> }) {
  const { answer } = question;
  return (
    <li className="border-b border-mineral py-6">
      <p className="max-w-2xl break-words whitespace-pre-line">{question.body}</p>
      <p className="mt-1 text-small text-graphite">
        {question.asked_by} · <DateTime value={question.asked_at} hideWeekday />
      </p>
      {answer && (
        <div className="mt-4 border-l-2 border-control pl-4">
          <p className="max-w-2xl break-words whitespace-pre-line">{answer.body}</p>
          <p className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-small text-graphite">
            <StatusLabel tone={answerStates[answer.status].tone}>
              {answerStates[answer.status].label}
            </StatusLabel>
            <span>
              {answer.answered_by_role === 'seller' ? 'Your answer' : 'Answered by staff'} ·{' '}
              <DateTime value={answer.answered_at} hideWeekday />
            </span>
          </p>
          {answer.status === 'rejected' && (
            <p className="mt-1 text-small text-graphite">
              Staff did not publish it. Contact details and claims nobody can check are the usual
              reasons.
            </p>
          )}
        </div>
      )}
      {question.can_answer ? (
        <div className="mt-4">
          <AnswerForm
            questionId={question.id}
            question={question.body}
            again={answer?.status === 'rejected'}
          />
        </div>
      ) : (
        !answer && (
          <p className="mt-3 text-small text-graphite">
            It was not answered, and the auction is no longer open.
          </p>
        )
      )}
    </li>
  );
}

export default async function ListingQuestionsPage({
  params,
  searchParams,
}: {
  params: Promise<{ id: string }>;
  searchParams: Promise<SearchParams>;
}) {
  await requireUser();
  const [{ id }, query] = await Promise.all([params, searchParams]);
  const unanswered = query.show === 'unanswered';
  const api = await serverApi();
  const [questions, listing] = await Promise.all([
    unwrapOrNotFound(
      api.GET('/v1/seller/listings/{id}/questions', {
        params: {
          path: { id },
          query: { page: parsePage(query), page_size: 20, ...(unanswered ? { unanswered } : {}) },
        },
      }),
    ),
    getListingIfOwn(id),
  ]);
  const lot = listing?.auction?.lot ?? questions.items[0]?.lot;
  const path = sellingListingQuestionsPath(id);
  return (
    <>
      <AreaHeading
        breadcrumbs={
          listing
            ? [
                { label: 'Listings', href: routes.sellingListings },
                { label: listingTitle(listing), href: sellingListingPath(id) },
                { label: 'Questions' },
              ]
            : undefined
        }
        title="Questions"
        lead="Staff read every question before you see it, and every answer before it is published. Nobody who asks is named."
      />
      {lot && (
        <p className="-mt-3 mb-6 text-small">
          <TextLink href={lotPath(lot.slug)}>
            {lot.title}, {formatLot(lot.lot_number)}
          </TextLink>
        </p>
      )}
      <TabNav
        label="Questions"
        items={[
          { href: path, label: 'All', current: !unanswered },
          { href: `${path}?show=unanswered`, label: 'To answer', current: unanswered },
        ]}
      />
      {questions.items.length > 0 ? (
        <ul aria-label="Questions about this car">
          {questions.items.map((question) => (
            <Question key={question.id} question={question} />
          ))}
        </ul>
      ) : (
        <EmptyState title={unanswered ? 'Nothing to answer' : 'No questions yet'} className="mt-8">
          {!listing
            ? 'Questions about this car appear here once staff have read them.'
            : listing.auction
              ? 'New questions arrive here, and we notify you of each.'
              : 'Bidders can ask once the auction is published.'}
        </EmptyState>
      )}
      <Pagination
        page={questions.page.page}
        totalPages={questions.page.total_pages}
        pathname={path}
        searchParams={query}
        label="Questions"
        className="mt-10"
      />
    </>
  );
}
