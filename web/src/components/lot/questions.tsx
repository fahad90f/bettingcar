import { DateTime } from '@/components/ui/date-time';
import { LinkButton } from '@/components/ui/link';
import { Heading, Text } from '@/components/ui/typography';
import type { Schema } from '@/lib/api/types';
import { formatCount } from '@/lib/format';
import { routes, signInPath } from '@/lib/routes';
import { LotSection } from './lot-section';
import type { LotViewer } from './lot-viewer';
import { QuestionForm } from './question-form';
import { answerSourceKind, SourceLabel } from './source-label';
import type { AskQuestion } from './submissions';

type PublicQuestion = Schema<'PublicQuestion'>;

function Answer({ answer }: { answer: NonNullable<PublicQuestion['answer']> }) {
  const bySeller = answer.answered_by_role === 'seller';
  return (
    <div className="mt-4 border-l-2 border-control pl-4">
      <p className="max-w-2xl text-body break-words whitespace-pre-line text-ink">{answer.body}</p>
      <p className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-small text-graphite">
        <SourceLabel kind={answerSourceKind(answer.answered_by_role)}>
          {bySeller ? undefined : 'Auction staff'}
        </SourceLabel>
        <span>
          Answered by {bySeller ? 'the seller' : 'staff'} ·{' '}
          <DateTime value={answer.answered_at} hideWeekday />
        </span>
      </p>
    </div>
  );
}

export interface QuestionsProps {
  /** One page of published questions, newest first. */
  questions: readonly PublicQuestion[];
  /** How many questions are published in all (`LotDetail.questions_count`). */
  total: number;
  viewer: LotViewer;
  /** Whether the lot still takes questions: it does while upcoming or live. */
  open: boolean;
  /** This page's path, to come back to after signing in. */
  returnTo: string;
  /** Sends a question for moderation. Left out in a preview, where nothing can be sent. */
  onAsk?: AskQuestion;
  id?: string;
  headingLevel?: 2 | 3;
  className?: string;
}

/**
 * The published questions about a lot with their answers, and the way to ask one.
 * Nobody who asks is named, every answer says whether the seller or staff wrote it,
 * and the form explains that nothing appears before staff have read it.
 */
export function Questions({
  questions,
  total,
  viewer,
  open,
  returnTo,
  onAsk,
  id = 'questions',
  headingLevel = 2,
  className,
}: QuestionsProps) {
  const published = Math.max(total, questions.length);

  return (
    <LotSection
      id={id}
      title="Questions"
      level={headingLevel}
      lead="Questions to the seller and their answers, published once staff have read them. The people who ask are never named."
      className={className}
    >
      {questions.length === 0 ? (
        <Text tone="muted">No questions have been published for this lot.</Text>
      ) : (
        <>
          <Text size="small" tone="muted" tabular>
            {published > questions.length
              ? `The latest ${questions.length} of ${formatCount(published, 'published question')}`
              : formatCount(published, 'published question')}
          </Text>
          <ol className="mt-3 border-t border-mineral">
            {questions.map((question) => (
              <li key={question.id} className="border-b border-mineral py-5">
                <p className="max-w-2xl text-body font-medium break-words whitespace-pre-line text-ink">
                  {question.body}
                </p>
                <p className="mt-1 text-small text-graphite">
                  Asked by {question.asked_by} · <DateTime value={question.asked_at} hideWeekday />
                </p>
                {question.answer ? (
                  <Answer answer={question.answer} />
                ) : (
                  <p className="mt-3 text-small text-graphite">No answer has been published yet.</p>
                )}
              </li>
            ))}
          </ol>
        </>
      )}

      <div className="mt-10">
        <Heading level={headingLevel === 2 ? 3 : 4}>Ask the seller a question</Heading>
        <Text tone="muted" className="mt-2 max-w-2xl">
          Staff read every question, and every answer, before it is published. Leave out phone
          numbers, email addresses and links: a question that contains contact details is not
          published.
        </Text>
        <div className="mt-5">
          {!onAsk ? (
            <Text>The form is here from publication until the auction ends.</Text>
          ) : !open ? (
            <Text>Questions closed when the auction ended.</Text>
          ) : viewer === 'visitor' ? (
            <div className="flex flex-col items-start gap-3">
              <Text>
                Sign in to ask a question. You need an account with a verified email address.
              </Text>
              <LinkButton href={signInPath(returnTo)} variant="secondary">
                Sign in to ask a question
              </LinkButton>
            </div>
          ) : viewer === 'unverified' ? (
            <div className="flex flex-col items-start gap-3">
              <Text>
                Verify your email address to ask a question. We send a link to the address on your
                account.
              </Text>
              <LinkButton href={routes.verifyEmail} variant="secondary">
                Verify your email address
              </LinkButton>
            </div>
          ) : (
            <QuestionForm onAsk={onAsk} />
          )}
        </div>
      </div>
    </LotSection>
  );
}
