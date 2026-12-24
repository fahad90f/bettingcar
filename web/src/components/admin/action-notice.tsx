import { Button } from '@/components/ui/button';
import { Notice } from '@/components/ui/notice';
import type { ActionProblem } from './action-problem.logic';
import { BlockerList } from './blocker-list';

/** What the API answered, in full: its explanation, every blocker, every field. */
export function ActionNotice({
  problem,
  onReload,
}: {
  problem: ActionProblem;
  /** Shows the record as it is now, offered when somebody else decided first. */
  onReload?: () => void;
}) {
  return (
    <Notice
      tone={problem.kind === 'refused' ? 'error' : 'attention'}
      live="assertive"
      title={problem.title}
      actions={
        problem.kind === 'changed' && onReload ? (
          <Button variant="secondary" size="sm" onClick={onReload}>
            Show the record as it is now
          </Button>
        ) : undefined
      }
    >
      <p>{problem.message}</p>
      {problem.blockers.length > 0 && (
        <div className="mt-2">
          <BlockerList blockers={problem.blockers} />
        </div>
      )}
      {problem.fields.length > 0 && (
        <ul className="mt-2 flex list-disc flex-col gap-1 pl-5">
          {problem.fields.map((message) => (
            <li key={message}>{message}</li>
          ))}
        </ul>
      )}
    </Notice>
  );
}
