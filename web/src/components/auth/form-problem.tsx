import { Notice } from '@/components/ui/notice';

/** What went wrong with the last attempt, announced as soon as it appears. */
export function FormProblem({ message }: { message: string | null }) {
  return message ? (
    <Notice tone="error" live="assertive">
      {message}
    </Notice>
  ) : null;
}
