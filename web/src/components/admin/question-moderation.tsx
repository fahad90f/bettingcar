'use client';

import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { StaffAction } from './staff-action';

type Target = Schema<'AdminQuestionModerationInput'>['target'];

const words = {
  question: {
    publish: {
      title: 'Publish this question?',
      description:
        'It appears on the lot page without a name, and the seller is asked to answer it.',
      confirm: 'Publish the question',
      done: 'Question published',
    },
    reject: {
      title: 'Reject this question?',
      description: 'It stays hidden for good. The person who asked can ask again in other words.',
      confirm: 'Reject the question',
      done: 'Question rejected',
    },
  },
  answer: {
    publish: {
      title: 'Publish this answer?',
      description: 'It appears under its question, and the person who asked is told.',
      confirm: 'Publish the answer',
      done: 'Answer published',
    },
    reject: {
      title: 'Reject this answer?',
      description: 'It stays hidden. The question stays on the lot page without an answer.',
      confirm: 'Reject the answer',
      done: 'Answer rejected',
    },
  },
} as const;

/** Publishes or rejects the text of a question, or of the answer to it. */
export function QuestionModeration({
  questionId,
  target,
  about,
}: {
  questionId: string;
  target: Target;
  /** Tells the buttons of several questions apart: "Lot 024". */
  about: string;
}) {
  return (
    <div className="flex flex-wrap gap-2">
      {(['publish', 'reject'] as const).map((decision) => (
        <StaffAction
          key={decision}
          label={decision === 'publish' ? 'Publish' : 'Reject'}
          labelFor={`${decision === 'publish' ? 'Publish' : 'Reject'} the ${target} about ${about}`}
          variant={decision === 'publish' ? 'primary' : 'secondary'}
          size="sm"
          irreversible
          {...words[target][decision]}
          send={(reason) =>
            unwrap(
              api.POST('/v1/admin/questions/{id}/moderate', {
                params: { path: { id: questionId } },
                body: { target, decision, reason },
              }),
            )
          }
        />
      ))}
    </div>
  );
}
