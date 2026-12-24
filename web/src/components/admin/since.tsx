import { DateTime } from '@/components/ui/date-time';
import { formatRelative, UNKNOWN } from '@/lib/format';
import { requestTime } from '@/lib/request-time';

/** When something happened, and how long ago that is: work is picked by its age. */
export function Since({ value }: { value: string | null }) {
  if (!value) return <span className="text-graphite">{UNKNOWN}</span>;
  return (
    <span className="inline-flex flex-col">
      <DateTime value={value} hideWeekday />
      <span className="text-small text-graphite">{formatRelative(value, requestTime())}</span>
    </span>
  );
}
